//go:build !qemu

package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/gpio"
	"tinygo.org/x/drivers/repl"
)

var (
	led gpio.Output = gpio.NewOutput(25, gpio.ActiveHigh)

	console = &repl.REPL{
		Port: machine.Serial,
		Commands: []repl.Command{
			repl.Output(led),
		},
	}
)

func main() {
	for {
		console.Poll()
		time.Sleep(time.Millisecond)
	}
}
