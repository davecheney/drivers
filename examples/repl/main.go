//go:build !qemu && !raspberrypi_3b && !beaglebone_black && !xiao_esp32c3

package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/repl"
	"tinygo.org/x/drivers/repl/bank"
)

var (
	console = &repl.REPL{
		Port: machine.Serial,
		Commands: []repl.Command{
			repl.GPIO(bank.New()),
		},
	}
)

func main() {
	for {
		console.Poll()
		time.Sleep(time.Millisecond)
	}
}
