//go:build beaglebone_black

package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/i2c"
	"tinygo.org/x/drivers/repl"
	"tinygo.org/x/drivers/repl/bank"
	"tinygo.org/x/drivers/spi"
	"tinygo.org/x/machine/gpio"
)

var (
	// The device is on P9_22 (SCK), P9_18 (SDO), P9_21 (SDI) and P9_17 (CS).
	device = &spi.Conn{
		Bus:       spi.NewMcSPI0(),
		CS:        gpio.NewPin(5, gpio.ActiveLow).Output(),
		Frequency: 1_000_000,
	}

	console = &repl.REPL{
		Port: machine.Serial,
		Commands: []repl.Command{
			repl.GPIO(bank.New(0), bank.New(1), bank.New(2), bank.New(3)),
			repl.SPI(device),
			repl.I2C(i2c.NewAM335x(0, 400_000), i2c.NewAM335x(1, 100_000), i2c.NewAM335x(2, 100_000)),
		},
	}
)

func main() {
	for {
		console.Poll()
		time.Sleep(time.Millisecond)
	}
}
