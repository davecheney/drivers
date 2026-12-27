// Package usbmsc operates USB disks. It uses the Bulk-Only Transport 1.0 and SCSI commands.
package usbmsc

import (
	"encoding/binary"
	"errors"
	"time"

	"tinygo.org/x/drivers/internal/ascii"
	"tinygo.org/x/drivers/usbhost"
)

var (
	errNoDisk    = errors.New("usbmsc: no disk")
	errEndpoint  = errors.New("usbmsc: disk has no bulk endpoints")
	errTransport = errors.New("usbmsc: incorrect response")
	errShort     = errors.New("usbmsc: disk sent or received too few bytes")
	errRange     = errors.New("usbmsc: blocks are outside the disk")
	errLength    = errors.New("usbmsc: buffer length is not a multiple of the block size")
	errBlockSize = errors.New("usbmsc: no support for the size of the disk")
)

// SenseError is an error that the disk reports, SPC-3 4.5.
type SenseError struct {
	Key       uint8
	Code      uint8 // additional sense code
	Qualifier uint8
}

// Error implements error.
func (e SenseError) Error() string {
	return "usbmsc: disk error, key " + ascii.Itoa(int(e.Key)) + ", code " + ascii.Itoa(int(e.Code)) + ", qualifier " + ascii.Itoa(int(e.Qualifier))
}

const (
	keyNotReady      = 2
	keyUnitAttention = 6
	codeNoMedium     = 0x3A
)

// SCSI commands
const (
	testUnitReady = 0x00
	requestSense  = 0x03
	readCapacity  = 0x25
	read          = 0x28
	write         = 0x2A
)

const (
	readyTimeout = 5 * time.Second
	maxTransfer  = 64 * 1024 // some disks fail with larger commands
)

// Disk is a driver for one disk. It uses logical unit 0.
type Disk struct {
	host      *usbhost.Host
	i         *usbhost.Interface // nil without a disk
	in, out   *usbhost.Endpoint
	blocks    uint32
	blockSize uint32

	tag     uint32
	command [31]byte
	status  [13]byte
	sense   [18]byte
}

// Connected returns whether the driver has a disk.
func (d *Disk) Connected() bool { return d.i != nil }

// Size returns the number of blocks and the size of a block in bytes. They are 0 without a disk.
func (d *Disk) Size() (blocks, blockSize uint32) { return d.blocks, d.blockSize }

// ReadBlocks reads blocks from the disk. The length of p is a multiple of the block size.
func (d *Disk) ReadBlocks(p []byte, block uint32) error { return d.transfer(read, p, block) }

// WriteBlocks writes blocks to the disk. The length of p is a multiple of the block size.
func (d *Disk) WriteBlocks(p []byte, block uint32) error { return d.transfer(write, p, block) }

func (d *Disk) transfer(code byte, p []byte, block uint32) error {
	if d.i == nil {
		return errNoDisk
	}
	if len(p)%int(d.blockSize) != 0 {
		return errLength
	}
	if uint64(block)+uint64(len(p))/uint64(d.blockSize) > uint64(d.blocks) {
		return errRange
	}
	for len(p) > 0 {
		chunk := p[:min(len(p), maxTransfer)]
		count := uint32(len(chunk)) / d.blockSize
		cdb := [10]byte{0: code, 7: byte(count >> 8), 8: byte(count)}
		binary.BigEndian.PutUint32(cdb[2:], block)
		if err := d.scsi(cdb[:], chunk, code == read); err != nil {
			return err
		}
		p = p[len(chunk):]
		block += count
	}
	return nil
}

// Match implements usbhost.Driver.
func (d *Disk) Match(i *usbhost.Interface) bool {
	return i.Class == 0x08 && i.SubClass == 0x06 && i.Protocol == 0x50
}

// Attach implements usbhost.Driver. It waits up to 5 seconds until the disk is ready.
func (d *Disk) Attach(h *usbhost.Host, i *usbhost.Interface) error {
	in, out := i.Endpoint(usbhost.Bulk, true), i.Endpoint(usbhost.Bulk, false)
	if in == nil || out == nil {
		return errEndpoint
	}
	d.host, d.i, d.in, d.out = h, i, in, out
	if err := d.prepare(); err != nil {
		d.Detach()
		return err
	}
	return nil
}

