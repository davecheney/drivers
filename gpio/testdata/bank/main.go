package main

import "tinygo.org/x/drivers/gpio"

type device struct {
	cs gpio.Output
	n  int
}

var (
	bank = gpio.New()

	led = bank.Output(13, gpio.ActiveHigh)
	dev = &device{cs: bank.Output(17, gpio.ActiveLow)}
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
