package main

import "tinygo.org/x/drivers/gpio"

type device struct {
	cs interface{ Set(active bool) }
	n  int
}

// boardLED and led are as in a file for a board and a program that uses it.
var boardLED = gpio.NewPin(bank+13, gpio.ActiveHigh)

var (
	led = boardLED.Output()
	dev = &device{cs: gpio.NewPin(bank+17, gpio.ActiveLow).Output()}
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
