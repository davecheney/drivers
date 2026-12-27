// Package gpio provides pins that are fully configured values.
package gpio

import "errors"

var errNoPin = errors.New("gpio: no such pin")

// Output is a pin that drives a signal.
type Output interface {
	// Start sets the signal to inactive and enables the output.
	Start() error

	// Set makes the signal active or inactive.
	Set(active bool)
}

// Polarity is the level at which a signal is active.
type Polarity bool

const (
	ActiveHigh Polarity = false
	ActiveLow  Polarity = true
)
