//go:build bcm2711 || bcm2835 || bcm2836 || bcm2837

// Package bcm283x has register access that the drivers for these chips share.
package bcm283x

import (
	"device/bcm"
	"runtime/volatile"
	"unsafe"
)

const gpio = bcm.PeripheralBase + 0x200000

// Pin functions, BCM2835 ARM Peripherals section 6.1.
const (
	FunctionInput  = 0
	FunctionOutput = 1
	FunctionAlt0   = 4
	FunctionAlt3   = 7
)

// SetFunction connects a pin to a peripheral. 10 pins share a register, so two CPU cores must not call it at the same time.
func SetFunction(pin uint8, function uint32) {
	(*[6]volatile.Register32)(unsafe.Pointer(uintptr(gpio)))[pin/10].ReplaceBits(function, 7, pin%10*3)
}
