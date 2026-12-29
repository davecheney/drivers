package pwm

import (
	"testing"
	"time"
)

func TestRP2040Timing(t *testing.T) {
	for _, clock := range []uint32{48_000_000, 125_000_000, 200_000_000} {
		for period := 100 * time.Nanosecond; period < 80*time.Millisecond; period += period/97 + 1 {
			for _, active := range []time.Duration{-1, 0, period / 3, period / 2, period, 2 * period} {
				got, err := rp2040Timing(clock, period, active)
				if err != nil {
					t.Fatalf("%d, %v: %v", clock, period, err)
				}
				if got.divisor < 16 || got.divisor > 0xfff || got.counts < 2 || got.counts > 0xffff || got.level > got.counts {
					t.Fatalf("%d, %v: %+v does not fit in the registers", clock, period, got)
				}
				// Half a count, and the rounding of the clock pulses to 1/16.
				count := float64(got.divisor) / 16 / float64(clock) * 1e9
				if e := count*float64(got.counts) - float64(period); e > 0.54*count || e < -0.54*count {
					t.Fatalf("%d, %v: %+v has an error of %f ns", clock, period, got, e)
				}
				if got.divisor > 17 && got.counts < 60_000 {
					t.Fatalf("%d, %v: %+v does not use the full counter", clock, period, got)
				}
				want := float64(min(max(active, 0), period)) / float64(period) * float64(got.counts)
				if e := float64(got.level) - want; e > 0.51 || e < -0.51 {
					t.Fatalf("%d, %v: active %v gives %+v", clock, period, active, got)
				}
			}
		}
	}
	for _, period := range []time.Duration{-1, 0, 1, 200 * time.Millisecond, time.Second, 1 << 62} {
		if _, err := rp2040Timing(125_000_000, period, period/2); err != errPeriod {
			t.Errorf("%v: got %v", period, err)
		}
	}
	// 440 Hz is 284091 clock pulses.
	if got, _ := rp2040Timing(125_000_000, time.Second/440, time.Second/880); got != (timing{divisor: 70, counts: 64935, level: 32467}) {
		t.Errorf("got %+v", got)
	}
}
