// Package sdhcd operates the controllers of the SD bus, and the SDIO devices on it.
package sdhcd

import "errors"

// Controller is a host controller for one SD bus.
type Controller interface {
	// Start resets the controller. Open calls it.
	Start() error

	// SetBus selects the number of data wires, 1 or 4, and the highest frequency that is not more than the request.
	SetBus(frequency uint32, width uint8) error

	// Send sends a command, receives its reply and moves its data. It returns ErrTimeout if there is no reply.
	Send(c *Command) error
}

// Command is a command and its reply of 48 bits.
type Command struct {
	Index    uint8
	Argument uint32
	NoCRC    bool // the reply has no index and no CRC, for example the reply to CMD5
	Reply    uint32

	Data      []byte // a number of blocks, or nil
	BlockSize uint16 // a multiple of 4
	Write     bool   // the data goes to the device
}

var (
	ErrTimeout = errors.New("sd: no reply")
	ErrCRC     = errors.New("sd: reply or data is not correct")

	errController = errors.New("sd: controller does not respond")
	errBus        = errors.New("sd: controller does not support the frequency or the width")
)
