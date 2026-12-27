//go:build raspberrypi_3b

package main

import "tinygo.org/x/drivers/gpio"

var power = gpio.NewFirmware().Output(1, gpio.ActiveHigh) // WL_ON
