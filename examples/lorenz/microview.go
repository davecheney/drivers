//go:build microview && !ssd1306 && !ssd1306_128x32 && !ssd1306_64x48 && !ili9341 && !ili9325 && !st7789 && !st7735

package main

import (
	"machine"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/ssd1306"
)

var (
	buf [64 * 48 / 8]byte
	// A package level display is made static at compile time.
	display = ssd1306.NewSPI(machine.SPI0, machine.OLED_DC, machine.OLED_RST, machine.OLED_CS)
)

func newDisplay() drivers.Displayer {
	// OLED_PWR enables the 3.3V regulator for the OLED.
	machine.OLED_PWR.Configure(machine.PinConfig{Mode: machine.PinOutput})
	machine.OLED_PWR.High()
	machine.SPI0.Configure(machine.SPIConfig{Frequency: 8_000_000})
	// A 64x48 panel shows columns 32 to 95 of the 128 column controller RAM.
	display.Configure(ssd1306.Config{Width: 64, Height: 48, ResetCol: ssd1306.ResetValue{32, 95}, Buffer: buf[:]})
	display.ClearDisplay()
	return display
}
