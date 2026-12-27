// Package i2c connects devices to an I2C bus.
package i2c

import (
	"errors"

	"tinygo.org/x/drivers/internal/ascii"
)

var (
	// ErrNoDevice means that no device responds to the address.
	ErrNoDevice = errors.New("i2c: no device at this address")

	errNoAck     = errors.New("i2c: device did not accept the data")
	errAddress   = errors.New("i2c: address is missing or reserved")
	errEmpty     = errors.New("i2c: transfer has no data")
	errLength    = errors.New("i2c: transfer is too long")
	errTimeout   = errors.New("i2c: timeout")
	errBus       = errors.New("i2c: bus is not available")
	errFrequency = errors.New("i2c: frequency is not possible")
	errPins      = errors.New("i2c: pin is not available on this bus")
)

// Bus is a controller and its wires. The first transfer starts the bus.
type Bus interface {
	// Transfer writes prefix and w as one message, and then reads r.
	// Each of the three can be empty, but not all.
	Transfer(address uint8, prefix, w, r []byte) error
}

// Conn is the connection of one device to a bus.
type Conn struct {
	Bus     Bus
	Address uint8 // 7 bits

	register [1]byte
}

// ReadRegister reads r from a register and the registers after it.
func ReadRegister(c *Conn, register uint8, r []byte) error {
	c.register[0] = register
	return c.Bus.Transfer(c.Address, c.register[:], nil, r)
}

// WriteRegister writes w to a register and the registers after it.
func WriteRegister(c *Conn, register uint8, w []byte) error {
	c.register[0] = register
	return c.Bus.Transfer(c.Address, c.register[:], w, nil)
}

// String returns the address and the wires.
func (c *Conn) String() string {
	s := "address 0x" + string(ascii.AppendHex(nil, c.Address, false))
	if bus, ok := c.Bus.(interface{ String() string }); ok {
		s += ", " + bus.String()
	}
	return s
}

// check returns an error for a transfer that no bus can do.
func check(address uint8, length int) error {
	if address < 0x08 || address > 0x77 {
		return errAddress
	}
	if length == 0 {
		return errEmpty
	}
	return nil
}
