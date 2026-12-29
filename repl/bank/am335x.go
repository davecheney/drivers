//go:build am335x

package bank

import (
	"runtime/volatile"
	"unsafe"

	"tinygo.org/x/drivers/internal/am335x"
	"tinygo.org/x/drivers/internal/ascii"
	"tinygo.org/x/machine/gpio"
)

// SoC is one of the four banks of the chip, each with 32 pins. For example,
// pin 21 of bank 1 is GPIO1_21 in the documents of the chip.
// Two CPU threads must not call Output or Input at the same time.
type SoC uint8

// New returns bank 0, 1, 2 or 3 and turns on its clock. It panics if the bank does not exist.
func New(bank uint8) SoC {
	switch {
	case bank == 0:
		am335x.EnableModule(am335x.ClockGPIO0)
	case bank < 4:
		am335x.EnableModule(am335x.ClockGPIO1 + uintptr(bank-1)*4)
	default:
		panic("bank: no such bank")
	}
	return SoC(bank)
}

const pins = 32

// Pins implements Bank.
func (b SoC) Pins() int { return pins }

// Output implements Bank.
func (b SoC) Output(pin uint8, p gpio.Polarity) Output { return b.pin(pin, p).Output() }

// Input implements Bank.
func (b SoC) Input(pin uint8, p gpio.Polarity) Input { return b.pin(pin, p).Input() }

// State implements Bank.
func (b SoC) State(pin uint8) (State, error) {
	number := b.number(pin)
	mask := uint32(1) << pin
	regs := (*gpioRegisters)(unsafe.Pointer(banks[b]))
	s := State{High: regs.DATAIN.HasBits(mask)}
	function, ok := am335x.Function(number)
	switch {
	case !ok:
		s.Function = FunctionUnused
	case function != am335x.FunctionGPIO:
		s.Function = FunctionAlternate
	case regs.OE.HasBits(mask):
		s.Function = FunctionInput
	default:
		s.Function = FunctionOutput
	}
	return s, nil
}

// String returns the name of the bank.
func (b SoC) String() string { return "AM335x GPIO" + ascii.Itoa(int(b)) }

func (b SoC) pin(pin uint8, p gpio.Polarity) gpio.Pin {
	return gpio.NewPin(b.number(pin), p)
}

func (b SoC) number(pin uint8) uint8 {
	if pin >= pins {
		panic("bank: no such pin")
	}
	return uint8(b)*pins + pin
}

type gpioRegisters struct {
	_      [0x134]byte
	OE     volatile.Register32 // 0x134, 0 is output
	DATAIN volatile.Register32 // 0x138
}

// arch/arm/include/asm/arch-am33xx/gpio.h in U-Boot.
var banks = [4]uintptr{0x44e07000, 0x4804c000, 0x481ac000, 0x481ae000}
