package sdhcd

import (
	"bytes"
	"errors"
	"fmt"
	"testing"
)

// chip is a controller with a simulated SDIO device. It does not accept a command that a device ignores.
type chip struct {
	absent, busy int    // the number of CMD5 without a reply, and with a reply that is not ready
	voltages     uint32 // of the reply to CMD5
	cis          []byte
	flags        uint32 // of the reply to CMD52
	sendError    error  // for CMD52
	capability   uint8  // register 8 of function 0
	never        bool   // the functions do not become ready
	delay        int    // the number of times that the ready register is 0

	started   bool
	frequency uint32
	width     uint8
	state     string
	registers map[[2]uint32]uint8
	transfers []string
	problems  []string
}

const (
	chipAddress = 0x1234
	chipCIS     = 0x1080
)

func newChip() *chip {
	return &chip{
		voltages: 0x00ffff00,
		cis:      []byte{0x21, 2, 0x0c, 0, 0, 0, 0, 0x22, 4, 0, 0x20, 4, 2, 0x20, 4, 0xd0, 2, 0xa6, 0xa9, 0xff},
	}
}

func (c *chip) problem(format string, args ...any) {
	c.problems = append(c.problems, fmt.Sprintf(format, args...))
}

func (c *chip) Start() error {
	c.started, c.state = true, "idle"
	c.registers = map[[2]uint32]uint8{{0, 9}: chipCIS & 0xff, {0, 10}: chipCIS >> 8, {0, 11}: 0, {0, 7}: 0x80, {0, 8}: c.capability}
	for i, b := range c.cis {
		c.registers[[2]uint32{0, uint32(chipCIS + i)}] = b
	}
	return nil
}

func (c *chip) SetBus(frequency uint32, width uint8) error {
	c.frequency, c.width = frequency, width
	return nil
}

func (c *chip) Send(command *Command) error {
	width, frequency := uint8(1), uint32(400_000)
	if c.registers[[2]uint32{0, 7}]&3 == 2 {
		width, frequency = 4, 25_000_000
	}
	if !c.started || c.frequency == 0 || c.frequency > frequency || c.width != width {
		c.problem("command %d with the incorrect bus", command.Index)
	}
	if command.NoCRC != (command.Index == 5) {
		c.problem("command %d with NoCRC %v", command.Index, command.NoCRC)
	}
	switch {
	case command.Index == 5 && c.state == "idle":
		if c.absent > 0 {
			c.absent--
			return ErrTimeout
		}
		command.Reply = 2<<28 | c.voltages
		if command.Argument == 0 {
			return nil
		}
		if command.Argument&^c.voltages != 0 {
			return ErrTimeout
		}
		if c.busy > 0 {
			c.busy--
			return nil
		}
		command.Reply |= 1 << 31
		c.state = "ready"
	case command.Index == 3 && c.state == "ready":
		command.Reply = chipAddress<<16 | 0x0100
		c.state = "standby"
	case command.Index == 7 && c.state == "standby":
		if command.Argument != chipAddress<<16 {
			return ErrTimeout
		}
		c.state = "selected"
	case command.Index == 52 && c.state == "selected":
		if c.sendError != nil {
			return c.sendError
		}
		a := command.Argument
		if a&(1<<27|1<<26|1<<8) != 0 {
			c.problem("argument %08x", a)
		}
		key := [2]uint32{a >> 28 & 7, a >> 9 & 0x1ffff}
		if a>>31 != 0 {
			c.registers[key] = uint8(a)
		} else if key == [2]uint32{0, 3} && !c.never {
			if c.delay--; c.delay < 0 {
				c.registers[key] = c.registers[[2]uint32{0, 2}]
			}
		}
		command.Reply = 0x1000 | c.flags | uint32(c.registers[key])
	case command.Index == 53 && c.state == "selected":
		if command.Reply = 0x1000 | c.flags; c.flags != 0 {
			return ErrTimeout // there is no data
		}
		return c.move(command)
	default:
		c.problem("command %d in state %q", command.Index, c.state)
		return ErrTimeout
	}
	return nil
}

