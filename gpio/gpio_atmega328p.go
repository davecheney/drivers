//go:build atmega328p

package gpio

import (
	"device/avr"
	"runtime/volatile"
)

// OutputPin is an output pin. Bits 0-4 are the pin number, and bit 7 is set for active low.
// The pin numbers are the same as in the machine package. PB0 is 0, PC0 is 8 and PD0 is 16.
type OutputPin uint8

const activeLow OutputPin = 1 << 7

// NewOutput enables an output pin and sets it to inactive. It panics if the pin does not exist.
func NewOutput(offset uint8, p Polarity) OutputPin {
	pin := OutputPin(offset)
	if p == ActiveLow {
		pin |= activeLow
	}
	pin.setup()
	return pin
}

func (p OutputPin) setup() {
	offset := uint8(p &^ activeLow)
	if offset > 23 || offset == 15 {
		panic("gpio: no such pin")
	}
	p.Set(false)
	_, ddr := p.registers()
	setBit(ddr, offset&7, true)
}

// Set implements Output. It is one instruction if the pin is known at compile time.
// If not, an interrupt handler must not change a pin of the same port.
func (p OutputPin) Set(active bool) {
	port, _ := p.registers()
	setBit(port, uint8(p&7), active != (p&activeLow != 0))
}

func (p OutputPin) registers() (port, ddr *volatile.Register8) {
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
func (p OutputPin) String() string {
	s := string([]byte{'P', 'B' + byte(p>>3&3), '0' + byte(p&7)})
	if p&activeLow != 0 {
		return s + ", active low"
	}
	return s + ", active high"
}
