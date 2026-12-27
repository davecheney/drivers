package main

import (
	"time"

	"tinygo.org/x/drivers/gpio"
)

var led gpio.Output = gpio.NewOutput(25, gpio.ActiveHigh)

func main() {
	for {
		led.Set(true)
		time.Sleep(500 * time.Millisecond)
		led.Set(false)
		time.Sleep(500 * time.Millisecond)
	}
}
