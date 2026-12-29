//go:build raspberrypi_zero_w

package main

import (
	"tinygo.org/x/drivers/internal/bcm283x"
	"tinygo.org/x/machine/gpio"
)

var power = gpio.NewPin(41, gpio.ActiveHigh).Output() // WL_ON

func init() {
	bcm283x.SetFunction(43, bcm283x.FunctionAlt0) // WIFI_CLK, bcm2835-rpi-zero-w.dts in Linux
}
