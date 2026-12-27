// Package gpio provides pins that are fully configured values.
package gpio

// Output is a pin that drives a signal.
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
