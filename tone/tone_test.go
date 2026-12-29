package tone

import (
	"testing"
	"time"
)

type fakePWM struct{ period, active time.Duration }

func (p *fakePWM) Set(period, active time.Duration) error {
	p.period, p.active = period, active
	return nil
}

func TestDriver(t *testing.T) {
	var p fakePWM
	s := Driver{Output: &p}
	s.SetNote(A4)
	if want := time.Duration(A4.Period()); p.period != want {
		t.Errorf("A4 has period %v, want %v", p.period, want)
	}
	if p.active != p.period/2 {
		t.Errorf("active for %v of %v", p.active, p.period)
	}
	s.SetNote(0)
	if p.active != 0 {
		t.Error("note 0 is not silent")
	}
	s.SetNote(C4)
	s.Stop()
	if p.active != 0 {
		t.Error("Stop does not stop the sound")
	}
}
