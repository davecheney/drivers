package spi

import "errors"

var (
	errFrequency = errors.New("spi: frequency is too low")
	errLength    = errors.New("spi: buffers have different lengths")
	errPins      = errors.New("spi: pin is not available on this bus")
)

// NoPin is for a wire that the bus does not have.
const NoPin = 0xff

// pl022Divisors returns divisors for a bit rate near frequency that is not above it.
// The bit rate is clock / (prescale * rate), PL022 manual 3.3.4.
func pl022Divisors(clock, frequency uint32) (prescale, rate uint32, err error) {
	if frequency == 0 {
		return 0, 0, errFrequency
	}
	if frequency > clock/2 {
		frequency = clock / 2
	}
	for prescale = 2; prescale <= 254; prescale += 2 {
		divisor := prescale * frequency
		rate = (clock + divisor - 1) / divisor
		if rate <= 256 {
			return prescale, rate, nil
		}
	}
	return 0, 0, errFrequency
}
