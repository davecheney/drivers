// This example is a small web server on the Ethernet port of the Raspberry Pi 1B, 2B and 3B.
// It gets an address with DHCP, prints it, and answers ping. It starts from U-Boot.
package main

import (
	"time"

	"tinygo.org/x/drivers/eth"
	"tinygo.org/x/drivers/usbhost"
)

var (
	nic = &eth.LAN95xx{MAC: eth.VideoCoreMAC}

	usb = &usbhost.Host{
		Controller: usbhost.NewDWC2(),
		Drivers:    []usbhost.Driver{nic},
	}

	web   server
	frame [eth.MaxFrame]byte
)

func main() {
	mac, err := eth.VideoCoreMAC()
	if err != nil {
		println(err.Error())
		return
	}
	if err := web.start(mac); err != nil {
		println(err.Error())
		return
	}
	if err := usb.Start(); err != nil {
		println(err.Error())
		return
	}
	println("connect the Ethernet cable")
	connected := false
	for {
		check(usb.Poll())
		if nic.Link() != connected {
			connected = !connected
			println("link", connected)
			if connected {
				check(web.connect())
			}
		}
		if connected {
			exchange()
		}
		time.Sleep(100 * time.Microsecond)
	}
}

// exchange moves one frame in each direction. The server operates only when it has no frame to send,
// so the last frame of a connection goes before the server closes it.
func exchange() {
	n, err := nic.Receive(frame[:])
	check(err)
	if n > 0 {
		web.stack.IngressEthernet(frame[:n]) // an error is a frame that is not for this server
	}
	n, err = web.stack.EgressEthernet(frame[:])
	check(err)
	if n > 0 {
		check(nic.Send(frame[:n]))
		return
	}
	check(web.poll())
}

func check(err error) {
	if err != nil {
		println(err.Error())
	}
}