// Detach implements usbhost.Driver.
func (d *Disk) Detach() {
	d.host, d.i, d.in, d.out = nil, nil, nil, nil
	d.blocks, d.blockSize = 0, 0
}

// Poll implements usbhost.Driver.
func (d *Disk) Poll(h *usbhost.Host) {}

func (d *Disk) prepare() error {
	for start := time.Now(); ; time.Sleep(100 * time.Millisecond) {
		err := d.scsi([]byte{testUnitReady, 0, 0, 0, 0, 0}, nil, false)
		if err == nil {
			break
		}
		sense, ok := err.(SenseError)
		if !ok || sense.Key != keyNotReady && sense.Key != keyUnitAttention ||
			sense.Code == codeNoMedium || time.Since(start) > readyTimeout {
			return err
		}
	}
	var capacity [8]byte
	if err := d.scsi([]byte{readCapacity, 9: 0}, capacity[:], true); err != nil {
		return err
	}
	last, size := binary.BigEndian.Uint32(capacity[:]), binary.BigEndian.Uint32(capacity[4:])
	// A disk with more than 2^32 blocks reports the maximum number.
	if last == 0xffffffff || size < 512 || size > 4096 || size&(size-1) != 0 {
		return errBlockSize
	}
	d.blocks, d.blockSize = last+1, size
	return nil
}

// scsi does a command. If the disk reports an error, it reads the reason.
func (d *Disk) scsi(cdb, data []byte, in bool) error {
	for attempt := 0; ; attempt++ {
		failed, err := d.transport(cdb, data, in)
		if !failed {
			return err
		}
		if failed, err := d.transport([]byte{requestSense, 0, 0, 0, byte(len(d.sense)), 0}, d.sense[:], true); err != nil || failed {
			return errTransport
		}
		sense := SenseError{d.sense[2] & 0x0f, d.sense[12], d.sense[13]}
		// A disk reports unit attention one time after a reset, and does not do the command.
		if sense.Key != keyUnitAttention || attempt > 0 {
			return sense
		}
	}
}

// transport does a command, its data and its status, Bulk-Only Transport 5.3.
func (d *Disk) transport(cdb, data []byte, in bool) (failed bool, err error) {
	c := d.host.Controller
	d.tag++
	d.command = [31]byte{0: 'U', 1: 'S', 2: 'B', 3: 'C', 14: byte(len(cdb))}
	binary.LittleEndian.PutUint32(d.command[4:], d.tag)
	binary.LittleEndian.PutUint32(d.command[8:], uint32(len(data)))
	if in {
		d.command[12] = 0x80
	}
	copy(d.command[15:], cdb)
	if _, err := c.Transfer(d.out, d.command[:]); err != nil {
		d.recover()
		return false, err
	}

	n := 0
	if len(data) > 0 {
		ep := d.out
		if in {
			ep = d.in
		}
		n, err = c.Transfer(ep, data)
		if err == usbhost.ErrStall {
			err = d.host.ClearHalt(ep) // the status has the reason
		}
		if err != nil {
			d.recover()
			return false, err
		}
	}

	m, err := c.Transfer(d.in, d.status[:])
	if err == usbhost.ErrStall {
		if err = d.host.ClearHalt(d.in); err == nil {
			m, err = c.Transfer(d.in, d.status[:])
		}
	}
	if err != nil {
		d.recover()
		return false, err
	}
	if m != len(d.status) || string(d.status[:4]) != "USBS" || binary.LittleEndian.Uint32(d.status[4:]) != d.tag || d.status[12] > 1 {
		d.recover()
		return false, errTransport
	}
	if d.status[12] == 1 {
		return true, nil
	}
	if n != len(data) {
		return false, errShort
	}
	return false, nil
}

// recover prepares the disk for the next command after an error, Bulk-Only Transport 5.3.4.
func (d *Disk) recover() {
	const reset = 0xFF
	d.host.Controller.Control(d.i.Device, usbhost.Setup{RequestType: 0x21, Request: reset, Index: uint16(d.i.Number)}, nil)
	d.host.ClearHalt(d.in)
	d.host.ClearHalt(d.out)
}
