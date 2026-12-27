//go:build bcm2835

package dma

const (
	cacheLine = 32         // ARM1176JZF-S TRM 7.2
	busAlias  = 0x40000000 // through the coherent L2 cache, BCM2835 ARM Peripherals 1.2.3
)
