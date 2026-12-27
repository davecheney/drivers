//go:build rp2040

// Package rp2040 has register access that the drivers for this chip share.
package rp2040

import (
	"device/rp"
	"runtime/volatile"
	"unsafe"
)

// Pin functions, RP2040 datasheet 2.19.2.
const (
	FunctionSPI = 1
	FunctionI2C = 3
	FunctionSIO = 5
)

// SetFunction connects a pin to a peripheral.
func SetFunction(pin uint8, function uint32) {
	pad := (*volatile.Register32)(unsafe.Add(unsafe.Pointer(rp.PADS_BANK0), uintptr(pin)*4+4))
	pad.ReplaceBits(rp.PADS_BANK0_GPIO0_IE, rp.PADS_BANK0_GPIO0_IE|rp.PADS_BANK0_GPIO0_OD, 0)
	ctrl := (*volatile.Register32)(unsafe.Add(unsafe.Pointer(rp.IO_BANK0), uintptr(pin)*8+4))
	ctrl.Set(function)
}

// EnablePullUp enables the pull-up of a pin and disables the pull-down.
func EnablePullUp(pin uint8) {
	pad := (*volatile.Register32)(unsafe.Add(unsafe.Pointer(rp.PADS_BANK0), uintptr(pin)*4+4))
	pad.ReplaceBits(rp.PADS_BANK0_GPIO0_PUE, rp.PADS_BANK0_GPIO0_PUE|rp.PADS_BANK0_GPIO0_PDE, 0)
}
