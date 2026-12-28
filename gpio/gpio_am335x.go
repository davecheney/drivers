//go:build am335x

package gpio

import (
	"runtime/volatile"
	"unsafe"

	"tinygo.org/x/drivers/internal/am335x"
	"tinygo.org/x/drivers/internal/ascii"
)

// SoC is one of the four banks of the chip, each with 32 pins. For example,
// pin 21 of bank 1 is GPIO1_21 in the documents of the chip.
// Two CPU threads must not call Output or Input at the same time.
type SoC uint8

// New returns bank 0, 1, 2 or 3 and turns on its clock. It panics if the bank does not exist.
func New(bank uint8) SoC {
	enableBank(bank)
	return SoC(bank)
}

func enableBank(bank uint8) {
	switch {
	case bank == 0:
		am335x.EnableModule(am335x.ClockGPIO0)
	case bank < 4:
		am335x.EnableModule(am335x.ClockGPIO1 + uintptr(bank-1)*4)
	default:
		panic("gpio: no such bank")
	}
}

const pins = 32

// Pins implements Bank.
func (b SoC) Pins() int { return pins }

// Output implements Bank.
func (b SoC) Output(pin uint8, p Polarity) Output { return b.pin(pin, p).Output() }

// Input implements Bank. It does not change the pull of the pin.
func (b SoC) Input(pin uint8, p Polarity) Input { return b.pin(pin, p).Input() }

// State implements Bank.
func (b SoC) State(pin uint8) (State, error) {
	p := b.pin(pin, ActiveHigh)
	mask := uint32(1) << (p & 31)
	regs := registers(uint8(b))
	s := State{High: regs.DATAIN.HasBits(mask)}
	function, ok := am335x.Function(uint8(p))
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

func (b SoC) pin(pin uint8, p Polarity) AM335xPin {
	if pin >= pins {
		panic("gpio: no such pin")
	}
	return NewPin(uint8(b)*pins+pin, p)
}

// AM335xPin is a pin that is not configured. Bits 0-4 are the pin of the bank, bits 5-6 are the bank,
// and bit 7 is set for active low.
type AM335xPin uint8

const activeLow = 1 << 7

// NewPin returns a pin and writes no registers. The number is 32 for each bank plus the pin of the bank.
// For example, GPIO1_21 is 53. It panics if the pin does not exist.
func NewPin(number uint8, p Polarity) AM335xPin {
	if number >= 4*pins {
		panic("gpio: no such pin")
	}
	if p == ActiveLow {
		number |= activeLow
	}
	return AM335xPin(number)
}

// Output makes the pin an output and sets it to inactive. It turns on the clock of the bank.
func (p AM335xPin) Output() AM335xOutputPin {
	enableBank(uint8(p >> 5 & 3))
	out := AM335xOutputPin(p)
	out.setup()
	return out
}

// Input makes the pin an input. It turns on the clock of the bank, and does not change the pull of the pin.
func (p AM335xPin) Input() AM335xInputPin {
	enableBank(uint8(p >> 5 & 3))
	in := AM335xInputPin(p)
	in.setup()
	return in
}

// OpenDrain makes the pin an open-drain pin with a pull-up, and releases it. The polarity has no effect.
func (p AM335xPin) OpenDrain() AM335xOpenDrainPin {
	bank := uint8(p >> 5 & 3)
	enableBank(bank)
	pin := AM335xOpenDrainPin(p &^ activeLow)
	pin.Set(false)
	registers(bank).CLEARDATAOUT.Set(1 << (p & 31))
	am335x.EnablePullUp(uint8(pin))
	am335x.SetFunction(uint8(pin), am335x.FunctionGPIO)
	return pin
}

// String returns the bank, the pin and the polarity.
func (p AM335xPin) String() string {
	s := AM335xOpenDrainPin(p &^ activeLow).String()
	if p&activeLow != 0 {
		return s + ", active low"
	}
	return s + ", active high"
}

// AM335xOutputPin is an output pin of the chip.
type AM335xOutputPin uint8

func (p AM335xOutputPin) setup() {
	// The level comes first, so that the pin does not have an incorrect level.
	p.Set(false)
	registers(uint8(p) >> 5 & 3).OE.ClearBits(1 << (p & 31))
	am335x.SetFunction(uint8(p)&^activeLow, am335x.FunctionGPIO)
}

// Set implements Output.
func (p AM335xOutputPin) Set(active bool) {
	regs, mask := registers(uint8(p)>>5&3), uint32(1)<<(p&31)
	if active != (p&activeLow != 0) {
		regs.SETDATAOUT.Set(mask)
	} else {
		regs.CLEARDATAOUT.Set(mask)
	}
}

// String returns the pin number and the polarity.
func (p AM335xOutputPin) String() string { return AM335xPin(p).String() }

// AM335xInputPin is an input pin of the chip.
type AM335xInputPin uint8

func (p AM335xInputPin) setup() {
	registers(uint8(p) >> 5 & 3).OE.SetBits(1 << (p & 31))
	am335x.SetFunction(uint8(p)&^activeLow, am335x.FunctionGPIO)
}

// Get implements Input.
func (p AM335xInputPin) Get() (active bool) {
	return registers(uint8(p)>>5&3).DATAIN.HasBits(1<<(p&31)) != (p&activeLow != 0)
}

// String returns the pin number and the polarity.
func (p AM335xInputPin) String() string { return AM335xPin(p).String() }

// AM335xOpenDrainPin is an open-drain pin with a pull-up.
type AM335xOpenDrainPin uint8

// Set pulls the wire low or releases it. The output level is always low.
func (p AM335xOpenDrainPin) Set(low bool) {
	regs, mask := registers(uint8(p)>>5&3), uint32(1)<<(p&31)
	if low {
		regs.OE.ClearBits(mask)
	} else {
		regs.OE.SetBits(mask)
	}
}

// Get reports whether this pin or a device pulls the wire low.
func (p AM335xOpenDrainPin) Get() (low bool) {
	return !registers(uint8(p) >> 5 & 3).DATAIN.HasBits(1 << (p & 31))
}

// String returns the bank and the pin.
func (p AM335xOpenDrainPin) String() string {
	return "GPIO" + ascii.Itoa(int(p>>5&3)) + "_" + ascii.Itoa(int(p&31))
}

type gpioRegisters struct {
	_            [0x134]byte
	OE           volatile.Register32 // 0x134, 0 is output
	DATAIN       volatile.Register32 // 0x138
	DATAOUT      volatile.Register32 // 0x13c
	_            [0x50]byte
	CLEARDATAOUT volatile.Register32 // 0x190
	SETDATAOUT   volatile.Register32 // 0x194
}

// arch/arm/include/asm/arch-am33xx/gpio.h in U-Boot.
var banks = [4]uintptr{0x44e07000, 0x4804c000, 0x481ac000, 0x481ae000}

func registers(bank uint8) *gpioRegisters {
	return (*gpioRegisters)(unsafe.Pointer(banks[bank]))
}
