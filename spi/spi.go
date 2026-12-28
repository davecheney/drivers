// Package spi connects devices to an SPI bus.
package spi

import (
	"tinygo.org/x/drivers/internal/ascii"
)

// Mode is the clock polarity and phase. Bit 1 is CPOL and bit 0 is CPHA.
type Mode uint8

const (
	Mode0 Mode = iota
	Mode1
	Mode2
	Mode3
)

// Tx transfers data in a transaction. Each method returns after the last bit is on the wire.
type Tx interface {
	// Write sends w and ignores the received data.
	Write(w []byte) error

	// Read sends zeros and fills r.
	Read(r []byte) error

	// Transfer sends w and fills r at the same time. The lengths must be equal.
	// w and r can be the same buffer.
	Transfer(w, r []byte) error
}

// Bus is a controller and its wires. Device drivers use a Conn instead.
type Bus interface {
	Tx

	// Begin prepares the bus for a device, and starts the bus on the first call.
	// The clock is not faster than frequency.
	Begin(frequency uint32, mode Mode) error
}

// output is a configured pin. Set makes its signal active or inactive.
type output = interface {
	Set(active bool)
}

// Conn is the connection of one device to a bus.
type Conn struct {
	Bus       Bus
	CS        output // nil if the device has no chip select
	Frequency uint32 // maximum clock frequency in Hz
}

// Do makes CS active, runs fn with arg, and makes CS inactive.
// If fn captures variables instead of using arg, each call allocates memory.
func Do[T any](c *Conn, mode Mode, arg T, fn func(tx Tx, arg T) error) error {
	if err := c.Bus.Begin(c.Frequency, mode); err != nil {
		return err
	}
	if c.CS != nil {
		c.CS.Set(true)
	}
	err := fn(c.Bus, arg)
	if c.CS != nil {
		c.CS.Set(false)
	}
	return err
}

// String returns the wires and the maximum clock frequency.
func (c *Conn) String() string {
	s := string(ascii.AppendUint(nil, uint(c.Frequency/1000))) + " kHz"
	if cs, ok := c.CS.(interface{ String() string }); ok {
		s = "CS " + cs.String() + ", " + s
	}
	if bus, ok := c.Bus.(interface{ String() string }); ok {
		s = bus.String() + ", " + s
	}
	return s
}
