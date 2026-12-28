//go:build xiao_esp32c3

package main

import (
	"time"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/i2c"
	"tinygo.org/x/drivers/ssd1306"
)

const maxTrail = 1000

// A module with 128x64 pixels on D4 (SDA) and D5 (SCL).
var (
	bus i2c.Bus = i2c.NewESP32C3(6, 7, 400_000)

	display = &ssd1306.Driver{
		Conn:   &ssd1306.I2C{Bus: bus, Address: ssd1306.Address_128_32},
		Buffer: make([]byte, 128*64/8),
	}
)

func newDisplay() drivers.Displayer {
	for {
		err := display.Start()
		if err == nil {
			return display
		}
		println(err.Error())
		time.Sleep(time.Second)
	}
}
