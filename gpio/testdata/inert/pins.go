//go:build pins

package main

import "tinygo.org/x/drivers/gpio"

var (
	LED = gpio.NewPin(13, gpio.ActiveHigh)
	CS  = gpio.NewPin(17, gpio.ActiveLow)
)
