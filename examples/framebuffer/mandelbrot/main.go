// This example zooms into the Mandelbrot set on a Raspberry Pi or a BeagleBone Black. The fastest build for the 3B and 4B
// uses -scheduler=cores -gc=leaking -opt=2, and draws on each CPU core.
//
// Adapted from rp2-pio/examples/picovgamandel in github.com/tinygo-org/pio.
package main

import (
	"time"

	"tinygo.org/x/drivers/framebuffer"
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
)

// view is the part of the set to draw. x0, y0 is the top left corner.
type view struct {
	x0, y0, scale float64
	iter          int
}

func main() {
	fb, err := open()
	if err != nil {
		println("open:", err.Error())
		return
	}
	w, h := fb.Width, fb.Height
	r := newRenderer(fb)
	println("mandelbrot", w, "x", h)

	dest, step := 0, 0
	cx, cy, span := homeX, homeY, homeSpan
	for {
		d := destinations[dest]
		iter := iterBase + step*step/iterSpread
		if iter > d.iter {
			iter = d.iter
		}
		scale := span / float64(w)
		v := view{
			x0:    cx - span/2,
			y0:    cy - scale*float64(h)/2,
			scale: scale,
			iter:  iter,
		}
		start := time.Now()
		r.draw(v)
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

// newIters returns the memory that drawRow needs.
func newIters(fb *framebuffer.Buffer[pixel]) []int32 { return make([]int32, (fb.Width+7)&^7) }

func drawRow(fb *framebuffer.Buffer[pixel], v view, py int, iters []int32) {
	escapeRow(iters, v.x0, v.scale, v.y0+float64(py)*v.scale, v.iter)
	row := fb.Pix[py*fb.Stride:][:fb.Width]
	for px := range row {
		row[px] = newPixel(palette(int(iters[px]), v.iter))
	}
	framebuffer.Flush(row)
}

// palette leaves points in the set black and cycles the rest through three
// ramps. The result is 0xrrggbb.
func palette(iter, maxIter int) uint32 {
	if iter >= maxIter {
		return 0
	}
	v := uint32(iter&31) << 3
	switch (iter >> 5) % 3 {
	case 0:
		return v<<16 | (248 - v)
	case 1:
		return (248-v)<<16 | v<<8
	default:
		return (248-v)<<8 | v
	}
}
