//go:build waveshare_rp2350_pizero

package main

import (
	"device/rp"
	"time"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/st7789"
	"tinygo.org/x/machine/gpio"
	"tinygo.org/x/machine/spi"
)

const maxTrail = 3000

// Pimoroni Display HAT Mini (PIM589), https://pinout.xyz/pinout/display_hat_mini
// Header pins are from https://files.waveshare.com/wiki/RP2350-PiZero/RP2350-PiZero.pdf
var display = &st7789.Driver{
	Conn: spi.Conn{
		Bus: spi.NewPL022(rp.SPI1,
			gpio.NewPin(10, gpio.ActiveHigh).WithFunction(gpio.FunctionSPI).Output(), // header pin 23
			gpio.NewPin(11, gpio.ActiveHigh).WithFunction(gpio.FunctionSPI).Output(), // header pin 19
			nil,
		),
		CS:        gpio.NewPin(7, gpio.ActiveLow).Output(), // header pin 26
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
