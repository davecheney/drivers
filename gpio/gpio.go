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
