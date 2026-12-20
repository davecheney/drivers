// Draws a zooming Mandelbrot set on the Raspberry Pi framebuffer.
// Adapted from rp2-pio/examples/picovgamandel in github.com/tinygo-org/pio.
package main

import (
	"image/color"
	"time"

	"tinygo.org/x/drivers/bcmfb"
)

type destination struct {
	cx, cy float64
	iter   int
}

var destinations = []destination{
	{-1.749204600, 0, 256},           // mini mandelbrot
	{-0.775683770, 0.136467370, 256}, // misiurewicz point
	{-1.401155189, 0, 384},           // feigenbaum point
	{-0.160701350, 1.037566500, 256}, // north spiral
	{-0.235125000, 0.827215000, 256}, // upper filament
	{0.001643722, -0.822467633, 256}, // deep spiral
	{0.292575500, -0.014997700, 256}, // elephant valley
	{-0.743643887, 0.131825904, 256}, // seahorse valley
}

const (
	homeX, homeY, homeSpan = -0.7, 0.0, 3.0
	zoom                   = 15.0 / 16
	maxZoom                = 4000
	panDivisor             = 8
	iterBase, iterSpread   = 48, 70
	rowsPerDisplay         = 16
)

func main() {
	display := bcmfb.New()
	if err := display.Configure(bcmfb.Config{}); err != nil {
		println("configure:", err.Error())
		return
	}
	w, h := display.Size()
	println("mandelbrot", w, "x", h)

	dest, step := 0, 0
	cx, cy, span := homeX, homeY, homeSpan
	for {
		d := destinations[dest]
		iter := iterBase + step*step/iterSpread
		if iter > d.iter {
			iter = d.iter
		}
		ySpan := span * float64(h) / float64(w)
		x0, y0 := cx-span/2, cy-ySpan/2
		start := time.Now()
		for py := int16(0); py < h; py++ {
			ci := y0 + float64(py)*ySpan/float64(h)
			for px := int16(0); px < w; px++ {
				cr := x0 + float64(px)*span/float64(w)
				display.SetPixel(px, py, palette(escape(cr, ci, iter), iter))
			}
			if py%rowsPerDisplay == rowsPerDisplay-1 {
				display.Display()
			}
		}
		display.Display()
		println("dest", dest, "step", step, "iter", iter, "ms", time.Since(start).Milliseconds())

		span *= zoom
		if span < homeSpan/maxZoom {
			dest = (dest + 1) % len(destinations)
			step = 0
			cx, cy, span = homeX, homeY, homeSpan
			continue
		}
		step++
		cx += (d.cx - cx) / panDivisor
		cy += (d.cy - cy) / panDivisor
	}
}

func escape(cr, ci float64, maxIter int) int {
	var zr, zi float64
	for n := 0; n < maxIter; n++ {
		zr2, zi2 := zr*zr, zi*zi
		if zr2+zi2 > 4 {
			return n
		}
		zr, zi = zr2-zi2+cr, 2*zr*zi+ci
	}
	return maxIter
}

// palette leaves points in the set black and cycles the rest through three
// ramps.
func palette(iter, maxIter int) color.RGBA {
	if iter >= maxIter {
		return color.RGBA{A: 255}
	}
	v := uint8(iter&31) << 3
	switch (iter >> 5) % 3 {
	case 0:
		return color.RGBA{v, 0, 248 - v, 255}
	case 1:
		return color.RGBA{248 - v, v, 0, 255}
	default:
		return color.RGBA{0, 248 - v, v, 255}
	}
}
