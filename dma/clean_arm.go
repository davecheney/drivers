//go:build am335x || bcm2711 || bcm2835 || bcm2836 || bcm2837

package dma

import (
	"device/arm"
	"unsafe"
)

// Clean writes p from the cache to the memory. Call it before a device reads
// memory that is not in a Buffer.
func Clean[T any](p []T) {
	if len(p) > 0 {
		arm.CleanDCache(uintptr(unsafe.Pointer(unsafe.SliceData(p))), uintptr(len(p))*unsafe.Sizeof(p[0]))
	}
}
