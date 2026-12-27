//go:build microview

package main

import (
	"machine"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/gpio"
	"tinygo.org/x/drivers/spi"
	"tinygo.org/x/drivers/ssd1306"
)

// The display is in the center of the display memory.
var (
	bus spi.Bus = spi.NewATmega328P()

	// power enables the 3.3 V regulator of the display.
	power gpio.Output = gpio.NewOutput(uint8(machine.OLED_PWR), gpio.ActiveHigh)

	display = &ssd1306.Device{
		Conn: &ssd1306.SPI{
			Conn: spi.Conn{
				Bus:       bus,
				CS:        gpio.NewOutput(uint8(machine.OLED_CS), gpio.ActiveLow),
				Frequency: 8_000_000,
			},
			DC: gpio.NewOutput(uint8(machine.OLED_DC), gpio.ActiveHigh),
		},
		Reset:        gpio.NewOutput(uint8(machine.OLED_RST), gpio.ActiveLow),
		Width:        64,
		Height:       48,
		ColumnOffset: 32,
		Buffer:       make([]byte, 64*48/8),
	}
)

func newDisplay() drivers.Displayer {
	power.Set(true)
	if err := display.Start(); err != nil {
		println(err.Error())
	}
	return display
}
