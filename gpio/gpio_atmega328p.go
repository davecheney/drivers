//go:build atmega328p

package gpio

import (
	"device/avr"
	"runtime/volatile"
)

// ATmega328PPin is a pin that is not configured. Bits 0-4 are the pin number, and bit 7 is set for active low.
// The pin numbers are the same as in the machine package. PB0 is 0, PC0 is 8 and PD0 is 16.
type ATmega328PPin uint8

const activeLow = 1 << 7

// NewPin returns a pin and writes no registers. It panics if the pin does not exist.
func NewPin(number uint8, p Polarity) ATmega328PPin {
	if number > 23 || number == 15 {
		panic("gpio: no such pin")
	}
	if p == ActiveLow {
		number |= activeLow
	}
	return ATmega328PPin(number)
}

// Output makes the pin an output and sets it to inactive.
func (p ATmega328PPin) Output() ATmega328POutputPin {
	out := ATmega328POutputPin(p)
	out.setup()
	return out
}

// String returns the port, the bit and the polarity.
func (p ATmega328PPin) String() string {
	s := string([]byte{'P', 'B' + byte(p>>3&3), '0' + byte(p&7)})
	if p&activeLow != 0 {
		return s + ", active low"
	}
	return s + ", active high"
}

// ATmega328POutputPin is an output pin.
type ATmega328POutputPin uint8

// setup is separate from Output because a branch on the setup in Output
// prevents evaluation of the pin at compile time.
func (p ATmega328POutputPin) setup() {
	p.Set(false)
	_, ddr := p.registers()
	setBit(ddr, uint8(p&7), true)
}

// Set implements Output. It is one instruction if the pin is known at compile time.
// If not, an interrupt handler must not change a pin of the same port.
func (p ATmega328POutputPin) Set(active bool) {
	port, _ := p.registers()
	setBit(port, uint8(p&7), active != (p&activeLow != 0))
}

func (p ATmega328POutputPin) registers() (port, ddr *volatile.Register8) {
	switch p >> 3 & 3 {
	case 0:
		return avr.PORTB, avr.DDRB
	case 1:
		return avr.PORTC, avr.DDRC
	default:
		return avr.PORTD, avr.DDRD
	}
}

func setBit(r *volatile.Register8, bit uint8, high bool) {
	if high {
		r.SetBits(1 << bit)
	} else {
		r.ClearBits(1 << bit)
	}
}

// String returns the port, the bit and the polarity.
func (p ATmega328POutputPin) String() string { return ATmega328PPin(p).String() }
