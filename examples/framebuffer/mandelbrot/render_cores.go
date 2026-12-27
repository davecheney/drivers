//go:build !bcm2835 && !scheduler.none

package main

import (
	"runtime"
	"sync"
	"sync/atomic"

	"tinygo.org/x/drivers/framebuffer"
)

// renderer draws with one goroutine for each CPU core.
type renderer struct {
	fb      *framebuffer.Buffer[uint32]
	views   chan view
	nextRow atomic.Int32
	done    sync.WaitGroup
}

func newRenderer(fb *framebuffer.Buffer[uint32]) *renderer {
	r := &renderer{fb: fb, views: make(chan view)}
	for range runtime.NumCPU() {
		go r.work()
	}
	return r
}

func (r *renderer) draw(v view) {
	r.nextRow.Store(0)
	r.done.Add(runtime.NumCPU())
	for range runtime.NumCPU() {
		r.views <- v
	}
	r.done.Wait()
}

// work draws rows until none are left, for each view it receives. Rows are
// taken one at a time because their drawing times differ a lot.
func (r *renderer) work() {
	iters := newIters(r.fb)
	for v := range r.views {
		for {
			py := int(r.nextRow.Add(1) - 1)
			if py >= r.fb.Height {
				break
			}
			drawRow(r.fb, v, py, iters)
		}
		r.done.Done()
	}
}
