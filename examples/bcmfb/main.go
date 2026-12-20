// Draws a colour gradient and a white frame on the Raspberry Pi framebuffer.
package main

import (
	"image/color"

	"tinygo.org/x/drivers/bcmfb"
)

func main() {
	display := bcmfb.New()
	if err := display.Configure(bcmfb.Config{}); err != nil {
		println("configure:", err.Error())
		return
	}
	w, h := display.Size()
	for y := int16(0); y < h; y++ {
		for x := int16(0); x < w; x++ {
			c := color.RGBA{R: uint8(int(x) * 255 / int(w)), G: uint8(int(y) * 255 / int(h)), B: 128, A: 255}
			if x < 4 || y < 4 || x >= w-4 || y >= h-4 {
				c = color.RGBA{255, 255, 255, 255}
			}
			display.SetPixel(x, y, c)
		}
	}
	display.Display()
	println("drew", w, "x", h)
}
