//go:build bcm2835 || scheduler.none

package main

import "tinygo.org/x/drivers/framebuffer"

// renderer draws without goroutines. TinyGo has no goroutines on the BCM2835.
type renderer struct {
	fb    *framebuffer.Buffer[uint32]
	iters []int32
}

func newRenderer(fb *framebuffer.Buffer[uint32]) *renderer {
	return &renderer{fb, newIters(fb)}
}

func (r *renderer) draw(v view) {
	for py := range r.fb.Height {
		drawRow(r.fb, v, py, r.iters)
	}
}
