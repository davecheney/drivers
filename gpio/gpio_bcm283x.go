//go:build bcm2711 || bcm2835 || bcm2836 || bcm2837

package gpio

import (
	"device/bcm"
	"runtime/volatile"
	"unsafe"

	"tinygo.org/x/drivers/internal/ascii"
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
func (SoC) Output(pin uint8, p Polarity) Output {
	out := OutputPin(newPin(pin, p))
	// The level comes first, so that the pin does not have an incorrect level.
	out.Set(false)
	setFunction(pin, 1)
	return out
}

// Input implements Bank. It does not change the pull of the pin.
func (SoC) Input(pin uint8, p Polarity) Input {
	in := InputPin(newPin(pin, p))
	setFunction(pin, 0)
	return in
}

// State implements Bank.
func (SoC) State(pin uint8) (State, error) {
	s := State{Function: FunctionAlternate, High: InputPin(newPin(pin, ActiveHigh)).Get()}
	switch registers().GPFSEL[pin/10].Get() >> (pin % 10 * 3) & 7 {
	case 0:
		s.Function = FunctionInput
	case 1:
		s.Function = FunctionOutput
	}
	return s, nil
}

// String returns the name of the bank.
func (SoC) String() string { return "BCM283x" }

const activeLow = 1 << 7

// newPin returns the pin number in bits 0-5, and bit 7 is set for active low.
func newPin(pin uint8, p Polarity) uint8 {
	if pin >= pins {
		panic("gpio: no such pin")
	}
	if p == ActiveLow {
		pin |= activeLow
	}
	return pin
}

func setFunction(pin uint8, value uint32) {
	registers().GPFSEL[pin/10].ReplaceBits(value, 7, pin%10*3)
}

// OutputPin is an output pin of the chip.
type OutputPin uint8

// Set implements Output.
func (p OutputPin) Set(active bool) {
	bank, mask := p>>5&1, uint32(1)<<(p&31)
	if active != (p&activeLow != 0) {
		registers().GPSET[bank].Set(mask)
	} else {
		registers().GPCLR[bank].Set(mask)
	}
}

// String returns the pin number and the polarity.
func (p OutputPin) String() string { return pinString(uint8(p)) }

// InputPin is an input pin of the chip.
type InputPin uint8

// Get implements Input.
func (p InputPin) Get() (active bool) {
	return registers().GPLEV[p>>5&1].HasBits(1<<(p&31)) != (p&activeLow != 0)
}

// String returns the pin number and the polarity.
func (p InputPin) String() string { return pinString(uint8(p)) }

func pinString(p uint8) string {
	s := "GPIO" + ascii.Itoa(int(p&^activeLow))
	if p&activeLow != 0 {
		return s + ", active low"
	}
	return s + ", active high"
}

// BCM2835 ARM Peripherals, section 6.1.
type gpioRegisters struct {
	GPFSEL [6]volatile.Register32 // 0x00
	_      uint32
	GPSET  [2]volatile.Register32 // 0x1c
	_      uint32
	GPCLR  [2]volatile.Register32 // 0x28
	_      uint32
	GPLEV  [2]volatile.Register32 // 0x34
}

func registers() *gpioRegisters {
	return (*gpioRegisters)(unsafe.Pointer(uintptr(bcm.PeripheralBase + 0x200000)))
}
