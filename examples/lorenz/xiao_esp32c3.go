//go:build xiao_esp32c3

package main

import (
	"time"

	"tinygo.org/x/drivers"
	"tinygo.org/x/machine/gpio"
	"tinygo.org/x/machine/i2c"
	"tinygo.org/x/machine/ssd1306"
)

const maxTrail = 1000

// A module with 128x64 pixels on D4 (SDA) and D5 (SCL).
var (
	bus = i2c.NewESP32C3(
		gpio.NewPin(6, gpio.ActiveLow).WithFunction(gpio.FunctionI2CSDA).OpenDrain(),
		gpio.NewPin(7, gpio.ActiveLow).WithFunction(gpio.FunctionI2CSCL).OpenDrain(),
		400_000,
	)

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
