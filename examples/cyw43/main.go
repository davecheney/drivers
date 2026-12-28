// This example is a small web server on the Wi-Fi of the Raspberry Pi Zero W and 3B.
// It gets an address with DHCP, prints it, and answers ping. It starts from U-Boot.
// NDM.md has the commands that download the three files and set the name and the password of the network.
package main

import (
	_ "embed"
	"time"

	"tinygo.org/x/drivers/cyw43"
	"tinygo.org/x/drivers/sdhcd"
)

//go:embed firmware.bin
var firmware []byte

//go:embed settings.txt
var settings []byte

//go:embed channels.bin
var channels []byte

// Set these with -ldflags.
var network, password string

var web server

func main() {
	wifi := &cyw43.Driver{
		Controller: sdhcd.NewSDHCI(),
		Power:      power,
		Firmware:   firmware,
		Settings:   settings,
		Channels:   channels,
	}
	start := time.Now()
	if err := wifi.Start(); err != nil {
		println(err.Error())
		return
	}
	println("the Wi-Fi started in", time.Since(start).Milliseconds(), "ms")
	if err := web.start(wifi.MAC); err != nil {
		println(err.Error())
		return
	}
	for {
		if !wifi.Link() {
			web.poll(wifi) // it prints that the link is off
			println("joining", network)
			if err := wifi.Join(network, password); err != nil {
				println(err.Error())
				time.Sleep(5 * time.Second)
				continue
			}
		}
		web.poll(wifi)
		time.Sleep(100 * time.Microsecond)
	}
}
