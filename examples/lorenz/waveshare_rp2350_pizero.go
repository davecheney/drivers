//go:build waveshare_rp2350_pizero

package main

import (
	"device/rp"
	"time"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/spi"
	"tinygo.org/x/drivers/st7789"
	"tinygo.org/x/machine/gpio"
)

const maxTrail = 3000

// Pimoroni Display HAT Mini (PIM589), https://pinout.xyz/pinout/display_hat_mini
// Header pins are from https://files.waveshare.com/wiki/RP2350-PiZero/RP2350-PiZero.pdf
var display = &st7789.Driver{
	Conn: spi.Conn{
		Bus:       spi.NewPL022(rp.SPI1, 10, 11, spi.NoPin), // header pins 23 and 19
		CS:        gpio.NewPin(7, gpio.ActiveLow).Output(),  // header pin 26
		Frequency: 40_000_000,
	},
	DC:        gpio.NewPin(12, gpio.ActiveHigh).Output(), // header pin 21
	Backlight: gpio.NewPin(13, gpio.ActiveHigh).Output(), // header pin 33
	Width:     240,
	Height:    320,
	Rotation:  drivers.Rotation270,
}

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
