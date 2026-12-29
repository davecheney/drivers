//go:build microview

package main

import (
	"machine"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/spi"
	"tinygo.org/x/drivers/ssd1306"
	"tinygo.org/x/machine/gpio"
)

// The pins are from MicroView.h in https://github.com/geekammo/MicroView-Arduino-Library
// The display is in the center of the display memory.
var (
	bus spi.Bus = spi.NewATmega328P()

	// power enables the 3.3 V regulator of the display.
	power = gpio.NewPin(uint8(machine.PD4), gpio.ActiveHigh).Output()

	display = &ssd1306.Driver{
		Conn: &ssd1306.SPI{
			Conn: spi.Conn{
				Bus:       bus,
				CS:        gpio.NewPin(uint8(machine.PB2), gpio.ActiveLow).Output(),
				Frequency: 8_000_000,
			},
			DC: gpio.NewPin(uint8(machine.PB0), gpio.ActiveHigh).Output(),
		},
		Reset:        gpio.NewPin(uint8(machine.PD7), gpio.ActiveLow).Output(),
		Width:        64,
		Height:       48,
		ColumnOffset: 32,
		Buffer:       make([]byte, 64*48/8),
	}
)

func newDisplay() drivers.Displayer {
	power.Set(true)
	display.Start()
	return display
}
