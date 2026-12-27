// Package dma provides memory that a device can read and write directly.
package dma

import "unsafe"

// align returns memory that starts at a multiple of line and uses only whole lines.
func align(size, line int) []byte {
	size = (size + line - 1) / line * line
	b := make([]byte, size+line-1)
	offset := -int(uintptr(unsafe.Pointer(unsafe.SliceData(b)))) & (line - 1)
	return b[offset:][:size:size]
}
