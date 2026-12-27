package usbmsc

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math/rand"
	"testing"

	"tinygo.org/x/drivers/internal/usbtest"
	"tinygo.org/x/drivers/usbhost"
)

// target simulates a disk that uses the Bulk-Only Transport.
type target struct {
	t        *testing.T
	data     []byte
	size     uint32    // of a block
	senses   [][3]byte // the errors of the next commands
	fault    string    // a transport fault in the next command
	resets   int
	commands int

	halted   [2]bool // out, in
	tag      []byte
	out      []byte // the memory for data from the host
	in       []byte // the data to the host
	awaiting bool   // the status is next
	failed   byte
	reported [3]byte
}

func (d *target) control(s usbhost.Setup, data []byte) (int, error) {
	switch {
	case s.RequestType == 0x21 && s.Request == 0xFF:
		d.resets++
		d.awaiting, d.in, d.out = false, nil, nil
		return 0, nil
	case s.RequestType == 0x02 && s.Request == 1 && s.Value == 0:
		d.halted[s.Index>>7] = false
		return 0, nil
	}
	return 0, usbhost.ErrStall
}

func (d *target) transfer(ep *usbhost.Endpoint, data []byte) (int, error) {
	if ep.In && d.halted[1] || !ep.In && d.halted[0] {
		return 0, usbhost.ErrStall
	}
	switch {
	case !ep.In && len(d.out) > 0:
		n := copy(d.out, data)
		d.out = d.out[n:]
		return n, nil
	case !ep.In:
		if d.awaiting {
			d.t.Error("a command before the status of the previous one")
		}
		return len(data), d.command(data)
	case len(d.in) > 0:
		n := copy(data, d.in)
		d.in = d.in[n:]
		return n, nil
	case d.awaiting:
		d.awaiting = false
		status := append([]byte("USBS"), d.tag...)
		if d.fault == "tag" {
			d.fault = ""
			status[4]++
		}
		return copy(data, append(status, 0, 0, 0, 0, d.failed)), nil
	}
	return 0, usbhost.ErrTimeout
}

func (d *target) command(b []byte) error {
	d.commands++
	if len(b) != 31 || string(b[:4]) != "USBC" || b[13] != 0 {
		d.t.Fatalf("command is % x", b)
	}
	d.tag = bytes.Clone(b[4:8])
	length, cdb := binary.LittleEndian.Uint32(b[8:]), b[15:][:b[14]]
	d.awaiting, d.failed = true, 0
	if d.fault == "lost" {
		d.fault, d.awaiting = "", false
		return nil
	}
	if cdb[0] == requestSense {
		d.in = make([]byte, 18)
		d.in[0], d.in[2], d.in[12], d.in[13] = 0x70, d.reported[0], d.reported[1], d.reported[2]
		return nil
	}
	if len(d.senses) > 0 {
		d.reported, d.senses = d.senses[0], d.senses[1:]
		d.failed = 1
		if length > 0 {
			d.halted[b[12]>>7] = true
		}
		return nil
	}
	switch cdb[0] {
	case testUnitReady:
	case readCapacity:
		d.in = binary.BigEndian.AppendUint32(nil, uint32(len(d.data))/d.size-1)
		d.in = binary.BigEndian.AppendUint32(d.in, d.size)
	case read, write:
		block, count := binary.BigEndian.Uint32(cdb[2:]), uint32(binary.BigEndian.Uint16(cdb[7:]))
		if length != count*d.size || length > 65536 || (b[12] == 0x80) != (cdb[0] == read) {
			d.t.Errorf("command is % x", b)
		}
		area := d.data[block*d.size:][:length]
		if cdb[0] == write {
			d.out = area
		} else if d.fault == "short" {
			d.fault, d.in = "", area[:d.size/2]
		} else {
			d.in = area
		}
	default:
		d.t.Errorf("command is % x", cdb)
	}
	if d.fault == "status" {
		d.fault = ""
		if length == 0 {
			d.halted[1] = true
		}
	}
	return nil
}

func newTarget(t *testing.T, size, blocks int) *target {
	d := &target{t: t, size: uint32(size), data: make([]byte, size*blocks)}
	rand.New(rand.NewSource(1)).Read(d.data)
	return d
}

func attach(t *testing.T, d *target) (*usbtest.Bus, *usbhost.Host, *Disk, error) {
	t.Helper()
	b := usbtest.NewBus(t)
	b.Plug(&usbtest.Device{
		Speed: usbhost.High, NumInterfaces: 1,
		Interfaces: []byte{9, 4, 0, 0, 2, 8, 6, 0x50, 0, 7, 5, 0x81, 2, 0, 2, 0, 7, 5, 2, 2, 0, 2, 0},
		Control:    d.control, Transfer: d.transfer,
	})
	disk := &Disk{}
	h := &usbhost.Host{Controller: b, Drivers: []usbhost.Driver{disk}}
	if err := h.Start(); err != nil {
		t.Fatal(err)
	}
	return b, h, disk, h.Poll()
}

