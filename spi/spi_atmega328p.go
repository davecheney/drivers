//go:build atmega328p

package spi

import (
	"device/avr"
	"machine"
)

// ATmega328P is the SPI controller of the ATmega328P, datasheet DS40002061B chapter 19.
type ATmega328P struct {
	started   bool
	mode      Mode
	frequency uint32
}

// NewATmega328P returns the bus on PB5 (SCK), PB3 (SDO) and PB4 (SDI). PB2 becomes an output.
func NewATmega328P() *ATmega328P {
	return &ATmega328P{}
}

// The pins of the controller on port B.
const (
	pinSS  = 1 << 2
	pinSDO = 1 << 3
	pinSCK = 1 << 5
)

// Begin implements Bus.
func (b *ATmega328P) Begin(frequency uint32, mode Mode) error {
	if b.started && b.frequency == frequency && b.mode == mode {
		return nil
	}
	control, double, err := avrClock(machine.CPUFrequency(), frequency)
	if err != nil {
		return err
	}
	if !b.started {
		// The controller leaves master mode if SS is an input and goes low, datasheet 19.3.2.
		if !avr.DDRB.HasBits(pinSS) {
			avr.PORTB.SetBits(pinSS)
		}
		avr.DDRB.SetBits(pinSS | pinSDO | pinSCK)
	}
	avr.SPCR.Set(avr.SPCR_SPE | avr.SPCR_MSTR | uint8(mode)<<2 | control)
	avr.SPSR.Set(double)
	b.frequency, b.mode, b.started = frequency, mode, true
	return nil
}

func exchange(c byte) byte {
	avr.SPDR.Set(c)
	for !avr.SPSR.HasBits(avr.SPSR_SPIF) {
	}
	return avr.SPDR.Get()
}

// Write implements Tx.
func (b *ATmega328P) Write(w []byte) error {
	for _, c := range w {
		exchange(c)
	}
	return nil
}

// Read implements Tx.
func (b *ATmega328P) Read(r []byte) error {
	for i := range r {
		r[i] = exchange(0)
	}
	return nil
}

// Transfer implements Tx.
func (b *ATmega328P) Transfer(w, r []byte) error {
	if len(w) != len(r) {
		return errLength
	}
	for i, c := range w {
		r[i] = exchange(c)
	}
	return nil
}

// String returns the pins of the bus.
func (b *ATmega328P) String() string {
	return "SCK PB5, SDO PB3, SDI PB4"
}
