// Package bank shows and changes the pins of a chip that a person selects at run time.
package bank

import "tinygo.org/x/machine/gpio"

// Output is an output pin of a Bank.
type Output interface {
	// Set makes the signal active or inactive.
	Set(active bool)
}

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
	Output(pin uint8, p gpio.Polarity) Output

	// Input makes a pin an input without a pull.
	Input(pin uint8, p gpio.Polarity) Input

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