func TestDisk(t *testing.T) {
	for _, size := range []int{512, 4096} {
		d := newTarget(t, size, 300)
		// A disk reports a reset and can need some time.
		d.senses = [][3]byte{{6, 0x29, 0}, {2, 4, 1}, {2, 4, 1}}
		b, h, disk, err := attach(t, d)
		if err != nil {
			t.Fatal(err)
		}
		if blocks, blockSize := disk.Size(); blocks != 300 || blockSize != uint32(size) {
			t.Errorf("size is %d blocks of %d", blocks, blockSize)
		}
		got := make([]byte, 299*size)
		if err := disk.ReadBlocks(got, 1); err != nil || !bytes.Equal(got, d.data[size:]) {
			t.Errorf("read failed: %v", err)
		}
		for i := range got {
			got[i] ^= 0xff
		}
		want := bytes.Clone(d.data)
		copy(want[size:], got)
		if err := disk.WriteBlocks(got, 1); err != nil || !bytes.Equal(d.data, want) {
			t.Errorf("write failed: %v", err)
		}

		commands := d.commands
		for _, test := range []struct {
			length int
			block  uint32
			err    error
		}{{size, 300, errRange}, {2 * size, 299, errRange}, {size, 0xffffffff, errRange}, {size - 1, 0, errLength}, {0, 0, nil}} {
			if err := disk.ReadBlocks(make([]byte, test.length), test.block); err != test.err {
				t.Errorf("%v: got %v", test, err)
			}
		}
		if d.commands != commands {
			t.Error("the driver sent an incorrect command")
		}

		b.Plug(nil)
		if err := h.Poll(); err != nil {
			t.Error(err)
		}
		if blocks, _ := disk.Size(); disk.Connected() || blocks != 0 || disk.ReadBlocks(got, 0) != errNoDisk {
			t.Error("the disk is not detached")
		}
	}
}

func TestErrors(t *testing.T) {
	d := newTarget(t, 512, 100)
	_, _, disk, err := attach(t, d)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 1024)
	for _, test := range []struct {
		name   string
		senses [][3]byte
		fault  string
		err    error
		resets int
	}{
		{"unit attention", [][3]byte{{6, 0x28, 0}}, "", nil, 0},
		{"unit attention two times", [][3]byte{{6, 0x28, 0}, {6, 0x28, 0}}, "", SenseError{6, 0x28, 0}, 0},
		{"medium error", [][3]byte{{3, 0x11, 4}}, "", SenseError{3, 0x11, 4}, 0},
		{"short data", nil, "short", errShort, 0},
		{"incorrect tag", nil, "tag", errTransport, 1},
		{"lost command", nil, "lost", usbhost.ErrTimeout, 1},
	} {
		d.senses, d.fault, d.resets = test.senses, test.fault, 0
		if err := disk.ReadBlocks(buf, 5); !errors.Is(err, test.err) {
			t.Errorf("%s: got %v, want %v", test.name, err, test.err)
		}
		if d.resets != test.resets {
			t.Errorf("%s: %d resets, want %d", test.name, d.resets, test.resets)
		}
		// The next command must succeed.
		clear(buf)
		if err := disk.ReadBlocks(buf, 5); err != nil || !bytes.Equal(buf, d.data[5*512:7*512]) {
			t.Errorf("after %s: %v", test.name, err)
		}
	}
}

func TestAttachErrors(t *testing.T) {
	d := newTarget(t, 512, 100)
	d.senses = [][3]byte{{2, codeNoMedium, 0}}
	if _, _, disk, err := attach(t, d); err != (SenseError{2, codeNoMedium, 0}) || disk.Connected() {
		t.Errorf("no medium: got %v", err)
	}
	if _, _, disk, err := attach(t, newTarget(t, 256, 100)); err != errBlockSize || disk.Connected() {
		t.Errorf("block size 256: got %v", err)
	}
	// The disk stalls the first read of a status.
	d = newTarget(t, 512, 100)
	d.fault = "status"
	if _, _, _, err := attach(t, d); err != nil || d.resets != 0 {
		t.Errorf("stall of the status: got %v", err)
	}
}

func TestWriteProtect(t *testing.T) {
	d := newTarget(t, 512, 100)
	_, _, disk, err := attach(t, d)
	if err != nil {
		t.Fatal(err)
	}
	// The disk stalls the data of the command, and the driver must not reset it.
	d.senses = [][3]byte{{7, 0x27, 0}}
	buf := make([]byte, 512)
	if err := disk.WriteBlocks(buf, 5); err != (SenseError{7, 0x27, 0}) || d.resets != 0 {
		t.Errorf("got %v, %d resets", err, d.resets)
	}
	if err := disk.WriteBlocks(buf, 5); err != nil || !bytes.Equal(d.data[5*512:6*512], buf) {
		t.Errorf("the next write: %v", err)
	}
}
