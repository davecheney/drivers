//go:build rp2040

package gpio

import (
	"device/rp"
	"runtime/volatile"
	"unsafe"
)

// OutputPin is an output pin. Bits 0-4 are the pin number, and bit 7 is set for active low.
// It is an integer because the compiler does not reduce Set to one store for a struct.
type OutputPin uint8

const activeLow OutputPin = 1 << 7

// NewOutput enables an output pin and sets it to inactive. It panics if the pin does not exist.
func NewOutput(offset uint8, p Polarity) OutputPin {
	pin := OutputPin(offset)
	if p == ActiveLow {
		pin |= activeLow
	}
	pin.setup()
	return pin
}

// setup is separate from NewOutput because a branch on the setup in NewOutput
// prevents evaluation of the pin at compile time.
func (p OutputPin) setup() {
	offset := uint8(p &^ activeLow)
	if offset > 29 {
		panic("gpio: no such pin")
	}
	mask := uint32(1) << offset
	p.Set(false)
	rp.SIO.GPIO_OE_SET.Set(mask)
	pad := (*volatile.Register32)(unsafe.Add(unsafe.Pointer(rp.PADS_BANK0), uintptr(offset)*4+4))
	pad.ReplaceBits(rp.PADS_BANK0_GPIO0_IE, rp.PADS_BANK0_GPIO0_IE|rp.PADS_BANK0_GPIO0_OD, 0)
	// IO_BANK0 GPIOn_CTRL.FUNCSEL = SIO, RP2040 datasheet 2.19.6.1.
	ctrl := (*volatile.Register32)(unsafe.Add(unsafe.Pointer(rp.IO_BANK0), uintptr(offset)*8+4))
	ctrl.Set(5)
}

// Set implements Output.
func (p OutputPin) Set(active bool) {
	mask := uint32(1) << (p & 31)
	if active != (p&activeLow != 0) {
		rp.SIO.GPIO_OUT_SET.Set(mask)
	} else {
		rp.SIO.GPIO_OUT_CLR.Set(mask)
	}
}
