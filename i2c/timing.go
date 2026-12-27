package i2c

// timing contains counts of the controller clock.
type timing struct {
	low, high uint32 // of SCL
	hold      uint32 // of SDA after the falling edge of SCL
	spike     uint32 // maximum length of a spike that the filter removes
}

// dwTiming returns the settings of a DesignWare controller for a frequency up to 1 MHz.
// They are the same as in i2c_set_baudrate of the Pico SDK, but the result is not above frequency.
func dwTiming(clock, frequency uint32) (timing, error) {
	if frequency == 0 || frequency > 1_000_000 {
		return timing{}, errFrequency
	}
	period := (clock + frequency - 1) / frequency
	t := timing{low: period * 3 / 5}
	t.high = period - t.low
	t.hold = clock*3/10_000_000 + 1 // 300 ns
	if frequency == 1_000_000 {
		t.hold = clock*3/25_000_000 + 1 // 120 ns
	}
	t.spike = max(1, t.low/16)
	if t.low > 0xffff || t.high > 0xffff || t.low < 8 || t.high < 8 || t.hold > t.low-2 {
		return timing{}, errFrequency
	}
	return t, nil
}
