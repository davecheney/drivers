// Package gpio operates the pins of a chip.
//
// NewPin describes a pin and writes no registers. A method such as Output
// configures the pin, and returns a new value that operates it:
//
//	led := gpio.NewPin(25, gpio.ActiveHigh).Output()
//	led.Set(true)
//
// Another call of such a method configures the pin again. The program must then use the new value.
package gpio

// Output is an output pin of a Bank.
type Output interface {
	// Set makes the signal active or inactive.
	Set(active bool)
}

// Polarity is the level at which a signal is active.
type Polarity bool

const (
	ActiveHigh Polarity = false
	ActiveLow  Polarity = true
)

// Input is an input pin of a Bank.
type Input interface {
	// Get reports whether the signal is active.
	Get() (active bool)
}

// Bank is a device that has a number of pins. The first pin is 0.
// Its methods panic if the pin does not exist.
type Bank interface {
	// Pins returns the number of pins.
	Pins() int

	// Output makes a pin an output and sets it to inactive.
	Output(pin uint8, p Polarity) Output

	// Input makes a pin an input without a pull.
	Input(pin uint8, p Polarity) Input

	// State returns the present state of a pin and does not change it.
	State(pin uint8) (State, error)
}

// State is the state of one pin of a Bank.
type State struct {
	Function Function
	High     bool // the level at the pin
}

// Function is the use of a pin.
type Function uint8

const (
	FunctionInput Function = iota
	FunctionOutput
	FunctionAlternate // another device of the chip uses the pin
	FunctionUnused    // the pin is not connected to a device
)
