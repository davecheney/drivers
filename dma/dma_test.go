package dma

import (
	"testing"
	"unsafe"
)

func TestAlign(t *testing.T) {
	for _, line := range []int{32, 64} {
		for size := range 200 {
			b := align(size, line)
			if len(b) < size || len(b) >= size+line || len(b)%line != 0 || cap(b) != len(b) {
				t.Fatalf("size %d: length %d, capacity %d", size, len(b), cap(b))
			}
			if address := uintptr(unsafe.Pointer(unsafe.SliceData(b))); len(b) > 0 && address%uintptr(line) != 0 {
				t.Fatalf("size %d: address %#x", size, address)
			}
		}
	}
}
