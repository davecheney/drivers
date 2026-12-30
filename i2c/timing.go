package i2c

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
