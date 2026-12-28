//go:build !thumby

package main

import (
	"device/rp"

	"tinygo.org/x/drivers/i2c"
	"tinygo.org/x/drivers/ssd1306"
)

// A module with 128x64 pixels on GP4 (SDA) and GP5 (SCL).
// Some modules have the address ssd1306.Address.
var (
	bus i2c.Bus = i2c.NewRP2040(rp.I2C0, 4, 5, 400_000)

	display = &ssd1306.Driver{
		Conn:   &ssd1306.I2C{Bus: bus, Address: ssd1306.Address_128_32},
		Buffer: make([]byte, 128*64/8),
	}
)
