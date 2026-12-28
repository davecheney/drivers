//go:build bcm2711

package bcm283x

import (
	"runtime/volatile"
	"unsafe"
)

const (
	PullNone = 0
	PullUp   = 1
)

// SetPull selects the pull of a pin, BCM2711 ARM Peripherals section 5.2, GPIO_PUP_PDN_CNTRL_REGn.
func SetPull(pin uint8, pull uint32) {
	r := (*[4]volatile.Register32)(unsafe.Pointer(uintptr(gpio + 0xe4)))
	r[pin/16].ReplaceBits(pull, 3, pin%16*2)
}
