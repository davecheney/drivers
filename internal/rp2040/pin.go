//go:build rp2040 || rp2350

// Package rp2040 has register access that the drivers for the RP2040 and the RP2350 share.
package rp2040

import (
	"device/rp"
	"runtime/volatile"
	"unsafe"
)

// Pin functions, RP2040 datasheet 2.19.2.
const (
	FunctionSPI  = 1
	FunctionI2C  = 3
	FunctionPWM  = 4
	FunctionSIO  = 5
	FunctionNone = 31
)

// SetFunction connects a pin to a peripheral.
func SetFunction(pin uint8, function uint32) {
	pad := (*volatile.Register32)(unsafe.Add(unsafe.Pointer(rp.PADS_BANK0), uintptr(pin)*4+4))
	pad.ReplaceBits(rp.PADS_BANK0_GPIO0_IE, rp.PADS_BANK0_GPIO0_IE|rp.PADS_BANK0_GPIO0_OD, 0)
	ctrl := (*volatile.Register32)(unsafe.Add(unsafe.Pointer(rp.IO_BANK0), uintptr(pin)*8+4))
	ctrl.Set(function)
	if isolated != 0 {
		pad.ClearBits(isolated) // after the function, so that the pin has no glitch
	}
}

// Function returns the function of a pin.
func Function(pin uint8) uint32 {
	ctrl := (*volatile.Register32)(unsafe.Add(unsafe.Pointer(rp.IO_BANK0), uintptr(pin)*8+4))
	return ctrl.Get() & rp.IO_BANK0_GPIO0_CTRL_FUNCSEL_Msk
}

// DisablePull disables the pull-up and the pull-down of a pin.
func DisablePull(pin uint8) {
	pad := (*volatile.Register32)(unsafe.Add(unsafe.Pointer(rp.PADS_BANK0), uintptr(pin)*4+4))
	pad.ClearBits(rp.PADS_BANK0_GPIO0_PUE | rp.PADS_BANK0_GPIO0_PDE)
}

// EnablePullUp enables the pull-up of a pin and disables the pull-down.
func EnablePullUp(pin uint8) {
	pad := (*volatile.Register32)(unsafe.Add(unsafe.Pointer(rp.PADS_BANK0), uintptr(pin)*4+4))
	pad.ReplaceBits(rp.PADS_BANK0_GPIO0_PUE, rp.PADS_BANK0_GPIO0_PUE|rp.PADS_BANK0_GPIO0_PDE, 0)
}
