//go:build raspberrypi_3b

package main

import "tinygo.org/x/drivers/gpio"

var power = gpio.NewFirmwarePin(1, gpio.ActiveHigh).Output() // WL_ON
