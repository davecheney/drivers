// Package i2c has the I2C controllers that are not in tinygo.org/x/machine/i2c yet.
package i2c

import "errors"

var (
	errNoAck     = errors.New("i2c: device did not accept the data")
	errAddress   = errors.New("i2c: address is missing or reserved")
	errTimeout   = errors.New("i2c: timeout")
	errBus       = errors.New("i2c: bus is not available")
	errFrequency = errors.New("i2c: frequency is not possible")
	errPins      = errors.New("i2c: pin is not available on this bus")
)

// check returns an error for a transfer that no bus can do.
func check(address uint8) error {
	if address < 0x08 || address > 0x77 {
		return errAddress
	}
	return nil
}
