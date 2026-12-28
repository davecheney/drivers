//go:build beaglebone_black

package main

import (
	"time"

	"tinygo.org/x/drivers/framebuffer"
	"tinygo.org/x/drivers/i2c"
	"tinygo.org/x/drivers/tda19988"
)

var hdmi = &tda19988.Driver{Bus: i2c.NewAM335x(0, 400_000)}

func main() {
	mode := framebuffer.Mode1280x720
	fb, err := framebuffer.OpenLCDC[uint16](mode)
	if err != nil {
		println("display controller:", err.Error())
		return
	}
	drawBars(fb, [...]uint16{0xf800, 0x07e0, 0x001f}, 0xffff)
	if err := hdmi.Start(mode); err != nil {
		println("HDMI:", err.Error())
		return
	}
	connected, err := hdmi.Connected()
	println("size", fb.Width, fb.Height, "monitor", connected)
	var monitor [128]byte
	if err := hdmi.EDID(&monitor); err != nil {
		println("monitor data:", err.Error())
	} else {
		// The first detailed timing is the best mode of the monitor. EDID 1.4, 3.10.2.
		t := monitor[54:]
		println("best mode", int(t[2])|int(t[4]&0xf0)<<4, int(t[5])|int(t[7]&0xf0)<<4)
	}
	for {
		time.Sleep(time.Second)
	}
}
