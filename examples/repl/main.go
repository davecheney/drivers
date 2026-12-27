//go:build !qemu && !raspberrypi_3b && !beaglebone_black && !xiao_esp32c3

package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/gpio"
	"tinygo.org/x/drivers/repl"
)

var (
	console = &repl.REPL{
		Port: machine.Serial,
		Commands: []repl.Command{
			repl.GPIO(gpio.New()),
		},
	}
)

func main() {
	for {
		console.Poll()
		time.Sleep(time.Millisecond)
	}
}
