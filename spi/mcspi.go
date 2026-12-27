package spi

// mcspiDivisor returns the divisor for the fastest clock that is not above frequency.
// The controller divides its clock by 1 to 4096.
func mcspiDivisor(clock, frequency uint32) (uint32, error) {
	if frequency == 0 || frequency < (clock+4095)/4096 {
		return 0, errFrequency
	}
	if frequency > clock {
		frequency = clock
	}
	return (clock + frequency - 1) / frequency, nil
}
