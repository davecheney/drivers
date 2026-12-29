// This example sends bytes to an SPI device from a serial terminal.
// Connect GP19 to GP16 to receive the bytes that it sends.
package main

import (
	"device/rp"
	"machine"
	"time"

	"tinygo.org/x/drivers/repl"
	"tinygo.org/x/machine/gpio"
	"tinygo.org/x/machine/spi"
)

var (
	bus spi.Bus = spi.NewPL022(rp.SPI0,
		gpio.NewPin(18, gpio.ActiveHigh).WithFunction(gpio.FunctionSPI).Output(),
		gpio.NewPin(19, gpio.ActiveHigh).WithFunction(gpio.FunctionSPI).Output(),
		gpio.NewPin(16, gpio.ActiveHigh).WithFunction(gpio.FunctionSPI).Input(),
	)

	device = &spi.Conn{
		Bus:       bus,
		CS:        gpio.NewPin(17, gpio.ActiveLow).Output(),
		Frequency: 1_000_000,
	}

	console = &repl.REPL{
		Port: machine.Serial,
		Commands: []repl.Command{
			repl.SPI(device),
		},
	}
)

func main() {
	for {
		console.Poll()
		time.Sleep(time.Millisecond)
	}
}
