//go:build bcm2711 || bcm2835 || bcm2836 || bcm2837

package bank

import (
	"device/bcm"
	"runtime/volatile"
	"unsafe"

	"tinygo.org/x/machine/gpio"
)

// SoC is the Bank of the pins of the chip. Two CPU cores must not call Output
// or Input at the same time, because 10 pins share a register.
type SoC struct{}

// New returns the bank of the chip.
func New() SoC { return SoC{} }

const pins = 54

// Pins implements Bank.
func (SoC) Pins() int { return pins }

// Output implements Bank.
func (SoC) Output(pin uint8, p gpio.Polarity) Output { return gpio.NewPin(pin, p).Output() }

// Input implements Bank.
func (SoC) Input(pin uint8, p gpio.Polarity) Input { return gpio.NewPin(pin, p).Input() }

// State implements Bank.
func (SoC) State(pin uint8) (State, error) {
	if pin >= pins {
		panic("bank: no such pin")
	}
	regs := (*gpioRegisters)(unsafe.Pointer(uintptr(bcm.PeripheralBase + 0x200000)))
	s := State{Function: FunctionAlternate, High: regs.GPLEV[pin/32].HasBits(1 << (pin % 32))}
	switch regs.GPFSEL[pin/10].Get() >> (pin % 10 * 3) & 7 {
	case 0:
		s.Function = FunctionInput
	case 1:
		s.Function = FunctionOutput
	}
	return s, nil
}

// String returns the name of the bank.
func (SoC) String() string { return "BCM283x" }

// BCM2835 ARM Peripherals, section 6.1.
type gpioRegisters struct {
	GPFSEL [6]volatile.Register32 // 0x00
	_      [7]uint32
	GPLEV  [2]volatile.Register32 // 0x34
}
