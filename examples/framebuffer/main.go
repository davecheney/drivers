//go:build !beaglebone_black

// This example draws red, green and blue bars with a white border on a Raspberry Pi.
package main

import (
	"time"

	"tinygo.org/x/drivers/framebuffer"
)

func main() {
	fb, err := framebuffer.OpenVideoCore[uint32](640, 480)
	if err != nil {
		println(err.Error())
		return
	}
	println("size", fb.Width, fb.Height, "stride", fb.Stride)
	drawBars(fb, [...]uint32{0xff0000, 0x00ff00, 0x0000ff}, 0xffffff)
	for {
		time.Sleep(time.Second)
	}
}
