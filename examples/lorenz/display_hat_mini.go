//go:build display_hat_mini && waveshare_rp2350_pizero

package main

import (
	"image/color"
	"machine"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/st7789"
)

var display st7789.Device

// Pimoroni Display HAT Mini (PIM589), https://pinout.xyz/pinout/display_hat_mini
// Header pins are from https://files.waveshare.com/wiki/RP2350-PiZero/RP2350-PiZero.pdf
func newDisplay() drivers.Displayer {
	machine.SPI1.Configure(machine.SPIConfig{
		Frequency: 40 * machine.MHz,
		SCK:       machine.SPI1_SCK_PIN, // header pin 23
		SDO:       machine.SPI1_SDO_PIN, // header pin 19
		SDI:       machine.NoPin,        // the HAT uses this header pin for DC
	})
	display = st7789.New(machine.SPI1,
		machine.NoPin,  // the HAT has no reset pin
		machine.GPIO12, // DC, header pin 21
		machine.GPIO7,  // CS, header pin 26
		machine.GPIO13) // backlight, header pin 33
	display.Configure(st7789.Config{Width: 240, Height: 320, Rotation: drivers.Rotation270})
	display.FillScreen(color.RGBA{0, 0, 0, 255})
	return &display
}
