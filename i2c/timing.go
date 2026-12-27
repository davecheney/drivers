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

const omapSampleClock = 12_000_000

// omapTiming returns the SCLL and SCLH settings of an OMAP controller, for 25 kHz to 400 kHz.
// The controller adds 7 to low and 5 to high.
func omapTiming(frequency uint32) (timing, error) {
	if frequency < 25_000 || frequency > 400_000 {
		return timing{}, errFrequency
	}
	period := (omapSampleClock + frequency - 1) / frequency
	low := period - period/2
	if frequency > 100_000 {
		low = period * 3 / 5 // fast mode has a longer low time, NXP UM10204 table 10
	}
	return timing{low: low - 7, high: period - low - 5}, nil
}

// espTiming contains counts of the controller clock, and the divisor for that clock.
type espTiming struct {
	divisor   uint32
	low, high uint32 // of SCL
	wait      uint32 // the part of high in which the controller waits for SCL
}

// espTimings returns the settings of an ESP32-C3 controller for 1 kHz to 1 MHz.
// The registers have 9 bits for low, 9 bits for the rest of high and 7 bits for wait.
func espTimings(clock, frequency uint32) (espTiming, error) {
	if frequency < 1000 || frequency > 1_000_000 {
		return espTiming{}, errFrequency
	}
	t := espTiming{divisor: clock/(frequency*1024) + 1}
	period := (clock + t.divisor*frequency - 1) / (t.divisor * frequency)
	t.low = period - period/2
	if frequency > 100_000 {
		t.low = (period*3 + 4) / 5 // fast mode has a longer low time, NXP UM10204 table 10
	}
	t.high = period - t.low
	t.wait = min(t.high/2-2, 127)
	return t, nil
}
