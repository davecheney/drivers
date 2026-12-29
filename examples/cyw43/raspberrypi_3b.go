//go:build raspberrypi_3b

package main

import (
	"tinygo.org/x/machine/gpio"
	"tinygo.org/x/machine/videocore"
)

var power = videocore.NewPin(1, gpio.ActiveHigh).Output() // WL_ON
