//go:build !am335x

package main

import "tinygo.org/x/drivers/gpio"

var bank = gpio.New()
