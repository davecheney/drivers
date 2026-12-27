// This example sends bytes to an SPI device from a serial terminal.
// Connect GP19 to GP16 to receive the bytes that it sends.
package main

import (
	"device/rp"
	"machine"
	"time"

	"tinygo.org/x/drivers/gpio"
	"tinygo.org/x/drivers/repl"
	"tinygo.org/x/drivers/spi"
)

var (
	bus spi.Bus = spi.NewPL022(rp.SPI0, 18, 19, 16)

	device = &spi.Conn{
		Bus:       bus,
		CS:        gpio.NewOutput(17, gpio.ActiveLow),
		Frequency: 1_000_000,
	}

	console = &repl.REPL{
		Port: machine.Serial,
		Commands: []repl.Command{
			repl.SPI("spi", device, spi.Mode0),
		},
	}
)

func main() {
	for {
		console.Poll()
		time.Sleep(time.Millisecond)
	}
}
