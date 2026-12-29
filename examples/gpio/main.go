package main

import (
	"time"

	"tinygo.org/x/machine/gpio"
)

var led = gpio.NewPin(25, gpio.ActiveHigh).Output()

func main() {
	for {
		led.Set(true)
		time.Sleep(500 * time.Millisecond)
		led.Set(false)
		time.Sleep(500 * time.Millisecond)
	}
}
