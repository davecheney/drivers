//go:build raspberrypi_3b

package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/gpio"
	"tinygo.org/x/drivers/repl"
	"tinygo.org/x/drivers/usbhost"
)

var (
	usb = &usbhost.Host{Controller: usbhost.NewDWC2()}

	console = &repl.REPL{
		Port: machine.Serial,
		Commands: []repl.Command{
			repl.GPIO(gpio.New(), gpio.NewFirmware()),
			repl.USB(usb),
		},
	}
)

func main() {
	if err := usb.Start(); err != nil {
		println(err.Error())
		return
	}
	for {
		console.Poll()
		if err := usb.Poll(); err != nil {
			println(err.Error())
		}
		time.Sleep(time.Millisecond)
	}
}
