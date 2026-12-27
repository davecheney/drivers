// Package framebuffer opens memory that a display reads all the time.
package framebuffer

import "tinygo.org/x/drivers/dma"

// Buffer is an open framebuffer. The pixel at x, y is Pix[y*Stride+x].
type Buffer[T ~uint16 | ~uint32] struct {
	Pix           []T
	Stride        int // pixels from one row to the next
	Width, Height int
}

// Flush makes a part of Pix visible. Each CPU core can flush its own part.
func Flush[T any](p []T) { dma.Clean(p) }
