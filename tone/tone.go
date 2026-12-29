// Package tone plays notes on a speaker.
package tone

import (
	"time"

	"tinygo.org/x/drivers/pwm"
)

// Driver operates a speaker or a buzzer on a PWM pin. The sound is a square wave, which is generally harsh.
type Driver struct {
	Output pwm.Output
}

// Stop stops the sound.
func (d Driver) Stop() error {
	return d.Output.Set(0, 0)
}

// SetPeriod plays a sound with a period in nanoseconds. A period of 0 stops the sound.
func (d Driver) SetPeriod(period uint64) error {
	p := time.Duration(period)
	return d.Output.Set(p, p/2)
}

// SetNote plays a note. For example, SetNote(A4) plays 440 Hz.
func (d Driver) SetNote(note Note) error {
	return d.SetPeriod(note.Period())
}
