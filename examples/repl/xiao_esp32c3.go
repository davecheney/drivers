//go:build xiao_esp32c3

package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/i2c"
	"tinygo.org/x/drivers/repl"
	"tinygo.org/x/drivers/repl/bank"
)

var console = &repl.REPL{
	Port: machine.Serial,
	Commands: []repl.Command{
		repl.GPIO(bank.New()),
		repl.I2C(i2c.NewESP32C3(6, 7, 100_000)), // D4 (SDA) and D5 (SCL)
	},
}

func main() {
	for {
		console.Poll()
		time.Sleep(time.Millisecond)
	}
}
