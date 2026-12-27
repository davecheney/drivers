package main

import "tinygo.org/x/drivers/framebuffer"

// drawBars draws three bars from left to right, with a border of one pixel.
func drawBars[T ~uint16 | ~uint32](fb *framebuffer.Buffer[T], colors [3]T, border T) {
	for y := range fb.Height {
		row := fb.Pix[y*fb.Stride:][:fb.Width]
		for x := range row {
			row[x] = colors[x*len(colors)/fb.Width]
			if x == 0 || y == 0 || x == fb.Width-1 || y == fb.Height-1 {
				row[x] = border
			}
		}
	}
	framebuffer.Flush(fb.Pix)
}
