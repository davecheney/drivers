// Package gpio provides pins that are fully configured values.
package gpio

// Output is a pin that drives a signal.
type Output interface {
	// Set makes the signal active or inactive.
	Set(active bool)
}

// OpenDrain is a pin on a wire that other devices can pull low too.
type OpenDrain interface {
	// Set pulls the wire low or releases it.
	Set(low bool)

	// Get reports whether this pin or a device pulls the wire low.
	Get() (low bool)
}

// Polarity is the level at which a signal is active.
type Polarity bool

const (
	ActiveHigh Polarity = false
	ActiveLow  Polarity = true
)

// Input is a pin that reads a signal.
type Input interface {
	// Get reports whether the signal is active.
	Get() (active bool)
}

// Interrupt is an input that calls a function when its signal changes.
type Interrupt interface {
	Input

	// OnChange selects the function to call, or none if it is nil. The function runs in an
	// interrupt handler, so it must not wait, allocate memory or use a bus.
	// Two changes that are close together can cause one call, with the last state.
	OnChange(handler func(active bool)) error
}

// Bank is a device that has a number of pins. The first pin is 0.
// Its methods panic if the pin does not exist.
type Bank interface {
	// Pins returns the number of pins.
	Pins() int

	// Output makes a pin an output and sets it to inactive.
	Output(pin uint8, p Polarity) Output

	// Input makes a pin an input.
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
