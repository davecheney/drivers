//go:build am335x

// Package am335x has register access that the drivers for this chip share.
package am335x

import (
	"runtime/volatile"
	"unsafe"
)

// Clock control registers. arch/arm/include/asm/arch-am33xx/cpu.h in U-Boot.
const (
	ClockLCDC  = 0x44e00018
	ClockUSB   = 0x44e0001c // both ports
	ClockSPI0  = 0x44e0004c
	ClockSPI1  = 0x44e00050
	ClockI2C0  = 0x44e004b8
	ClockI2C1  = 0x44e00048
	ClockI2C2  = 0x44e00044
	ClockGPIO0 = 0x44e00408
	ClockGPIO1 = 0x44e000ac // GPIO2 and GPIO3 follow
)

// EnableModule turns on the clock of a peripheral and waits until its registers are accessible.
func EnableModule(clock uintptr) {
	ctrl := Register(clock)
	ctrl.ReplaceBits(2, 3, 0)
	for ctrl.HasBits(3 << 16) {
	}
}

// Register returns the register at an address.
func Register(address uintptr) *volatile.Register32 {
	return (*volatile.Register32)(unsafe.Pointer(address))
}

// FunctionGPIO connects a pad to the GPIO.
const FunctionGPIO = 7

// Bits of a pad register.
const (
	padFunction    = 7
	padPullDisable = 1 << 3
	padPullUp      = 1 << 4
	padInput       = 1 << 5
)

// Runs of pins with consecutive pads. gpio-ranges in Linux am33xx-l4.dtsi.
var padRanges = [...]struct{ pin, pad, count uint8 }{
	{0, 82, 8}, {8, 52, 4}, {12, 94, 4}, {16, 71, 2}, {18, 135, 1}, {19, 108, 2},
	{21, 73, 1}, {22, 8, 2}, {26, 10, 2}, {28, 74, 1}, {29, 81, 1}, {30, 28, 2},
	{32 + 0, 0, 8}, {32 + 8, 90, 4}, {32 + 12, 12, 16}, {32 + 28, 30, 4},
	{64 + 0, 34, 18}, {64 + 18, 77, 4}, {64 + 22, 56, 10},
	{96 + 0, 66, 5}, {96 + 5, 98, 2}, {96 + 7, 75, 2}, {96 + 13, 141, 1}, {96 + 14, 100, 8},
}

// pad returns the register of a pin, or nil if the pin has no pad. Each bank has 32 pins.
func pad(pin uint8) *volatile.Register32 {
	for _, r := range padRanges {
		if pin >= r.pin && pin-r.pin < r.count {
			return Register(0x44e10800 + uintptr(pin-r.pin+r.pad)*4)
		}
	}
	return nil
}

// Function returns the function of a pin. It is false if the pin has no pad.
func Function(pin uint8) (function uint32, ok bool) {
	p := pad(pin)
	if p == nil {
		return 0, false
	}
	return p.Get() & padFunction, true
}

// SetFunction connects a pin to a peripheral and enables its input. The pull does not change.
func SetFunction(pin uint8, function uint32) {
	if p := pad(pin); p != nil {
		p.ReplaceBits(function|padInput, padFunction|padInput, 0)
	}
}

// DisablePull disconnects the pull-up or the pull-down of a pin.
func DisablePull(pin uint8) {
	if p := pad(pin); p != nil {
		p.SetBits(padPullDisable)
	}
}

// EnablePullUp enables the pull-up of a pin.
func EnablePullUp(pin uint8) {
	if p := pad(pin); p != nil {
		p.ReplaceBits(padPullUp, padPullUp|padPullDisable, 0)
	}
}
