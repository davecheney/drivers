//go:build raspberrypi_3b

package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/gpio"
	"tinygo.org/x/drivers/repl"
)

var console = &repl.REPL{
	Port:     machine.Serial,
	Commands: []repl.Command{repl.GPIO(gpio.New(), gpio.NewFirmware())},
}

func main() {
	for {
		console.Poll()
		time.Sleep(time.Millisecond)
	}
}
