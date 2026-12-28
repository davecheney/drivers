//go:build am335x

package i2c

import (
	"runtime/volatile"
	"time"
	"unsafe"

	"tinygo.org/x/drivers/gpio"
	"tinygo.org/x/drivers/internal/am335x"
	"tinygo.org/x/drivers/internal/ascii"
)

// AM335x is one of the three I2C controllers of the AM335x.
type AM335x struct {
	regs      *am335xRegisters
	clock     uintptr
	sda, scl  uint8 // 32 pins for each bank
	function  uint8
	frequency uint32
	started   bool
}

// NewAM335x returns bus 0, 1 or 2 with a clock that is not faster than frequency.
// It panics if the bus does not exist. The pins of a BeagleBone Black are:
//
//	0: not on the headers, connects to the devices on the board
//	1: P9_18 (SDA) and P9_17 (SCL)
//	2: P9_20 (SDA) and P9_19 (SCL)
func NewAM335x(bus uint8, frequency uint32) *AM335x {
	b := &AM335x{frequency: frequency}
	base := uintptr(0)
	switch bus {
	case 0:
		base, b.clock, b.sda, b.scl, b.function = 0x44e0b000, am335x.ClockI2C0, 3*32+5, 3*32+6, 0
	case 1:
		base, b.clock, b.sda, b.scl, b.function = 0x4802a000, am335x.ClockI2C1, 4, 5, 2
	case 2:
		base, b.clock, b.sda, b.scl, b.function = 0x4819c000, am335x.ClockI2C2, 12, 13, 3
	default:
		panic("i2c: no such bus")
	}
	b.regs = (*am335xRegisters)(unsafe.Pointer(base))
	return b
}

// drivers/i2c/omap24xx_i2c.c in U-Boot, reg_map_ip_v2.
type am335xRegisters struct {
	_         [0x10]byte
	SYSC      volatile.Register32 // 0x10
	_         [0x10]byte
	STATUSRAW volatile.Register32 // 0x24
	STATUS    volatile.Register32 // 0x28, write 1 to clear
	_         [0x64]byte
	SYSS      volatile.Register32 // 0x90
	BUF       volatile.Register32 // 0x94
	CNT       volatile.Register32 // 0x98
	DATA      volatile.Register32 // 0x9c
	_         uint32
	CON       volatile.Register32 // 0xa4
	OA        volatile.Register32 // 0xa8
	SA        volatile.Register32 // 0xac
	PSC       volatile.Register32 // 0xb0
	SCLL      volatile.Register32 // 0xb4
	SCLH      volatile.Register32 // 0xb8
}

const (
	conStart    = 1 << 0
	conStop     = 1 << 1
	conTransmit = 1 << 9
	conMaster   = 1 << 10
	conEnable   = 1 << 15

	statusLost    = 1 << 0 // arbitration
	statusNoAck   = 1 << 1
	statusReady   = 1 << 2 // the message is complete
	statusReceive = 1 << 3
	statusSend    = 1 << 4
	statusBusy    = 1 << 12
)

func (b *AM335x) start() error {
	t, err := omapTiming(b.frequency)
	if err != nil {
		return err
	}
	am335x.EnableModule(b.clock)
	b.regs.CON.Set(0)
	b.regs.SYSC.Set(1 << 1) // reset
	b.regs.CON.Set(conEnable)
	for begin := time.Now(); !b.regs.SYSS.HasBits(1); {
		if time.Since(begin) > 10*time.Millisecond {
			return errBus
		}
	}
	b.regs.CON.Set(0)
	b.regs.PSC.Set(48_000_000/omapSampleClock - 1)
	b.regs.SCLL.Set(t.low)
	b.regs.SCLH.Set(t.high)
	b.regs.CON.Set(conEnable)
	for _, pin := range [...]uint8{b.sda, b.scl} {
		am335x.EnablePullUp(pin)
		am335x.SetFunction(pin, uint32(b.function))
	}
	b.started = true
	return nil
}

// Transfer implements Bus.
func (b *AM335x) Transfer(address uint8, prefix, w, r []byte) error {
	written := len(prefix) + len(w)
	if err := check(address); err != nil {
		return err
	}
	if written > 0xffff || len(r) > 0xffff {
		return errLength
	}
	if !b.started {
		if err := b.start(); err != nil {
			return err
		}
	}
	// Each byte has 9 clocks. The rest is for a device that stretches the clock.
	timeout := 10*time.Millisecond + time.Duration(written+len(r))*20*time.Second/time.Duration(b.frequency)
	deadline := time.Now().Add(timeout)
	if err := b.waitIdle(deadline); err != nil {
		return err
	}
	if written+len(r) == 0 {
		// The controller does not have its wires until the next start.
		b.started = false
		return probe(gpio.NewPin(b.sda, gpio.ActiveLow).OpenDrain(), gpio.NewPin(b.scl, gpio.ActiveLow).OpenDrain(), b.frequency, address)
	}
	b.regs.SA.Set(uint32(address))
	if written != 0 {
		con := uint32(conTransmit)
		if len(r) == 0 {
			con |= conStop
		}
		if err := b.message(con, written, prefix, w, deadline); err != nil {
			return err
		}
	}
	if len(r) != 0 {
		// After a write, this is a repeated start.
		if err := b.message(conStop, len(r), r, nil, deadline); err != nil {
			return err
		}
	}
	return b.waitIdle(deadline)
}

// message sends a start and the address, and then moves the data of first and second.
func (b *AM335x) message(con uint32, length int, first, second []byte, deadline time.Time) error {
	b.regs.STATUS.Set(0xffff)
	b.regs.CNT.Set(uint32(length))
	b.regs.CON.Set(conEnable | conMaster | conStart | con)
	for i := 0; ; {
		status := b.regs.STATUSRAW.Get()
		switch {
		case status&statusLost != 0:
			b.started = false
			return errBus
		case status&statusNoAck != 0:
			b.regs.CON.Set(conEnable | conMaster | conStop | con)
			if err := b.waitIdle(deadline); err != nil {
				return err
			}
			// The controller still has bytes that it did not send.
			b.started = false
			// It loads bytes before the address is complete, but does not count them.
			if b.regs.CNT.Get() == uint32(length) {
				return ErrNoDevice
			}
			return errNoAck
		case i < length && status&(statusReceive|statusSend) != 0:
			c := &first
			j := i
			if i >= len(first) {
				c, j = &second, i-len(first)
			}
			if con&conTransmit != 0 {
				b.regs.DATA.Set(uint32((*c)[j]))
			} else {
				(*c)[j] = byte(b.regs.DATA.Get())
			}
			b.regs.STATUS.Set(status & (statusReceive | statusSend))
			i++
		case i == length && status&statusReady != 0:
			return nil
		case time.Now().After(deadline):
			b.started = false
			return errTimeout
		}
	}
}

// waitIdle waits for a stop on the bus.
func (b *AM335x) waitIdle(deadline time.Time) error {
	for b.regs.STATUSRAW.HasBits(statusBusy) {
		if time.Now().After(deadline) {
			b.started = false
			return errTimeout
		}
	}
	return nil
}

// String returns the pins and the maximum clock frequency.
func (b *AM335x) String() string {
	name := func(pin uint8) string {
		return "GPIO" + ascii.Itoa(int(pin/32)) + "_" + ascii.Itoa(int(pin%32))
	}
	return "SDA " + name(b.sda) + ", SCL " + name(b.scl) + ", " + ascii.Itoa(int(b.frequency/1000)) + " kHz"
}
