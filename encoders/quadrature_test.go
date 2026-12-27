package encoders

import (
	"errors"
	"testing"

	"tinygo.org/x/drivers/gpio"
)

type pin struct {
	active  bool
	handler func(bool)
	err     error
}

var _ gpio.Interrupt = (*pin)(nil)

func (p *pin) Get() bool { return p.active }

func (p *pin) OnChange(handler func(bool)) error {
	p.handler = handler
	return p.err
}

func (p *pin) set(active bool) {
	if p.active != active {
		p.active = active
		p.handler(active)
	}
}

// turn moves the switches through a number of changes. Between two positions of the encoder there are 4.
func turn(a, b *pin, changes int) {
	order := [4][2]bool{{false, false}, {true, false}, {true, true}, {false, true}}
	now := 0
	for order[now] != [2]bool{a.active, b.active} {
		now++
	}
	for ; changes > 0; changes-- {
		now = (now + 1) % 4
		a.set(order[now][0])
		b.set(order[now][1])
	}
	for ; changes < 0; changes++ {
		now = (now + 3) % 4
		a.set(order[now][0])
		b.set(order[now][1])
	}
}

func TestTurn(t *testing.T) {
	for _, start := range [][2]bool{{false, false}, {true, true}, {true, false}} {
		a, b := &pin{active: start[0]}, &pin{active: start[1]}
		q := &Quadrature{A: a, B: b}
		if err := q.Start(); err != nil {
			t.Fatal(err)
		}
		for _, step := range []struct{ changes, want int }{
			{0, 0}, {4, 1}, {8, 3}, {-4, 2}, {-16, -2}, {3, -1}, {1, -1}, {4, 0},
		} {
			turn(a, b, step.changes)
			if got := q.Position(); got != step.want {
				t.Errorf("start %v: position %d after %d changes, want %d", start, got, step.changes, step.want)
			}
		}
	}
}

func TestExchange(t *testing.T) {
	a, b := &pin{}, &pin{}
	q := &Quadrature{A: b, B: a}
	q.Start()
	turn(a, b, 8)
	if got := q.Position(); got != -2 {
		t.Errorf("position %d, want -2", got)
	}
}

// TestBounce checks that a contact that opens and closes many times does not change the position.
func TestBounce(t *testing.T) {
	a, b := &pin{}, &pin{}
	q := &Quadrature{A: a, B: b, Precision: 1}
	q.Start()
	for range 9 {
		a.set(!a.active)
	}
	if got := q.Position(); got != 1 {
		t.Errorf("position %d, want 1", got)
	}
}

func TestSetPosition(t *testing.T) {
	for _, precision := range []int{0, 1, 2, 4} {
		a, b := &pin{}, &pin{}
		q := &Quadrature{A: a, B: b, Precision: precision}
		q.Start()
		q.SetPosition(-7)
		if got := q.Position(); got != -7 {
			t.Errorf("precision %d: position %d, want -7", precision, got)
		}
		turn(a, b, 4)
		want := map[int]int{0: -6, 1: -3, 2: -5, 4: -6}[precision]
		if got := q.Position(); got != want {
			t.Errorf("precision %d: position %d, want %d", precision, got, want)
		}
	}
}

func TestStartError(t *testing.T) {
	want := errors.New("no channel")
	for _, q := range []*Quadrature{{A: &pin{err: want}, B: &pin{}}, {A: &pin{}, B: &pin{err: want}}} {
		if err := q.Start(); err != want {
			t.Errorf("error %v, want %v", err, want)
		}
	}
}
