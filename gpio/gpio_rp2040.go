//go:build rp2040

package gpio

import (
	"device/rp"
	"runtime/interrupt"
	"runtime/volatile"
	"unsafe"

	"tinygo.org/x/drivers/internal/ascii"
	"tinygo.org/x/drivers/internal/rp2040"
)

// SoC is the Bank of the pins of the chip.
type SoC struct{}

// New returns the bank of the chip.
func New() SoC { return SoC{} }

const pins = rp2040.Pins

// Pins implements Bank.
func (SoC) Pins() int { return pins }

// Output implements Bank.
func (SoC) Output(pin uint8, p Polarity) Output { return NewPin(pin, p).Output() }

// Input implements Bank.
func (SoC) Input(pin uint8, p Polarity) Input { return NewPin(pin, p).Input() }

// State implements Bank.
func (SoC) State(pin uint8) (State, error) {
	if pin >= pins {
		panic("gpio: no such pin")
	}
	mask := uint32(1) << pin
	s := State{Function: FunctionAlternate, High: rp.SIO.GPIO_IN.HasBits(mask)}
	switch rp2040.Function(pin) {
	case rp2040.FunctionSIO:
		s.Function = FunctionInput
		if rp.SIO.GPIO_OE.HasBits(mask) {
			s.Function = FunctionOutput
		}
	case rp2040.FunctionNone:
		s.Function = FunctionUnused
	}
	return s, nil
}

// String returns the name of the bank.
func (SoC) String() string { return "RP2040" }

// RP2040Pin is a pin that is not configured. Bits 0-4 are the pin number, and bit 7 is set for active low.
// The types of the pins are integers because the compiler does not reduce Set to one store for a struct.
type RP2040Pin uint8

const activeLow = 1 << 7

// NewPin returns a pin and writes no registers. It panics if the pin does not exist.
func NewPin(number uint8, p Polarity) RP2040Pin {
	if number >= pins {
		panic("gpio: no such pin")
	}
	if p == ActiveLow {
		number |= activeLow
	}
	return RP2040Pin(number)
}

// Output makes the pin an output and sets it to inactive.
func (p RP2040Pin) Output() RP2040OutputPin {
	out := RP2040OutputPin(p)
	out.setup()
	return out
}

// Input makes the pin an input without a pull.
func (p RP2040Pin) Input() RP2040InputPin {
	in := RP2040InputPin(p)
	rp2040.DisablePull(uint8(p &^ activeLow))
	in.setup()
	return in
}

// InputPullUp makes the pin an input and enables its pull-up.
func (p RP2040Pin) InputPullUp() RP2040InputPin {
	in := RP2040InputPin(p)
	rp2040.EnablePullUp(uint8(p &^ activeLow))
	in.setup()
	return in
}

// OpenDrain makes the pin an open-drain pin with a pull-up, and releases it. The polarity has no effect.
func (p RP2040Pin) OpenDrain() RP2040OpenDrainPin {
	pin := RP2040OpenDrainPin(p &^ activeLow)
	pin.setup()
	return pin
}

// String returns the pin number and the polarity.
func (p RP2040Pin) String() string {
	s := "GP" + ascii.Itoa(int(p&^activeLow))
	if p&activeLow != 0 {
		return s + ", active low"
	}
	return s + ", active high"
}

// RP2040OutputPin is an output pin.
type RP2040OutputPin uint8

// setup is separate from Output because a branch on the setup in Output
// prevents evaluation of the pin at compile time.
func (p RP2040OutputPin) setup() {
	offset := uint8(p &^ activeLow)
	mask := uint32(1) << offset
	p.Set(false)
	rp.SIO.GPIO_OE_SET.Set(mask)
	rp2040.SetFunction(offset, rp2040.FunctionSIO)
}

// Set implements Output.
func (p RP2040OutputPin) Set(active bool) {
	mask := uint32(1) << (p & 31)
	if active != (p&activeLow != 0) {
		rp.SIO.GPIO_OUT_SET.Set(mask)
	} else {
		rp.SIO.GPIO_OUT_CLR.Set(mask)
	}
}

// String returns the pin number and the polarity.
func (p RP2040OutputPin) String() string { return RP2040Pin(p).String() }

