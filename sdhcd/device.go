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
	errLength   = errors.New("sd: length is not correct")
)

// Device is an SDIO device.
type Device struct {
	Controller      Controller
	Functions       uint8 // the number of functions, without function 0
	Vendor, Product uint16

	address    uint16
	blockSizes [8]uint16
	command    Command // in use only during a call
}

// Commands, SDIO Simplified Specification 3.00 table 3-2 and SD Physical Layer table 4-20.
const (
	selectAddress  = 3
	askCondition   = 5
	selectDevice   = 7
	accessRegister = 52
	accessData     = 53
)

const (
	startFrequency = 400_000
	fullFrequency  = 25_000_000
	startTimeout   = time.Second
	retryInterval  = 10 * time.Millisecond

	// The reply to CMD5, section 3.3.
	conditionReady = 1 << 31
	functionsPos   = 28
	voltages       = 3 << 20 // 3.2 V to 3.4 V

	// The arguments and the replies of CMD52 and CMD53, section 5.
	accessWrite    = 1 << 31
	accessFunction = 28
	accessBlocks   = 1 << 27
	accessNext     = 1 << 26 // increment the address
	accessAddress  = 9
	accessMaxCount = 511
	accessErrors   = 0xcb00

	// Function 0, sections 6.9, 6.10 and 16.
	functionEnable = 0x02
	functionReady  = 0x03
	busControl     = 0x07
	busWidth       = 3
	bus4Bits       = 2
	capability     = 0x08
	lowSpeed       = 1 << 6
	blockSizeLow   = 0x10 // at 0x100 for each function
	blockSizeHigh  = 0x11
	maxBlockSize   = 512
	enableTimeout  = 3 * time.Second // brcmfmac/bcmsdh.c in Linux

	cisPointer   = 0x09
	cisEnd       = 0xff
	cisNull      = 0x00
	cisVendor    = 0x20
	cisMaxLength = 512
)

// Open starts the controller and the SDIO device on its bus. The device must have power.
// It waits for up to 1 second for the device. Then it selects 4 data wires and 25 MHz, if the device has them.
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
	if err := d.selectBus(); err != nil {
		return nil, err
	}
	return d, nil
}

// selectBus selects 4 data wires and 25 MHz. A device of low speed stays at 400 kHz.
func (d *Device) selectBus() error {
	c, err := ReadByte(d, 0, capability)
	if err != nil || c&lowSpeed != 0 {
		return err
	}
	bus, err := ReadByte(d, 0, busControl)
	if err != nil {
		return err
	}
	if err := WriteByte(d, 0, busControl, bus&^busWidth|bus4Bits); err != nil {
		return err
	}
	return d.Controller.SetBus(fullFrequency, 4)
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

// Enable starts a function and waits for up to 3 seconds until it is ready.
// Read and Write use the block size, which is a multiple of 4 up to 512.
func Enable(d *Device, function uint8, blockSize uint16) error {
	if function == 0 || function > d.Functions {
		return errRegister
	}
	if blockSize == 0 || blockSize%4 != 0 || blockSize > maxBlockSize {
		return errLength
	}
	base := uint32(function) << 8
	if err := WriteByte(d, 0, base+blockSizeLow, uint8(blockSize)); err != nil {
		return err
	}
	if err := WriteByte(d, 0, base+blockSizeHigh, uint8(blockSize>>8)); err != nil {
		return err
	}
	d.blockSizes[function] = blockSize

	enabled, err := ReadByte(d, 0, functionEnable)
	if err != nil {
		return err
	}
	if err := WriteByte(d, 0, functionEnable, enabled|1<<function); err != nil {
		return err
	}
	for end := time.Now().Add(enableTimeout); ; {
		ready, err := ReadByte(d, 0, functionReady)
		if err != nil {
			return err
		}
		if ready&(1<<function) != 0 {
			return nil
		}
		if time.Now().After(end) {
			return errNotReady
		}
		time.Sleep(time.Millisecond)
	}
}

// Read reads data from consecutive addresses of a function. The length is a multiple of 4.
func Read(d *Device, function uint8, address uint32, data []byte) error {
	return d.move(accessNext, function, address, data)
}

// ReadPort reads data from one address of a function, for example a queue. The length is a multiple of 4.
func ReadPort(d *Device, function uint8, address uint32, data []byte) error {
	return d.move(0, function, address, data)
}

// Write writes data to consecutive addresses of a function. The length is a multiple of 4.
func Write(d *Device, function uint8, address uint32, data []byte) error {
	return d.move(accessWrite|accessNext, function, address, data)
}

func (d *Device) move(argument uint32, function uint8, address uint32, data []byte) error {
	if function > d.Functions || uint64(address)+uint64(len(data)) > 0x20000 {
		return errRegister
	}
	size := int(d.blockSizes[function])
	if size == 0 || len(data)%4 != 0 {
		return errLength
	}
	for len(data) > 0 {
		c := &d.command
		*c = Command{
			Index:    accessData,
			Argument: argument | uint32(function)<<accessFunction | address<<accessAddress,
			Write:    argument&accessWrite != 0,
		}
		// All full blocks are in one command. The remaining bytes are one short block.
		n := len(data)
		if blocks := min(n/size, accessMaxCount); blocks > 0 {
			n = blocks * size
			c.Argument |= accessBlocks | uint32(blocks)
			c.BlockSize = uint16(size)
		} else {
			c.Argument |= uint32(n)
			c.BlockSize = uint16(n)
		}
		c.Data = data[:n]
		err := d.Controller.Send(c)
		c.Data = nil
		if c.Reply&accessErrors != 0 {
			return errRefused // and there is no data
		}
		if err != nil {
			return err
		}
		data = data[n:]
		if argument&accessNext != 0 {
			address += uint32(n)
		}
	}
	return nil
}

func (d *Device) access(argument uint32, function uint8, register uint32) (uint8, error) {
	if function > d.Functions || register > 0x1ffff {
		return 0, errRegister
	}
	c := &d.command
	*c = Command{Index: accessRegister, Argument: argument | uint32(function)<<accessFunction | register<<accessAddress}
	if err := d.Controller.Send(c); err != nil {
		return 0, err
	}
	if c.Reply&accessErrors != 0 {
		return 0, errRefused
	}
	return uint8(c.Reply), nil
}
