//go:build rp2040

package bank

import (
	"device/rp"

	"tinygo.org/x/drivers/internal/rp2040"
	"tinygo.org/x/machine/gpio"
)

// SoC is the Bank of the pins of the chip.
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
