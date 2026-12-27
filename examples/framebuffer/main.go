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
	colors := [...]uint32{0xff0000, 0x00ff00, 0x0000ff}
	for y := range fb.Height {
		row := fb.Pix[y*fb.Stride:][:fb.Width]
		for x := range row {
			row[x] = colors[x*len(colors)/fb.Width]
			if x == 0 || y == 0 || x == fb.Width-1 || y == fb.Height-1 {
				row[x] = 0xffffff
			}
		}
	}
	framebuffer.Flush(fb.Pix)
	for {
		time.Sleep(time.Second)
	}
}
