//go:build esp32c3

package i2c

import (
	"device/esp"
	"runtime/volatile"
	"time"
	"unsafe"

	"tinygo.org/x/drivers/internal/ascii"
	"tinygo.org/x/machine/i2c"
)

// ESP32C3 is the I2C controller of the ESP32-C3.
type ESP32C3 struct {
	sda, scl  uint8
	frequency uint32
	started   bool
}

// NewESP32C3 returns the bus on any two pins, with a clock that is not faster than frequency.
// It enables the pull-ups of the chip, which are weak.
func NewESP32C3(sda, scl uint8, frequency uint32) *ESP32C3 {
	return &ESP32C3{sda: sda, scl: scl, frequency: frequency}
}

const (
	espCrystal = 40_000_000
	espFIFO    = 32

	// Signals of the GPIO matrix, ESP32-C3 TRM table 5-2.
	espSignalSCL = 53
	espSignalSDA = 54

	// Commands, ESP32-C3 TRM 28.4.2.2. The low bits are the number of bytes.
	espStart    = 6 << 11
	espWrite    = 1<<11 | 1<<8 // a byte without an acknowledge stops the transfer
	espRead     = 3 << 11
	espReadLast = 3<<11 | 1<<10 // no acknowledge
	espStop     = 2 << 11
	espEnd      = 4 << 11 // the bus waits for more commands

	espEvents = esp.I2C_INT_RAW_END_DETECT | esp.I2C_INT_RAW_TRANS_COMPLETE | esp.I2C_INT_RAW_NACK
)

func (b *ESP32C3) start() error {
	const flashAndUSB = 0xff << 12
	if b.sda == b.scl || b.sda > 21 || b.scl > 21 || (1<<b.sda|1<<b.scl)&flashAndUSB != 0 {
		return errPins
	}
	t, err := espTimings(espCrystal, b.frequency)
	if err != nil {
		return err
	}
	esp.SYSTEM.SetPERIP_CLK_EN0_I2C_EXT0_CLK_EN(1)
	esp.SYSTEM.SetPERIP_RST_EN0_I2C_EXT0_RST(1)
	esp.SYSTEM.SetPERIP_RST_EN0_I2C_EXT0_RST(0)

	r := esp.I2C0
	r.CLK_CONF.Set((t.divisor-1)<<esp.I2C_CLK_CONF_SCLK_DIV_NUM_Pos | esp.I2C_CLK_CONF_SCLK_ACTIVE)
	r.CTR.Set(esp.I2C_CTR_SDA_FORCE_OUT | esp.I2C_CTR_SCL_FORCE_OUT | esp.I2C_CTR_MS_MODE | esp.I2C_CTR_CLK_EN)
	r.SCL_LOW_PERIOD.Set(t.low - 1)
	r.SCL_HIGH_PERIOD.Set((t.high-t.wait)<<esp.I2C_SCL_HIGH_PERIOD_SCL_HIGH_PERIOD_Pos |
		t.wait<<esp.I2C_SCL_HIGH_PERIOD_SCL_WAIT_HIGH_PERIOD_Pos)
	r.SDA_HOLD.Set(t.low/4 - 1)
	r.SDA_SAMPLE.Set(t.high/2 - 1)
	r.SCL_START_HOLD.Set(t.low - 1)
	r.SCL_RSTART_SETUP.Set(t.low - 1)
	r.SCL_STOP_HOLD.Set(t.low - 1)
	r.SCL_STOP_SETUP.Set(t.low - 1)
	r.FILTER_CFG.Set(esp.I2C_FILTER_CFG_SCL_FILTER_EN | esp.I2C_FILTER_CFG_SDA_FILTER_EN | 7<<4 | 7)
	// The driver has its own timeout. These are for a device that stretches the clock.
	r.TO.Set(0)
	r.SCL_ST_TIME_OUT.Set(23)
	r.SCL_MAIN_ST_TIME_OUT.Set(23)
	r.FIFO_CONF.Set(esp.I2C_FIFO_CONF_FIFO_PRT_EN) // the controller does not read an empty FIFO
	r.CTR.SetBits(esp.I2C_CTR_CONF_UPGATE)

	espConnect(b.sda, espSignalSDA)
	espConnect(b.scl, espSignalSCL)
	time.Sleep(10 * time.Microsecond) // the pull-ups of the chip are slow
	if wires := uint32(1)<<b.sda | 1<<b.scl; esp.GPIO.IN.Get()&wires != wires {
		return errBus // a device pulls a wire low
	}
	b.started = true
	return nil
}

