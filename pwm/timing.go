package pwm

import "time"

type timing struct {
	divisor uint32 // of the clock, in units of 1/16
	counts  uint32 // in one period
	level   uint32 // number of active counts
}

// rp2040Timing returns the settings for a counter with a clock in Hz, RP2040 datasheet 4.5.2.
func rp2040Timing(clock uint32, period, active time.Duration) (timing, error) {
	const (
		maxDivisor = 255<<4 | 15
		maxCounts  = 0xffff // a signal that stays active needs this number in the 16-bit level
	)
	if period <= 0 || period > time.Second {
		return timing{}, errPeriod
	}
	// The clock pulses in one period, in units of 1/16.
	pulses := (uint64(period)*uint64(clock)*16 + uint64(time.Second)/2) / uint64(time.Second)
	divisor := max((pulses+maxCounts-1)/maxCounts, 16)
	counts := (pulses + divisor/2) / divisor
	if divisor > maxDivisor || counts < 2 {
		return timing{}, errPeriod
	}
	active = min(max(active, 0), period)
	level := (uint64(active)*counts + uint64(period)/2) / uint64(period)
	return timing{divisor: uint32(divisor), counts: uint32(counts), level: uint32(level)}, nil
}
