//go:build rp2350

package bank

import (
	"device/rp"

	"tinygo.org/x/drivers/internal/rp2040"
	"tinygo.org/x/machine/gpio"
)

// SoC is the Bank of the pins of the chip. The RP2350A has 30 pins, and the RP2350B has 48.
type SoC struct{}

// New returns the bank of the chip.
func New() SoC { return SoC{} }

const pins = rp2040.Pins

// Pins implements Bank.
func (SoC) Pins() int { return pins }

// Output implements Bank.
func (SoC) Output(pin uint8, p gpio.Polarity) Output { return gpio.NewPin(pin, p).Output() }

// Input implements Bank.
func (SoC) Input(pin uint8, p gpio.Polarity) Input { return gpio.NewPin(pin, p).Input() }

// State implements Bank.
func (SoC) State(pin uint8) (State, error) {
	if pin >= pins {
		panic("bank: no such pin")
	}
	// Pins 32 to 47 have their own registers, RP2350 datasheet 3.1.3.
	level, enabled := rp.SIO.GPIO_IN.Get(), rp.SIO.GPIO_OE.Get()
	if pin >= 32 {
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
