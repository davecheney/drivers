//go:build bcm2835 || bcm2836 || bcm2837

package bcm283x

import (
	"runtime/volatile"
	"time"
	"unsafe"
)

const (
	PullNone = 0
	PullUp   = 2
)

// SetPull selects the pull of a pin, BCM2835 ARM Peripherals section 6.1, GPPUDCLKn.
func SetPull(pin uint8, pull uint32) {
	r := (*struct{ pull, clock0, clock1 volatile.Register32 })(unsafe.Pointer(uintptr(gpio + 0x94)))
	clock := &r.clock0
	if pin >= 32 {
		clock = &r.clock1
	}
	const settle = 10 * time.Microsecond // more than 150 cycles
	r.pull.Set(pull)
	time.Sleep(settle)
	clock.Set(1 << (pin % 32))
	time.Sleep(settle)
	r.pull.Set(0)
	clock.Set(0)
}
