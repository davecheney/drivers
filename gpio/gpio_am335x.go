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
func (b SoC) Output(pin uint8, p Polarity) Output {
	out := OutputPin(b.pin(pin, p))
	out.setup()
	return out
}

// Input implements Bank. It does not change the pull of the pin.
func (b SoC) Input(pin uint8, p Polarity) Input {
	in := InputPin(b.pin(pin, p))
	in.setup()
	return in
}

// State implements Bank.
func (b SoC) State(pin uint8) (State, error) {
	mask := uint32(1) << (b.pin(pin, ActiveHigh) & 31)
	regs := registers(uint8(b))
	s := State{High: regs.DATAIN.HasBits(mask)}
	function, ok := am335x.Function(uint8(b)*pins + pin)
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

const activeLow = 1 << 7

// pin returns the pin in bits 0-4 and the bank in bits 5-6. Bit 7 is set for active low.
func (b SoC) pin(pin uint8, p Polarity) uint8 {
	if pin >= pins {
		panic("gpio: no such pin")
	}
	pin |= uint8(b) << 5
	if p == ActiveLow {
		pin |= activeLow
	}
	return pin
}

// OutputPin is an output pin of the chip.
type OutputPin uint8

func (p OutputPin) setup() {
	// The level comes first, so that the pin does not have an incorrect level.
	p.Set(false)
	registers(uint8(p) >> 5 & 3).OE.ClearBits(1 << (p & 31))
	am335x.SetFunction(uint8(p)&^activeLow, am335x.FunctionGPIO)
}

// Set implements Output.
func (p OutputPin) Set(active bool) {
	regs, mask := registers(uint8(p)>>5&3), uint32(1)<<(p&31)
	if active != (p&activeLow != 0) {
		regs.SETDATAOUT.Set(mask)
	} else {
		regs.CLEARDATAOUT.Set(mask)
	}
}

// String returns the pin number and the polarity.
func (p OutputPin) String() string { return pinString(uint8(p)) }

// InputPin is an input pin of the chip.
type InputPin uint8

func (p InputPin) setup() {
	registers(uint8(p) >> 5 & 3).OE.SetBits(1 << (p & 31))
	am335x.SetFunction(uint8(p)&^activeLow, am335x.FunctionGPIO)
}

// Get implements Input.
func (p InputPin) Get() (active bool) {
	return registers(uint8(p)>>5&3).DATAIN.HasBits(1<<(p&31)) != (p&activeLow != 0)
}

// String returns the pin number and the polarity.
func (p InputPin) String() string { return pinString(uint8(p)) }

// OpenDrainPin is an open-drain pin with a pull-up.
type OpenDrainPin uint8

// OpenDrain enables an open-drain pin and releases it. It panics if the pin does not exist.
func (b SoC) OpenDrain(pin uint8) OpenDrainPin {
	p := OpenDrainPin(b.pin(pin, ActiveHigh))
	p.Set(false)
	registers(uint8(b)).CLEARDATAOUT.Set(1 << pin)
	am335x.EnablePullUp(uint8(p))
	am335x.SetFunction(uint8(p), am335x.FunctionGPIO)
	return p
}

// Set implements OpenDrain. The output level is always low.
func (p OpenDrainPin) Set(low bool) {
	regs, mask := registers(uint8(p)>>5&3), uint32(1)<<(p&31)
	if low {
		regs.OE.ClearBits(mask)
	} else {
		regs.OE.SetBits(mask)
	}
}

// Get implements OpenDrain.
func (p OpenDrainPin) Get() (low bool) {
	return !registers(uint8(p) >> 5 & 3).DATAIN.HasBits(1 << (p & 31))
}

// String returns the pin number.
func (p OpenDrainPin) String() string {
	return "GPIO" + ascii.Itoa(int(p>>5&3)) + "_" + ascii.Itoa(int(p&31))
}

func pinString(p uint8) string {
	s := "GPIO" + ascii.Itoa(int(p>>5&3)) + "_" + ascii.Itoa(int(p&31))
	if p&activeLow != 0 {
		return s + ", active low"
	}
	return s + ", active high"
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
