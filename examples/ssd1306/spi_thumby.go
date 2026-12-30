//go:build thumby

package main

import (
	"device/rp"

	"tinygo.org/x/machine/gpio"
	"tinygo.org/x/machine/spi"
	"tinygo.org/x/machine/ssd1306"
)

// The display of the Thumby is in the center of the display memory.
var (
	bus spi.Bus = spi.NewPL022(rp.SPI0,
		gpio.NewPin(18, gpio.ActiveHigh).WithFunction(gpio.FunctionSPI).Output(),
		gpio.NewPin(19, gpio.ActiveHigh).WithFunction(gpio.FunctionSPI).Output(),
		nil,
	)

	display = &ssd1306.Driver{
		Conn: &ssd1306.SPI{
			Conn: spi.Conn{
				Bus:       bus,
				CS:        gpio.NewPin(16, gpio.ActiveLow).Output(),
				Frequency: 10_000_000,
			},
			DC: gpio.NewPin(17, gpio.ActiveHigh).Output(),
		},
		Reset:        gpio.NewPin(20, gpio.ActiveLow).Output(),
		Width:        72,
		Height:       40,
		ColumnOffset: 28,
		Buffer:       make([]byte, 72*40/8),
	}
)
