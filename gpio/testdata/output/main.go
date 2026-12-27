package main

import "tinygo.org/x/drivers/gpio"

type device struct {
	cs gpio.Output
	n  int
}

var (
	led gpio.Output = gpio.NewOutput(13, gpio.ActiveHigh)
	dev             = &device{cs: gpio.NewOutput(17, gpio.ActiveLow)}
)

//go:noinline
func setHigh() { led.Set(true) }

//go:noinline
func setLow() { dev.cs.Set(true) }

func main() {
	for {
		setHigh()
		setLow()
	}
}