// espConnect connects an open-drain pin with a pull-up to a signal of the controller.
func espConnect(pin uint8, signal uint32) {
	esp.GPIO.OUT_W1TS.Set(1 << pin)
	esp.GPIO.PIN[pin].SetBits(esp.GPIO_PIN_PAD_DRIVER)
	esp.GPIO.FUNC_OUT_SEL_CFG[pin].Set(signal)
	esp.GPIO.FUNC_IN_SEL_CFG[signal].Set(esp.GPIO_FUNC_IN_SEL_CFG_SEL | uint32(pin))
	esp.GPIO.ENABLE_W1TS.Set(1 << pin)
	esp.IO_MUX.GPIO[pin].Set(1<<esp.IO_MUX_GPIO_MCU_SEL_Pos | 2<<esp.IO_MUX_GPIO_FUN_DRV_Pos |
		esp.IO_MUX_GPIO_FUN_IE | esp.IO_MUX_GPIO_FUN_WPU)
}

// Transfer implements i2c.Bus.
func (b *ESP32C3) Transfer(address uint8, prefix, w, r []byte) error {
	written := len(prefix) + len(w)
	if err := check(address); err != nil {
		return err
	}
	if !b.started {
		if err := b.start(); err != nil {
			return err
		}
	}
	// Each byte has 9 clocks. The rest is for a device that stretches the clock.
	timeout := 10*time.Millisecond + time.Duration(written+len(r))*20*time.Second/time.Duration(b.frequency)
	deadline := time.Now().Add(timeout)
	// The stop of the previous transfer can be in progress.
	for esp.I2C0.SR.HasBits(esp.I2C_SR_BUS_BUSY) {
		if time.Now().After(deadline) {
			b.started = false
			return errTimeout
		}
	}
	const resetFIFO = esp.I2C_FIFO_CONF_TX_FIFO_RST | esp.I2C_FIFO_CONF_RX_FIFO_RST
	esp.I2C0.FIFO_CONF.SetBits(resetFIFO)
	esp.I2C0.FIFO_CONF.ClearBits(resetFIFO)

	if written+len(r) == 0 {
		esp.I2C0.DATA.Set(uint32(address << 1))
		err := b.run(deadline, espStart, espWrite|1, espStop)
		if err == errNoAck {
			return i2c.ErrNoDevice
		}
		return err
	}
	if written != 0 {
		if err := b.address(address<<1, deadline); err != nil {
			return err
		}
		for sent := 0; sent < written; {
			n := min(written-sent, espFIFO)
			for range n {
				if sent < len(prefix) {
					esp.I2C0.DATA.Set(uint32(prefix[sent]))
				} else {
					esp.I2C0.DATA.Set(uint32(w[sent-len(prefix)]))
				}
				sent++
			}
			last := uint32(espEnd)
			if sent == written && len(r) == 0 {
				last = espStop
			}
			if err := b.run(deadline, espWrite|uint32(n), last); err != nil {
				return err
			}
		}
	}
	if len(r) == 0 {
		return nil
	}
	// After a write, this is a repeated start.
	if err := b.address(address<<1|1, deadline); err != nil {
		return err
	}
	for len(r) > 0 {
		// The last byte must be in a separate list, i2c_master_read in ESP-IDF 4.4.
		n, last := min(len(r)-1, espFIFO), uint32(espEnd)
		read := uint32(espRead)
		if n == 0 {
			n, read, last = 1, espReadLast, espStop
		}
		if err := b.run(deadline, read|uint32(n), last); err != nil {
			return err
		}
		for i := range n {
			r[i] = byte(esp.I2C0.DATA.Get())
		}
		r = r[n:]
	}
	return nil
}

// address sends a start and an address byte. The byte is in a separate list, because
// the controller does not continue after a missing acknowledge if there is more data.
func (b *ESP32C3) address(c uint8, deadline time.Time) error {
	esp.I2C0.DATA.Set(uint32(c))
	err := b.run(deadline, espStart, espWrite|1, espEnd)
	if err == errNoAck {
		return i2c.ErrNoDevice
	}
	return err
}

// run executes a list of commands. After a missing acknowledge, the controller sends a stop.
func (b *ESP32C3) run(deadline time.Time, commands ...uint32) error {
	r := esp.I2C0
	list := (*[8]volatile.Register32)(unsafe.Pointer(&r.COMD0))
	for i, c := range commands {
		list[i].Set(c)
	}
	r.INT_CLR.Set(0xffffffff)
	r.CTR.SetBits(esp.I2C_CTR_CONF_UPGATE)
	r.CTR.SetBits(esp.I2C_CTR_TRANS_START)
	for {
		events := r.INT_RAW.Get() & espEvents
		switch {
		case events&esp.I2C_INT_RAW_NACK != 0:
			if r.SR.Get()&esp.I2C_SR_TXFIFO_CNT_Msk != 0 {
				b.started = false // only a reset of the controller removes these bytes
			}
			return errNoAck
		case events != 0:
			return nil
		case time.Now().After(deadline):
			b.started = false
			return errTimeout
		}
	}
}

// String returns the pins and the maximum clock frequency.
func (b *ESP32C3) String() string {
	return "SDA GPIO" + ascii.Itoa(int(b.sda)) + ", SCL GPIO" + ascii.Itoa(int(b.scl)) + ", " +
		ascii.Itoa(int(b.frequency/1000)) + " kHz"
}
