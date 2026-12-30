//go:build xiao_esp32c3

package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/repl"
	"tinygo.org/x/drivers/repl/bank"
	"tinygo.org/x/machine/gpio"
	"tinygo.org/x/machine/i2c"
)

var console = &repl.REPL{
	Port: machine.Serial,
	Commands: []repl.Command{
		repl.GPIO(bank.New()),
		repl.I2C(i2c.NewESP32C3(
			gpio.NewPin(6, gpio.ActiveLow).WithFunction(gpio.FunctionI2CSDA).OpenDrain(), // D4
			gpio.NewPin(7, gpio.ActiveLow).WithFunction(gpio.FunctionI2CSCL).OpenDrain(), // D5
			100_000,
		)),
	},
}

func main() {
	for {
		console.Poll()
		time.Sleep(time.Millisecond)
	}
}
