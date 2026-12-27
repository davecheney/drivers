//go:build rp2040

package gpio

import (
	"device/rp"

	"tinygo.org/x/drivers/internal/ascii"
	"tinygo.org/x/drivers/internal/rp2040"
)

// SoC is the Bank of the pins of the chip.
type SoC struct{}

// New returns the bank of the chip.
func New() SoC { return SoC{} }

const pins = 30

// Pins implements Bank.
func (SoC) Pins() int { return pins }

// Output implements Bank.
func (SoC) Output(pin uint8, p Polarity) Output { return NewOutput(pin, p) }

// Input implements Bank. It does not change the pull of the pin.
func (SoC) Input(pin uint8, p Polarity) Input {
	in := InputPin(pin)
	if p == ActiveLow {
		in |= InputPin(activeLow)
	}
	in.setup()
	return in
}

// State implements Bank.
func (SoC) State(pin uint8) (State, error) {
	if pin >= pins {
		panic("gpio: no such pin")
	}
	mask := uint32(1) << pin
	s := State{Function: FunctionAlternate, High: rp.SIO.GPIO_IN.HasBits(mask)}
	switch rp2040.Function(pin) {
	case rp2040.FunctionSIO:
		s.Function = FunctionInput
		if rp.SIO.GPIO_OE.HasBits(mask) {
			s.Function = FunctionOutput
		}
	case rp2040.FunctionNone:
		s.Function = FunctionUnused
	}
	return s, nil
}

// String returns the name of the bank.
func (SoC) String() string { return "RP2040" }

// OutputPin is an output pin. Bits 0-4 are the pin number, and bit 7 is set for active low.
// It is an integer because the compiler does not reduce Set to one store for a struct.
type OutputPin uint8

const activeLow OutputPin = 1 << 7

// NewOutput enables an output pin and sets it to inactive. It panics if the pin does not exist.
func NewOutput(offset uint8, p Polarity) OutputPin {
	pin := OutputPin(offset)
	if p == ActiveLow {
		pin |= activeLow
	}
	pin.setup()
	return pin
}

// setup is separate from NewOutput because a branch on the setup in NewOutput
// prevents evaluation of the pin at compile time.
func (p OutputPin) setup() {
	offset := uint8(p &^ activeLow)
	if offset > 29 {
		panic("gpio: no such pin")
	}
	mask := uint32(1) << offset
	p.Set(false)
	rp.SIO.GPIO_OE_SET.Set(mask)
	rp2040.SetFunction(offset, rp2040.FunctionSIO)
}

// Set implements Output.
func (p OutputPin) Set(active bool) {
	mask := uint32(1) << (p & 31)
	if active != (p&activeLow != 0) {
		rp.SIO.GPIO_OUT_SET.Set(mask)
	} else {
		rp.SIO.GPIO_OUT_CLR.Set(mask)
	}
}

// String returns the pin number and the polarity.
func (p OutputPin) String() string {
	s := "GP" + ascii.Itoa(int(p&^activeLow))
	if p&activeLow != 0 {
		return s + ", active low"
	}
	return s + ", active high"
}

// InputPin is an input pin, with the same bits as OutputPin.
type InputPin uint8

// NewInputPullUp enables an input pin and its pull-up. It panics if the pin does not exist.
func NewInputPullUp(offset uint8, p Polarity) InputPin {
	pin := InputPin(offset)
	if p == ActiveLow {
		pin |= InputPin(activeLow)
	}
	pin.setup()
	rp2040.EnablePullUp(offset)
	return pin
}

func (p InputPin) setup() {
	offset := uint8(p &^ InputPin(activeLow))
	if offset >= pins {
		panic("gpio: no such pin")
	}
	rp.SIO.GPIO_OE_CLR.Set(1 << offset)
	rp2040.SetFunction(offset, rp2040.FunctionSIO)
}

// Get implements Input.
func (p InputPin) Get() (active bool) {
	return rp.SIO.GPIO_IN.HasBits(1<<(p&31)) != (p&InputPin(activeLow) != 0)
}

// String returns the pin number and the polarity.
func (p InputPin) String() string { return OutputPin(p).String() }

// OpenDrainPin is an open-drain pin with a pull-up.
type OpenDrainPin uint8

// NewOpenDrain enables an open-drain pin and releases it. It panics if the pin does not exist.
func NewOpenDrain(offset uint8) OpenDrainPin {
	pin := OpenDrainPin(offset)
	pin.setup()
	return pin
}

func (p OpenDrainPin) setup() {
	if p > 29 {
		panic("gpio: no such pin")
	}
	p.Set(false)
	rp.SIO.GPIO_OUT_CLR.Set(1 << p)
	rp2040.EnablePullUp(uint8(p))
	rp2040.SetFunction(uint8(p), rp2040.FunctionSIO)
}

// Set implements OpenDrain. The output level is always low.
func (p OpenDrainPin) Set(low bool) {
	if low {
		rp.SIO.GPIO_OE_SET.Set(1 << (p & 31))
	} else {
		rp.SIO.GPIO_OE_CLR.Set(1 << (p & 31))
	}
}

// Get implements OpenDrain.
func (p OpenDrainPin) Get() (low bool) {
	return rp.SIO.GPIO_IN.Get()&(1<<(p&31)) == 0
}

// String returns the pin number.
func (p OpenDrainPin) String() string {
	return "GP" + ascii.Itoa(int(p))
}
