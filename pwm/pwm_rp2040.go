//go:build rp2040

package pwm

import (
	"device/rp"
	"machine"
	"runtime/volatile"
	"time"
	"unsafe"

	"tinygo.org/x/drivers/internal/ascii"
	"tinygo.org/x/drivers/internal/rp2040"
	"tinygo.org/x/machine/gpio"
)

// RP2040Pin is a pin that is not configured. Bits 0-4 are the pin number, and bit 7 is set for active low.
type RP2040Pin uint8

const activeLow = 1 << 7

// NewPin returns a pin and writes no registers. It panics if the pin does not exist.
func NewPin(number uint8, p gpio.Polarity) RP2040Pin {
	if number > 29 {
		panic("pwm: no such pin")
	}
	if p == gpio.ActiveLow {
		number |= activeLow
	}
	return RP2040Pin(number)
}

// Output makes the pin a PWM output and sets it to inactive.
func (p RP2040Pin) Output() RP2040OutputPin {
	out := RP2040OutputPin(p)
	out.setup()
	return out
}

// String returns the pin number and the polarity.
func (p RP2040Pin) String() string {
	s := "GP" + ascii.Itoa(int(p&^activeLow))
	if p&activeLow != 0 {
		return s + ", active low"
	}
	return s + ", active high"
}

// RP2040OutputPin is a PWM output pin.
//
// The chip has 8 counters with 2 outputs each. An even pin and the next pin use the same counter,
// and so do the pins with a number that is 16 higher. The last period applies to all of them.
type RP2040OutputPin uint8

// slice is one counter, RP2040 datasheet 4.5.3.
type slice struct {
	CSR, DIV, CTR, CC, TOP volatile.Register32
}

func (p RP2040OutputPin) slice() *slice {
	return &(*[8]slice)(unsafe.Pointer(rp.PWM))[p>>1&7]
}

func (p RP2040OutputPin) setup() {
	offset := uint8(p &^ activeLow)
	rp.RESETS.RESET.ClearBits(rp.RESETS_RESET_PWM)
	for !rp.RESETS.RESET_DONE.HasBits(rp.RESETS_RESET_PWM) {
	}
	s := p.slice()
	p.setLevel(0)
	invert := uint32(rp.PWM_CH0_CSR_A_INV) << (offset & 1)
	if p&activeLow != 0 {
		s.CSR.SetBits(invert | rp.PWM_CH0_CSR_EN)
	} else {
		s.CSR.ReplaceBits(rp.PWM_CH0_CSR_EN, invert|rp.PWM_CH0_CSR_EN, 0)
	}
	rp2040.SetFunction(offset, rp2040.FunctionPWM)
}

func (p RP2040OutputPin) setLevel(level uint32) {
	p.slice().CC.ReplaceBits(level, 0xffff, uint8(p&1)*16)
}

// Set implements Output. A new level starts at the end of the present period.
func (p RP2040OutputPin) Set(period, active time.Duration) error {
	if active <= 0 {
		p.setLevel(0)
		return nil
	}
	t, err := rp2040Timing(machine.CPUFrequency(), period, active)
	if err != nil {
		return err
	}
	s := p.slice()
	s.DIV.Set(t.divisor)
	s.TOP.Set(t.counts - 1)
	p.setLevel(t.level)
	return nil
}

// String returns the pin number and the polarity.
func (p RP2040OutputPin) String() string { return RP2040Pin(p).String() }
