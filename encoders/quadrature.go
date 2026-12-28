// Package encoders operates rotary encoders.
package encoders

import (
	"sync/atomic"
)

// interrupt is a configured input pin.
type interrupt interface {
	Get() (active bool)

	// OnChange selects the function to call when the signal changes. The function runs in an interrupt handler.
	OnChange(handler func(active bool)) error
}

// Quadrature is a rotary encoder with two switches. Exchange A and B to change its direction.
type Quadrature struct {
	A, B interrupt

	// Precision is the number of changes for each position. The default is 4.
	Precision int

	state uint8 // bits 2-3 are the old state of A and B, and bits 0-1 the new state
	count atomic.Int32
}

// steps has the direction for each value of state. It is 0 if both switches changed, because the direction is not known.
var steps = [16]int8{0, -1, 1, 0, 1, 0, 0, -1, -1, 0, 0, 1, 0, 1, -1, 0}

// Start reads the switches and then follows their changes.
func (q *Quadrature) Start() error {
	q.state = q.read()
	if err := q.A.OnChange(q.change); err != nil {
		return err
	}
	return q.B.OnChange(q.change)
}

// change runs in an interrupt handler.
func (q *Quadrature) change(bool) {
	q.state = q.state<<2&0xf | q.read()
	q.count.Add(int32(steps[q.state]))
}

func (q *Quadrature) read() (state uint8) {
	if q.A.Get() {
		state = 2
	}
	if q.B.Get() {
		state |= 1
	}
	return state
}

// Position returns the position. It is 0 at the start.
func (q *Quadrature) Position() int {
	return int(q.count.Load()) / q.precision()
}

// SetPosition changes the position.
func (q *Quadrature) SetPosition(position int) {
	q.count.Store(int32(position * q.precision()))
}

func (q *Quadrature) precision() int {
	if q.Precision < 1 {
		return 4
	}
	return q.Precision
}
