//go:build raspberrypi_3b

package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/repl"
	"tinygo.org/x/drivers/repl/bank"
)

var console = &repl.REPL{
	Port:     machine.Serial,
	Commands: []repl.Command{repl.GPIO(bank.New(), bank.NewFirmware())},
}

func main() {
	for {
		console.Poll()
		time.Sleep(time.Millisecond)
	}
}
