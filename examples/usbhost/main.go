// This example prints the keys and the mouse motion of USB devices, and the first bytes of a USB disk.
// The command "usb 0 tree" prints the devices. It runs on the Raspberry Pi Zero W, 1B, 2B and 3B, and starts from U-Boot.
package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/repl"
	"tinygo.org/x/drivers/usbhid"
	"tinygo.org/x/drivers/usbhost"
	"tinygo.org/x/drivers/usbmsc"
)

var (
	keyboard = &usbhid.Keyboard{}
	mouse    = &usbhid.Mouse{}
	disk     = &usbmsc.Disk{}

	usb = &usbhost.Host{
		Controller: usbhost.NewDWC2(),
		Drivers:    []usbhost.Driver{keyboard, mouse, disk},
	}

	console = &repl.REPL{
		Port:     machine.Serial,
		Commands: []repl.Command{repl.USB(usb)},
	}
)

func main() {
	if err := usb.Start(); err != nil {
		println(err.Error())
		return
	}
	println("connect a device")
	hadDisk := false
	for {
		console.Poll()
		if err := usb.Poll(); err != nil {
			println(err.Error())
		}
		for {
			event, ok := keyboard.Read()
			if !ok {
				break
			}
			println("key", event.Key, "modifiers", event.Modifiers, "pressed", event.Pressed, string(event.Rune()))
		}
		if x, y, buttons := mouse.Read(); x != 0 || y != 0 {
			println("mouse", x, y, "buttons", buttons)
		}
		if disk.Connected() != hadDisk {
			hadDisk = !hadDisk
			if hadDisk {
				readDisk()
			}
		}
		time.Sleep(time.Millisecond)
	}
}

func readDisk() {
	blocks, size := disk.Size()
	println("disk with", blocks, "blocks of", size, "bytes")
	block := make([]byte, size)
	if err := disk.ReadBlocks(block, 0); err != nil {
		println(err.Error())
		return
	}
	for _, b := range block[:16] {
		print(b, " ")
	}
	println()
}
