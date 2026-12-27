//go:build bcm2836 || bcm2837

package dma

const (
	cacheLine = 64
	busAlias  = 0xc0000000 // not through the VideoCore cache
)