// move is CMD53.
func (c *chip) move(command *Command) error {
	a := command.Argument
	function, address, count := a>>28&7, a>>9&0x1ffff, int(a&0x1ff)
	base := function << 8
	size := int(c.registers[[2]uint32{0, base + 0x10}]) | int(c.registers[[2]uint32{0, base + 0x11}])<<8
	if c.registers[[2]uint32{0, 3}]&(1<<function) == 0 {
		c.problem("CMD53 to function %d, which is not ready", function)
	}
	next := a >> 26 & 1
	if next == 0 && a>>31 != 0 || command.Write != (a>>31 != 0) {
		c.problem("CMD53 with argument %08x and Write %v", a, command.Write)
	}
	if a&(1<<27) == 0 {
		if count > size || count == 0 {
			c.problem("CMD53 with %d bytes, the block is %d", count, size)
		}
		size, count = count, 1
	}
	if count == 0 || int(command.BlockSize) != size || len(command.Data) != count*size {
		c.problem("CMD53 with %d blocks of %d bytes, the controller has %d bytes in blocks of %d", count, size, len(command.Data), command.BlockSize)
	}
	c.transfers = append(c.transfers, fmt.Sprintf("%dx%d", count, size))
	for i := range command.Data {
		key := [2]uint32{function, address + uint32(i)*next}
		if command.Write {
			c.registers[key] = command.Data[i]
		} else {
			command.Data[i] = c.registers[key]
		}
	}
	return nil
}

func TestOpen(t *testing.T) {
	for _, test := range []struct{ absent, busy int }{{0, 0}, {5, 0}, {0, 5}, {3, 3}} {
		c := newChip()
		c.absent, c.busy = test.absent, test.busy
		d, err := Open(c)
		if err != nil {
			t.Errorf("%v: %v", test, err)
			continue
		}
		if d.Vendor != 0x02d0 || d.Product != 0xa9a6 || d.Functions != 2 {
			t.Errorf("%v: %04x:%04x with %d functions", test, d.Vendor, d.Product, d.Functions)
		}
		if c.frequency != 25_000_000 || c.width != 4 || c.registers[[2]uint32{0, 7}] != 0x82 {
			t.Errorf("%v: %d Hz, %d wires, bus control %x", test, c.frequency, c.width, c.registers[[2]uint32{0, 7}])
		}
		for _, p := range c.problems {
			t.Errorf("%v: %s", test, p)
		}
	}
}

func TestOpenErrors(t *testing.T) {
	broken := errors.New("broken")
	for name, test := range map[string]struct {
		change func(c *chip)
		want   error
	}{
		"no device": {func(c *chip) { c.absent = 1 << 30 }, ErrTimeout},
		"not ready": {func(c *chip) { c.busy = 1 << 30 }, errNotReady},
		"voltage":   {func(c *chip) { c.voltages = 0x80 }, errVoltage},
		"no ID":     {func(c *chip) { c.cis = []byte{0x21, 2, 0x0c, 0, 0xff} }, errNoID},
		"endless":   {func(c *chip) { c.cis = make([]byte, 0x4000) }, errNoID},
		"short ID":  {func(c *chip) { c.cis = []byte{0x20, 2, 0xd0, 2, 0xff} }, errNoID},
		"flags":     {func(c *chip) { c.flags = 1 << 11 }, errRefused},
		"broken":    {func(c *chip) { c.sendError = broken }, broken},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newChip()
			test.change(c)
			d, err := Open(c)
			if err != test.want || d != nil {
				t.Errorf("%v, %v, want %v", d, err, test.want)
			}
		})
	}
}

