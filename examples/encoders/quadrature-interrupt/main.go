// This example prints the position of the rotary encoder of the Adafruit MacroPad RP2040.
package main

import (
	"time"

	"tinygo.org/x/drivers/encoders"
	"tinygo.org/x/drivers/gpio"
)

var knob = &encoders.Quadrature{
	A: gpio.NewInputPullUp(18, gpio.ActiveLow),
	B: gpio.NewInputPullUp(17, gpio.ActiveLow),
}

func main() {
	if err := knob.Start(); err != nil {
		println(err.Error())
		return
	}
	for last := 0; ; time.Sleep(10 * time.Millisecond) {
		if position := knob.Position(); position != last {
			println("position", position)
			last = position
		}
	}
}
