// Package tmp102 implements a driver for the TMP102 digital temperature sensor.
//
// Datasheet: https://download.mikroe.com/documents/datasheets/tmp102-data-sheet.pdf
package tmp102 // import "tinygo.org/x/drivers/tmp102"

import "tinygo.org/x/drivers/i2c"

// Driver operates a sensor. The sensor measures continuously and needs no setup.
type Driver struct {
	Conn i2c.Conn // the address is from 0x48 to 0x4B, up to 400 kHz

	buf [2]byte
}

// Connected reports whether the sensor responds and has its default configuration.
func (d *Driver) Connected() bool {
	err := i2c.ReadRegister(&d.Conn, RegConfiguration, d.buf[:])
	return err == nil && d.buf == [2]byte{0x60, 0xA0}
}

// ReadTemperature returns the temperature in thousandths of a degree Celsius.
func (d *Driver) ReadTemperature() (int32, error) {
	if err := i2c.ReadRegister(&d.Conn, RegTemperature, d.buf[:]); err != nil {
		return 0, err
	}
	// The upper 12 bits are the temperature in units of 0.0625 degrees.
	raw := int32(int16(uint16(d.buf[0])<<8|uint16(d.buf[1])) >> 4)
	return raw * 625 / 10, nil
}
