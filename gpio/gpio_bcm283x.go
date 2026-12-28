//go:build bcm2711 || bcm2835 || bcm2836 || bcm2837

package gpio

import (
	"device/bcm"
	"runtime/volatile"
	"unsafe"

	"tinygo.org/x/drivers/internal/ascii"
	"tinygo.org/x/drivers/internal/bcm283x"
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
func (SoC) Output(pin uint8, p Polarity) Output { return NewPin(pin, p).Output() }

// Input implements Bank. It does not change the pull of the pin.
func (SoC) Input(pin uint8, p Polarity) Input { return NewPin(pin, p).Input() }

// State implements Bank.
func (SoC) State(pin uint8) (State, error) {
	s := State{Function: FunctionAlternate, High: BCM283xInputPin(NewPin(pin, ActiveHigh)).Get()}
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

// BCM283xPin is a pin that is not configured. Bits 0-5 are the pin number, and bit 7 is set for active low.
type BCM283xPin uint8

const activeLow = 1 << 7

// NewPin returns a pin and writes no registers. It panics if the pin does not exist.
func NewPin(number uint8, p Polarity) BCM283xPin {
	if number >= pins {
		panic("gpio: no such pin")
	}
	if p == ActiveLow {
		number |= activeLow
	}
	return BCM283xPin(number)
}

// Output makes the pin an output and sets it to inactive.
func (p BCM283xPin) Output() BCM283xOutputPin {
	out := BCM283xOutputPin(p)
	// The level comes first, so that the pin does not have an incorrect level.
	out.Set(false)
	bcm283x.SetFunction(uint8(p&^activeLow), bcm283x.FunctionOutput)
	return out
}

// Input makes the pin an input. It does not change the pull of the pin.
func (p BCM283xPin) Input() BCM283xInputPin {
	bcm283x.SetFunction(uint8(p&^activeLow), bcm283x.FunctionInput)
	return BCM283xInputPin(p)
}

// String returns the pin number and the polarity.
func (p BCM283xPin) String() string {
	s := "GPIO" + ascii.Itoa(int(p&^activeLow))
	if p&activeLow != 0 {
		return s + ", active low"
	}
	return s + ", active high"
}

// BCM283xOutputPin is an output pin of the chip.
type BCM283xOutputPin uint8

// Set implements Output.
func (p BCM283xOutputPin) Set(active bool) {
	bank, mask := p>>5&1, uint32(1)<<(p&31)
	if active != (p&activeLow != 0) {
		registers().GPSET[bank].Set(mask)
	} else {
		registers().GPCLR[bank].Set(mask)
	}
}

// String returns the pin number and the polarity.
func (p BCM283xOutputPin) String() string { return BCM283xPin(p).String() }

// BCM283xInputPin is an input pin of the chip.
type BCM283xInputPin uint8

// Get implements Input.
func (p BCM283xInputPin) Get() (active bool) {
	return registers().GPLEV[p>>5&1].HasBits(1<<(p&31)) != (p&activeLow != 0)
}

// String returns the pin number and the polarity.
func (p BCM283xInputPin) String() string { return BCM283xPin(p).String() }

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