func TestRegisters(t *testing.T) {
	c := newChip()
	d, err := Open(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct {
		function uint8
		register uint32
		value    uint8
	}{{0, 2, 0x06}, {1, 0x1000e, 0xff}, {2, 0x1ffff, 0x5a}, {1, 0, 1}} {
		if err := WriteByte(d, r.function, r.register, r.value); err != nil {
			t.Fatal(err)
		}
		if got := c.registers[[2]uint32{uint32(r.function), r.register}]; got != r.value {
			t.Errorf("function %d, register %x: the device has %x, want %x", r.function, r.register, got, r.value)
		}
		if got, err := ReadByte(d, r.function, r.register); got != r.value || err != nil {
			t.Errorf("function %d, register %x: %x, %v, want %x", r.function, r.register, got, err, r.value)
		}
	}
	if _, err := ReadByte(d, 3, 0); err != errRegister {
		t.Errorf("function 3: %v", err)
	}
	if err := WriteByte(d, 1, 0x20000, 0); err != errRegister {
		t.Errorf("register 20000: %v", err)
	}
	for bit := range 16 {
		c.flags = 1 << bit
		_, err := ReadByte(d, 0, 0)
		if want := bit == 8 || bit == 9 || bit == 11 || bit == 14 || bit == 15; (err == errRefused) != want {
			t.Errorf("reply bit %d: %v", bit, err)
		}
	}
	for _, p := range c.problems {
		t.Error(p)
	}
}

func TestLowSpeed(t *testing.T) {
	c := newChip()
	c.capability = 1 << 6
	if _, err := Open(c); err != nil || c.frequency != 400_000 || c.width != 1 || c.registers[[2]uint32{0, 7}] != 0x80 {
		t.Errorf("%v, %d Hz, %d wires", err, c.frequency, c.width)
	}
}

func TestEnable(t *testing.T) {
	c := newChip()
	c.delay = 3
	d, err := Open(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := Enable(d, 1, 64); err != nil {
		t.Fatal(err)
	}
	if err := Enable(d, 2, 512); err != nil {
		t.Fatal(err)
	}
	for register, want := range map[uint32]uint8{0x02: 6, 0x03: 6, 0x110: 64, 0x111: 0, 0x210: 0, 0x211: 2} {
		if got := c.registers[[2]uint32{0, register}]; got != want {
			t.Errorf("register %x: %x, want %x", register, got, want)
		}
	}
	for _, function := range []uint8{0, 3} {
		if err := Enable(d, function, 64); err != errRegister {
			t.Errorf("function %d: %v", function, err)
		}
	}
	for _, size := range []uint16{0, 6, 516} {
		if err := Enable(d, 1, size); err != errLength {
			t.Errorf("block size %d: %v", size, err)
		}
	}
	for _, p := range c.problems {
		t.Error(p)
	}
}

func TestEnableNotReady(t *testing.T) {
	t.Parallel()
	c := newChip()
	c.never = true
	d, err := Open(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := Enable(d, 1, 64); err != errNotReady {
		t.Error(err)
	}
}

func TestData(t *testing.T) {
	c := newChip()
	d, err := Open(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := Write(d, 1, 0, make([]byte, 4)); err != errLength {
		t.Errorf("no block size: %v", err)
	}
	if err := Enable(d, 1, 64); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		address uint32
		length  int
		want    string
	}{
		{0x8000, 4, "[1x4]"},
		{0x8004, 60, "[1x60]"},
		{0x8000, 64, "[1x64]"},
		{0x8000, 200, "[3x64 1x8]"},
		{0x8000, 511 * 64, "[511x64]"},
		{0x8000, 0x8000, "[511x64 1x64]"},
		{0x1fffc, 4, "[1x4]"},
		{0x8000, 0, "[]"},
	} {
		data := make([]byte, test.length)
		for i := range data {
			data[i] = byte(i*7 + i>>8 + test.length)
		}
		c.transfers = nil
		if err := Write(d, 1, test.address, data); err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(c.transfers); got != test.want {
			t.Errorf("%d bytes: %s, want %s", test.length, got, test.want)
		}
		for i, b := range data {
			if c.registers[[2]uint32{1, test.address + uint32(i)}] != b {
				t.Fatalf("%d bytes: byte %d is not correct in the device", test.length, i)
			}
		}
		got := make([]byte, test.length)
		if err := Read(d, 1, test.address, got); err != nil || !bytes.Equal(got, data) {
			t.Errorf("%d bytes: the data is not correct, %v", test.length, err)
		}
	}
	c.registers[[2]uint32{1, 0x9000}] = 0x5a
	port := make([]byte, 200)
	if err := ReadPort(d, 1, 0x9000, port); err != nil || !bytes.Equal(port, bytes.Repeat([]byte{0x5a}, 200)) {
		t.Errorf("port: %x, %v", port, err)
	}
	for _, test := range []struct {
		function uint8
		address  uint32
		length   int
		want     error
	}{{1, 0, 6, errLength}, {2, 0, 4, errLength}, {3, 0, 4, errRegister}, {1, 0x1fffc, 8, errRegister}} {
		if err := Read(d, test.function, test.address, make([]byte, test.length)); err != test.want {
			t.Errorf("%v: %v", test, err)
		}
	}
	c.flags = 1 << 11
	if err := Read(d, 1, 0, make([]byte, 4)); err != errRefused {
		t.Errorf("refused: %v", err)
	}
	for _, p := range c.problems {
		t.Error(p)
	}
}

func TestSDHCIDivider(t *testing.T) {
	for _, clock := range []uint32{50_000_000, 100_000_000, 200_000_000, 250_000_000, 400_000} {
		for _, frequency := range []uint32{400_000, 25_000_000, 50_000_000} {
			half, err := sdhciDivider(clock, frequency)
			if err != nil {
				t.Fatal(err)
			}
			actual := func(half uint32) uint32 { return clock / max(1, 2*half) }
			if actual(half) > frequency {
				t.Errorf("%d Hz from %d Hz: %d Hz is too fast", frequency, clock, actual(half))
			}
			if half > 0 && actual(half-1) <= frequency {
				t.Errorf("%d Hz from %d Hz: %d Hz is too slow", frequency, clock, actual(half))
			}
		}
	}
	for _, frequency := range []uint32{0, 1000} {
		if _, err := sdhciDivider(250_000_000, frequency); err != errBus {
			t.Errorf("%d Hz: %v", frequency, err)
		}
	}
}