// RP2040InputPin is an input pin.
type RP2040InputPin uint8

func (p RP2040InputPin) setup() {
	offset := uint8(p &^ activeLow)
	rp.SIO.GPIO_OE_CLR.Set(1 << offset)
	rp2040.SetFunction(offset, rp2040.FunctionSIO)
}

// Get implements Input.
func (p RP2040InputPin) Get() (active bool) {
	return rp.SIO.GPIO_IN.HasBits(1<<(p&31)) != (p&activeLow != 0)
}

// OnChange selects the function to call when the signal changes, or none if it is nil. The core that
// calls OnChange runs the function in an interrupt handler, so it must not wait, allocate memory or use a bus.
// Two changes that are close together can cause one call, with the last state. The error is always nil.
func (p RP2040InputPin) OnChange(handler func(active bool)) error {
	offset := p & 31
	enable, _ := changeRegisters()
	group, mask := offset/8, uint32(anyEdge)<<(offset%8*4)

	state := interrupt.Disable()
	enable[group].ClearBits(mask)
	changePins[offset], changeHandlers[offset] = p, handler
	if handler != nil {
		rawChanges()[group].Set(mask) // remove the changes before this call
		enable[group].SetBits(mask)
		interrupt.New(rp.IRQ_IO_IRQ_BANK0, handleChanges).Enable()
	}
	interrupt.Restore(state)
	return nil
}

// These are two arrays because the garbage collector then has one root in place of 30.
var (
	changePins     [pins]RP2040InputPin
	changeHandlers [pins]func(active bool)
)

// Each pin has 4 bits in the interrupt registers, RP2040 datasheet 2.19.3.
const anyEdge = 1<<2 | 1<<3

func handleChanges(interrupt.Interrupt) {
	_, status := changeRegisters()
	for group := range status {
		bits := status[group].Get()
		rawChanges()[group].Set(bits) // before Get, so that a later change causes a new interrupt
		for i := group * 8; bits != 0; i++ {
			if handler := changeHandlers[i]; bits&anyEdge != 0 && handler != nil {
				handler(changePins[i].Get())
			}
			bits >>= 4
		}
	}
}

func rawChanges() *[4]volatile.Register32 {
	return (*[4]volatile.Register32)(unsafe.Pointer(&rp.IO_BANK0.INTR0))
}

// changeRegisters returns the registers of this core.
func changeRegisters() (enable, status *[4]volatile.Register32) {
	if rp.SIO.CPUID.Get() == 0 {
		return (*[4]volatile.Register32)(unsafe.Pointer(&rp.IO_BANK0.PROC0_INTE0)),
			(*[4]volatile.Register32)(unsafe.Pointer(&rp.IO_BANK0.PROC0_INTS0))
	}
	return (*[4]volatile.Register32)(unsafe.Pointer(&rp.IO_BANK0.PROC1_INTE0)),
		(*[4]volatile.Register32)(unsafe.Pointer(&rp.IO_BANK0.PROC1_INTS0))
}

// String returns the pin number and the polarity.
func (p RP2040InputPin) String() string { return RP2040Pin(p).String() }

// RP2040OpenDrainPin is an open-drain pin with a pull-up.
type RP2040OpenDrainPin uint8

func (p RP2040OpenDrainPin) setup() {
	p.Set(false)
	rp.SIO.GPIO_OUT_CLR.Set(1 << p)
	rp2040.EnablePullUp(uint8(p))
	rp2040.SetFunction(uint8(p), rp2040.FunctionSIO)
}

// Set pulls the wire low or releases it. The output level is always low.
func (p RP2040OpenDrainPin) Set(low bool) {
	if low {
		rp.SIO.GPIO_OE_SET.Set(1 << (p & 31))
	} else {
		rp.SIO.GPIO_OE_CLR.Set(1 << (p & 31))
	}
}

// Get reports whether this pin or a device pulls the wire low.
func (p RP2040OpenDrainPin) Get() (low bool) {
	return rp.SIO.GPIO_IN.Get()&(1<<(p&31)) == 0
}

// String returns the pin number.
func (p RP2040OpenDrainPin) String() string {
	return "GP" + ascii.Itoa(int(p))
}
