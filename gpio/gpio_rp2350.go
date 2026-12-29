//go:build rp2350

package gpio

import (
	"device/rp"

	"tinygo.org/x/drivers/internal/ascii"
	"tinygo.org/x/drivers/internal/rp2040"
)

// SoC is the Bank of the pins of the chip. The RP2350A has 30 pins, and the RP2350B has 48.
type SoC struct{}

// New returns the bank of the chip.
func New() SoC { return SoC{} }

const pins = rp2040.Pins

// Pins implements Bank.
func (SoC) Pins() int { return pins }

// Output implements Bank.
func (SoC) Output(pin uint8, p Polarity) Output { return NewPin(pin, p).Output() }

// Input implements Bank.
func (SoC) Input(pin uint8, p Polarity) Input { return NewPin(pin, p).Input() }

// State implements Bank.
func (SoC) State(pin uint8) (State, error) {
	if pin >= pins {
		panic("gpio: no such pin")
	}
	level, enabled := rp.SIO.GPIO_IN.Get(), rp.SIO.GPIO_OE.Get()
	if pin&highPins != 0 {
		level, enabled = rp.SIO.GPIO_HI_IN.Get(), rp.SIO.GPIO_HI_OE.Get()
	}
	mask := uint32(1) << (pin & 31)
	s := State{Function: FunctionAlternate, High: level&mask != 0}
	switch rp2040.Function(pin) {
	case rp2040.FunctionSIO:
		s.Function = FunctionInput
		if enabled&mask != 0 {
			s.Function = FunctionOutput
		}
	case rp2040.FunctionNone:
		s.Function = FunctionUnused
	}
	return s, nil
}

// String returns the name of the bank.
func (SoC) String() string { return "RP2350" }

// RP2350Pin is a pin that is not configured. Bits 0-5 are the pin number, and bit 7 is set for active low.
// The types of the pins are integers because the compiler does not reduce Set to one store for a struct.
type RP2350Pin uint8

const (
	activeLow = 1 << 7
	highPins  = 1 << 5 // pins 32 to 47 have their own registers, RP2350 datasheet 3.1.3
)

// NewPin returns a pin and writes no registers. It panics if the pin does not exist.
func NewPin(number uint8, p Polarity) RP2350Pin {
	if number >= pins {
		panic("gpio: no such pin")
	}
	if p == ActiveLow {
		number |= activeLow
	}
	return RP2350Pin(number)
}

// Output makes the pin an output and sets it to inactive.
func (p RP2350Pin) Output() RP2350OutputPin {
	out := RP2350OutputPin(p)
	out.setup()
	return out
}

// Input makes the pin an input without a pull.
func (p RP2350Pin) Input() RP2350InputPin {
	in := RP2350InputPin(p)
	rp2040.DisablePull(uint8(p &^ activeLow))
	in.setup()
	return in
}

// InputPullUp makes the pin an input and enables its pull-up.
func (p RP2350Pin) InputPullUp() RP2350InputPin {
	in := RP2350InputPin(p)
	rp2040.EnablePullUp(uint8(p &^ activeLow))
	in.setup()
	return in
}

// String returns the pin number and the polarity.
func (p RP2350Pin) String() string {
	s := "GP" + ascii.Itoa(int(p&^activeLow))
	if p&activeLow != 0 {
		return s + ", active low"
	}
	return s + ", active high"
}

// RP2350OutputPin is an output pin.
type RP2350OutputPin uint8

// setup is separate from Output because a branch on the setup in Output
// prevents evaluation of the pin at compile time.
func (p RP2350OutputPin) setup() {
	mask := uint32(1) << (p & 31)
	p.Set(false)
	if p&highPins != 0 {
		rp.SIO.GPIO_HI_OE_SET.Set(mask)
	} else {
		rp.SIO.GPIO_OE_SET.Set(mask)
	}
	rp2040.SetFunction(uint8(p&^activeLow), rp2040.FunctionSIO)
}

// Set implements Output.
func (p RP2350OutputPin) Set(active bool) {
	mask := uint32(1) << (p & 31)
	high := active != (p&activeLow != 0)
	switch {
	case p&highPins != 0 && high:
		rp.SIO.GPIO_HI_OUT_SET.Set(mask)
	case p&highPins != 0:
		rp.SIO.GPIO_HI_OUT_CLR.Set(mask)
	case high:
		rp.SIO.GPIO_OUT_SET.Set(mask)
	default:
		rp.SIO.GPIO_OUT_CLR.Set(mask)
	}
}

// String returns the pin number and the polarity.
func (p RP2350OutputPin) String() string { return RP2350Pin(p).String() }

// RP2350InputPin is an input pin.
type RP2350InputPin uint8

func (p RP2350InputPin) setup() {
	mask := uint32(1) << (p & 31)
	if p&highPins != 0 {
		rp.SIO.GPIO_HI_OE_CLR.Set(mask)
	} else {
		rp.SIO.GPIO_OE_CLR.Set(mask)
	}
	rp2040.SetFunction(uint8(p&^activeLow), rp2040.FunctionSIO)
}

// Get implements Input.
func (p RP2350InputPin) Get() (active bool) {
	mask := uint32(1) << (p & 31)
	if p&highPins != 0 {
		return rp.SIO.GPIO_HI_IN.HasBits(mask) != (p&activeLow != 0)
	}
	return rp.SIO.GPIO_IN.HasBits(mask) != (p&activeLow != 0)
}

// String returns the pin number and the polarity.
func (p RP2350InputPin) String() string { return RP2350Pin(p).String() }
