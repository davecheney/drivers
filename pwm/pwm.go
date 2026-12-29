// Package pwm provides pins that repeat a pulse.
package pwm

import (
	"errors"
	"time"
)

var errPeriod = errors.New("pwm: period is not possible")

// Output is a pin that repeats a pulse.
type Output interface {
	// Set makes the signal active for a part of each period.
	// If active is zero, the signal stays inactive and period has no effect.
	// If active is not less than period, the signal stays active.
	Set(period, active time.Duration) error
}
