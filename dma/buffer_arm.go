//go:build am335x || bcm2835 || bcm2836 || bcm2837

package dma

import (
	"device/arm"
	"unsafe"
)

// Buffer is memory that the program and a device share. It contains only whole cache lines.
type Buffer struct {
	data []byte
}

// NewBuffer allocates a buffer with at least size bytes.
func NewBuffer(size int) *Buffer {
	b := &Buffer{align(size, cacheLine)}
	b.Invalidate(len(b.data)) // the allocator wrote to the memory
	return b
}

// Bytes returns the memory for the program.
func (b *Buffer) Bytes() []byte { return b.data }

// Address returns the address of the buffer on the bus of the device.
func (b *Buffer) Address() uint32 { return uint32(b.address()) | busAlias }

// Flush writes the first n bytes from the cache to the memory. Call it before the device reads them.
func (b *Buffer) Flush(n int) {
	if n > 0 {
		arm.CleanDCache(b.address(), uintptr(n))
	}
}

// Invalidate removes the first n bytes from the cache. Call it before the device writes them,
// because the cache can write to the memory later. Call it again before the program reads them.
func (b *Buffer) Invalidate(n int) {
	if n > 0 {
		arm.InvalidateDCache(b.address(), uintptr(n))
	}
}

func (b *Buffer) address() uintptr { return uintptr(unsafe.Pointer(unsafe.SliceData(b.data))) }
