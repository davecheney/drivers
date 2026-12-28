//go:build rp2040

package i2c

import (
	"device/rp"
	"machine"
	"time"

	"tinygo.org/x/drivers/gpio"
	"tinygo.org/x/drivers/internal/ascii"
	"tinygo.org/x/drivers/internal/rp2040"
)

// RP2040 is one of the I2C controllers of the RP2040, RP2040 datasheet 4.3.
type RP2040 struct {
	regs      *rp.I2C0_Type
	sda, scl  uint8
	frequency uint32
	started   bool
}

// NewRP2040 returns a bus on rp.I2C0 or rp.I2C1 with a clock that is not faster than frequency.
func NewRP2040(regs *rp.I2C0_Type, sda, scl uint8, frequency uint32) *RP2040 {
	return &RP2040{regs: regs, sda: sda, scl: scl, frequency: frequency}
}

func (b *RP2040) start() error {
	t, err := dwTiming(machine.CPUFrequency(), b.frequency)
	if err != nil {
		return err
	}
	// Each group of 4 pins is SDA and SCL of I2C0, then of I2C1, RP2040 datasheet 2.19.2.
	first, reset := uint8(0), uint32(rp.RESETS_RESET_I2C0)
	if b.regs == rp.I2C1 {
		first, reset = 2, rp.RESETS_RESET_I2C1
	}
	if b.sda > 29 || b.scl > 29 || b.sda%4 != first || b.scl%4 != first+1 {
		return errPins
	}
	rp.RESETS.RESET.SetBits(reset)
	rp.RESETS.RESET.ClearBits(reset)
	for !rp.RESETS.RESET_DONE.HasBits(reset) {
	}
	b.regs.IC_ENABLE.Set(0)
	b.regs.IC_CON.Set(rp.I2C0_IC_CON_SPEED_FAST<<rp.I2C0_IC_CON_SPEED_Pos |
		rp.I2C0_IC_CON_MASTER_MODE | rp.I2C0_IC_CON_IC_SLAVE_DISABLE | rp.I2C0_IC_CON_IC_RESTART_EN)
	b.regs.IC_FS_SCL_HCNT.Set(t.high)
	b.regs.IC_FS_SCL_LCNT.Set(t.low)
	b.regs.IC_FS_SPKLEN.Set(t.spike)
	b.regs.IC_SDA_HOLD.Set(t.hold)
	for _, pin := range [...]uint8{b.sda, b.scl} {
		rp2040.EnablePullUp(pin)
		rp2040.SetFunction(pin, rp2040.FunctionI2C)
	}
	b.started = true
	return nil
}

// Transfer implements Bus.
func (b *RP2040) Transfer(address uint8, prefix, w, r []byte) error {
	written := len(prefix) + len(w)
	total := written + len(r)
	if err := check(address); err != nil {
		return err
	}
	if !b.started {
		if err := b.start(); err != nil {
			return err
		}
	}
	// Each byte has 9 clocks. The rest is for a device that stretches the clock.
	timeout := 10*time.Millisecond + time.Duration(total)*20*time.Second/time.Duration(b.frequency)
	begin := time.Now()

	// The address can only change when the controller is disabled.
	b.regs.IC_ENABLE.Set(0)
	for b.regs.IC_ENABLE_STATUS.HasBits(rp.I2C0_IC_ENABLE_STATUS_IC_EN) {
		if time.Since(begin) > timeout {
			return b.fail()
		}
	}
	if total == 0 {
		// Without its wires, the controller sees a busy bus until a reset.
		b.started = false
		return probe(gpio.NewPin(b.sda, gpio.ActiveLow).OpenDrain(), gpio.NewPin(b.scl, gpio.ActiveLow).OpenDrain(), b.frequency, address)
	}
	b.regs.IC_TAR.Set(uint32(address))
	b.regs.IC_ENABLE.Set(rp.I2C0_IC_ENABLE_ENABLE)
	b.regs.IC_CLR_INTR.Get()

	const fifo = 16
	sent, received := 0, 0
	for {
		status := b.regs.IC_RAW_INTR_STAT.Get()
		if status&rp.I2C0_IC_RAW_INTR_STAT_TX_ABRT != 0 {
			return b.aborted(begin, timeout)
		}
		if received < len(r) && b.regs.IC_RXFLR.Get() != 0 {
			r[received] = byte(b.regs.IC_DATA_CMD.Get())
			received++
			continue
		}
		if sent == total && received == len(r) && status&rp.I2C0_IC_RAW_INTR_STAT_STOP_DET != 0 {
			return nil
		}
		// The receive FIFO overflows if more than 16 reads are in progress.
		if sent < total && b.regs.IC_TXFLR.Get() < fifo && (sent < written || sent-written-received < fifo) {
			var command uint32
			switch {
			case sent < len(prefix):
				command = uint32(prefix[sent])
			case sent < written:
				command = uint32(w[sent-len(prefix)])
			default:
				command = rp.I2C0_IC_DATA_CMD_CMD // read, with a repeated start after a write
			}
			if sent == total-1 {
				command |= rp.I2C0_IC_DATA_CMD_STOP
			}
			b.regs.IC_DATA_CMD.Set(command)
			sent++
			continue
		}
		if time.Since(begin) > timeout {
			return b.fail()
		}
	}
}

// aborted waits for the end of a failed transfer, and returns its error.
func (b *RP2040) aborted(begin time.Time, timeout time.Duration) error {
	source := b.regs.IC_TX_ABRT_SOURCE.Get()
	b.regs.IC_CLR_TX_ABRT.Get()
	switch {
	case source&rp.I2C0_IC_TX_ABRT_SOURCE_ABRT_7B_ADDR_NOACK != 0:
	case source&rp.I2C0_IC_TX_ABRT_SOURCE_ABRT_TXDATA_NOACK != 0:
	default:
		b.started = false
		return errBus
	}
	for !b.regs.IC_RAW_INTR_STAT.HasBits(rp.I2C0_IC_RAW_INTR_STAT_STOP_DET) {
		if time.Since(begin) > timeout {
			return b.fail()
		}
	}
	if source&rp.I2C0_IC_TX_ABRT_SOURCE_ABRT_7B_ADDR_NOACK != 0 {
		return ErrNoDevice
	}
	return errNoAck
}

// fail resets the controller before the next transfer.
func (b *RP2040) fail() error {
	b.started = false
	return errTimeout
}

// String returns the pins and the maximum clock frequency.
func (b *RP2040) String() string {
	return "SDA GP" + ascii.Itoa(int(b.sda)) + ", SCL GP" + ascii.Itoa(int(b.scl)) + ", " +
		ascii.Itoa(int(b.frequency/1000)) + " kHz"
}
