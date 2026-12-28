// This example operates I2C devices from a serial terminal. Bus 0 is a
// controller on GP4 (SDA) and GP5 (SCL). Bus 1 is software on GP6 and GP7.
package main

import (
	"device/rp"
	"machine"
	"time"

	"tinygo.org/x/drivers/gpio"
	"tinygo.org/x/drivers/i2c"
	"tinygo.org/x/drivers/repl"
)

var (
	bus0 i2c.Bus = i2c.NewRP2040(rp.I2C0, 4, 5, 100_000)
	bus1 i2c.Bus = i2c.NewBitBang(gpio.NewPin(6, gpio.ActiveLow).OpenDrain(), gpio.NewPin(7, gpio.ActiveLow).OpenDrain(), 100_000)

	console = &repl.REPL{
		Port: machine.Serial,
		Commands: []repl.Command{
			repl.I2C(bus0, bus1),
		},
	}
)

func main() {
	for {
		console.Poll()
		time.Sleep(time.Millisecond)
	}
}
