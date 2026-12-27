package spi

// avrClock returns the SPR bits of SPCR and the SPI2X bit of SPSR for the fastest clock that is
// not above frequency. The divisors are 2 to 128, ATmega328P datasheet table 19-5.
func avrClock(clock, frequency uint32) (control, double uint8, err error) {
	for shift := uint8(0); shift < 7; shift++ {
		clock /= 2
		if clock > frequency {
			continue
		}
		if shift == 6 {
			return 3, 0, nil
		}
		return shift / 2, 1 - shift%2, nil
	}
	return 0, 0, errFrequency
}
