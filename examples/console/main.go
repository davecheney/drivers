//go:build beaglebone_black

// This example shows a REPL on an HDMI monitor and on the serial port of a BeagleBone Black.
// The input comes from a USB keyboard and from the serial port.
package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/console"
	"tinygo.org/x/drivers/framebuffer"
	"tinygo.org/x/drivers/gpio"
	"tinygo.org/x/drivers/i2c"
	"tinygo.org/x/drivers/repl"
	"tinygo.org/x/drivers/tda19988"
	"tinygo.org/x/drivers/usbhid"
	"tinygo.org/x/drivers/usbhost"
	"tinygo.org/x/tinyfont/freemono"
)

var (
	i2c0 = i2c.NewAM335x(0, 400_000)
	hdmi = &tda19988.Device{Bus: i2c0}

	keyboard = &usbhid.Keyboard{}
	usb      = &usbhost.Host{
		Controller: usbhost.NewMUSB1(),
		Drivers:    []usbhost.Driver{keyboard},
	}
)

// terminal is a serial port, and also a screen with a keyboard.
type terminal struct {
	repl.Port
	screen *console.Device[uint16]
	key    byte // the next character from the keyboard, or 0
}

func (t *terminal) Write(p []byte) (int, error) {
	t.screen.Write(p)
	return t.Port.Write(p)
}

func (t *terminal) Buffered() int {
	for t.key == 0 {
		event, ok := keyboard.Read()
		if !ok {
			return t.Port.Buffered()
		}
		if event.Pressed {
			t.key = byte(event.Rune())
		}
	}
	return 1 + t.Port.Buffered()
}

func (t *terminal) ReadByte() (byte, error) {
	if key := t.key; key != 0 {
		t.key = 0
		return key, nil
	}
	return t.Port.ReadByte()
}

func main() {
	screen, err := open()
	if err != nil {
		println(err.Error())
		return
	}
	columns, rows := screen.Size()
	println("console", columns, "x", rows)
	port := &terminal{Port: machine.Serial, screen: screen}
	port.Write([]byte("BeagleBone Black\r\n> "))
	console := &repl.REPL{
		Port: port,
		Commands: []repl.Command{
			repl.GPIO(gpio.New(0), gpio.New(1), gpio.New(2), gpio.New(3)),
			repl.I2C(i2c0),
			repl.USB(usb),
		},
	}
	if err := usb.Start(); err != nil {
		println(err.Error())
	}
	for {
		if err := usb.Poll(); err != nil {
			port.Write([]byte(err.Error() + "\r\n"))
		}
		console.Poll()
		time.Sleep(time.Millisecond)
	}
}

func open() (*console.Device[uint16], error) {
	mode := framebuffer.Mode1280x720
	var edid [128]byte
	if err := hdmi.EDID(&edid); err == nil {
		if best, err := framebuffer.EDIDMode(&edid); err == nil {
			mode = best
		}
	}
	println("mode", mode.Width, mode.Height, mode.Clock, "x", mode.FrontX, mode.SyncX, mode.BackX, "y", mode.FrontY, mode.SyncY, mode.BackY, "low", mode.SyncLow)
	fb, err := framebuffer.OpenLCDC[uint16](mode)
	if err != nil {
		return nil, err
	}
	const white, black = 0xffff, 0x0000
	return console.New(fb, &freemono.Bold9pt7b, white, black), hdmi.Start(mode)
}
