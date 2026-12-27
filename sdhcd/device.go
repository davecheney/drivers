package sdhcd

import (
	"errors"
	"time"
)

var (
	errVoltage  = errors.New("sd: device does not support 3.3 V")
	errNotReady = errors.New("sd: device is not ready")
	errNoID     = errors.New("sd: device has no vendor and product")
	errRefused  = errors.New("sd: device refuses the register")
	errRegister = errors.New("sd: no such register")
)

// Device is an SDIO device.
type Device struct {
	Controller      Controller
	Functions       uint8 // the number of functions, without function 0
	Vendor, Product uint16

	address uint16
}

// Commands, SDIO Simplified Specification 3.00 table 3-2 and SD Physical Layer table 4-20.
const (
	selectAddress  = 3
	askCondition   = 5
	selectDevice   = 7
	accessRegister = 52
)

const (
	startFrequency = 400_000
	startTimeout   = time.Second
	retryInterval  = 10 * time.Millisecond

	// The reply to CMD5, section 3.3.
	conditionReady = 1 << 31
	functionsPos   = 28
	voltages       = 3 << 20 // 3.2 V to 3.4 V

	// The argument and the reply of CMD52, section 5.
	accessWrite    = 1 << 31
	accessFunction = 28
	accessAddress  = 9
	accessErrors   = 0xcb00

	// Function 0, sections 6.9 and 16.
	cisPointer   = 0x09
	cisEnd       = 0xff
	cisNull      = 0x00
	cisVendor    = 0x20
	cisMaxLength = 512
)

// Open starts the controller and the SDIO device on its bus. The device must have power.
// It waits for up to 1 second for the device.
func Open(c Controller) (*Device, error) {
	if err := c.Start(); err != nil {
		return nil, err
	}
	if err := c.SetBus(startFrequency, 1); err != nil {
		return nil, err
	}
	time.Sleep(time.Millisecond) // the device needs 74 clocks

	end := time.Now().Add(startTimeout)
	condition := Command{Index: askCondition, NoCRC: true}
	for {
		err := c.Send(&condition)
		if err == nil {
			break
		}
		if time.Now().After(end) {
			return nil, err
		}
		time.Sleep(retryInterval)
	}
	if condition.Reply&voltages == 0 {
		return nil, errVoltage
	}
	condition.Argument = voltages
	for {
		if err := c.Send(&condition); err != nil {
			return nil, err
		}
		if condition.Reply&conditionReady != 0 {
			break
		}
		if time.Now().After(end) {
			return nil, errNotReady
		}
		time.Sleep(retryInterval)
	}

	address := Command{Index: selectAddress}
	if err := c.Send(&address); err != nil {
		return nil, err
	}
	d := &Device{Controller: c, Functions: uint8(condition.Reply >> functionsPos & 7), address: uint16(address.Reply >> 16)}
	if err := c.Send(&Command{Index: selectDevice, Argument: uint32(d.address) << 16}); err != nil {
		return nil, err
	}
	if err := d.readID(); err != nil {
		return nil, err
	}
	return d, nil
}

// readID finds the vendor and the product in the card information structure of function 0.
// It is a list of a type, a length and that number of bytes.
func (d *Device) readID() error {
	start, err := d.readBytes(cisPointer, 3)
	if err != nil {
		return err
	}
	for at := start; at < start+cisMaxLength; {
		kind, err := ReadByte(d, 0, at)
		if err != nil {
			return err
		}
		at++
		switch kind {
		case cisNull:
			continue
		case cisEnd:
			return errNoID
		}
		length, err := ReadByte(d, 0, at)
		if err != nil {
			return err
		}
		at++
		if kind == cisVendor && length >= 4 {
			id, err := d.readBytes(at, 4)
			d.Vendor, d.Product = uint16(id), uint16(id>>16)
			return err
		}
		at += uint32(length)
	}
	return errNoID
}

// readBytes reads up to 4 registers of function 0. The first one is the low byte.
func (d *Device) readBytes(register uint32, n int) (value uint32, err error) {
	for i := range n {
		b, err := ReadByte(d, 0, register+uint32(i))
		if err != nil {
			return 0, err
		}
		value |= uint32(b) << (8 * i)
	}
	return value, nil
}

// ReadByte reads a register of a function. Function 0 describes the device.
func ReadByte(d *Device, function uint8, register uint32) (uint8, error) {
	return d.access(0, function, register)
}

// WriteByte writes a register of a function.
func WriteByte(d *Device, function uint8, register uint32, value uint8) error {
	_, err := d.access(accessWrite|uint32(value), function, register)
	return err
}

func (d *Device) access(argument uint32, function uint8, register uint32) (uint8, error) {
	if function > d.Functions || register > 0x1ffff {
		return 0, errRegister
	}
	c := Command{Index: accessRegister, Argument: argument | uint32(function)<<accessFunction | register<<accessAddress}
	if err := d.Controller.Send(&c); err != nil {
		return 0, err
	}
	if c.Reply&accessErrors != 0 {
		return 0, errRefused
	}
	return uint8(c.Reply), nil
}
