package i2c

import "testing"

func TestESPTimings(t *testing.T) {
	const clock = 40_000_000
	for frequency := uint32(1000); frequency <= 1_000_000; frequency += 13 {
		got, err := espTimings(clock, frequency)
		if err != nil {
			t.Fatalf("%d: %v", frequency, err)
		}
		if got.divisor > 256 || got.low-1 > 511 || got.high-got.wait > 511 || got.wait > 127 {
			t.Fatalf("%d: %+v does not fit in the registers", frequency, got)
		}
		if uint64(got.divisor)*uint64(got.low+got.high)*uint64(frequency) < clock {
			t.Fatalf("%d: %+v is too fast", frequency, got)
		}
		// NXP UM10204 table 10, in ns.
		minLow, minHigh := uint32(4700), uint32(4000)
		if frequency > 400_000 {
			minLow, minHigh = 500, 260
		} else if frequency > 100_000 {
			minLow, minHigh = 1300, 600
		}
		if low, high := got.low*got.divisor*25, got.high*got.divisor*25; low < minLow || high < minHigh {
			t.Fatalf("%d: low is %d ns and high is %d ns", frequency, low, high)
		}
	}
	for _, frequency := range []uint32{0, 999, 1_000_001} {
		if _, err := espTimings(clock, frequency); err != errFrequency {
			t.Errorf("%d: error is %v", frequency, err)
		}
	}
}
