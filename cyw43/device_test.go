package cyw43

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"testing"

	"tinygo.org/x/drivers/sdhcd"
)

// chip is a controller with a simulated BCM43430.
type chip struct {
	id        uint32
	noClock   bool
	broken    uint32 // a wrapper that does not leave reset
	sendError int    // the number of commands before an error, if it is not 0
	failOnce  int    // the number of commands to one error, if it is not 0
	firmware  []byte // the chip starts only with these
	settings  []byte

	on       bool
	card     map[uint32]uint8 // function 0
	low      [16]uint8        // function 1 from 0x10000
	sleep    uint8
	window   uint32
	memory   []byte
	core     map[uint32]*core
	radioOK  bool
	remap    [8]uint32
	bank     uint32
	mailbox  uint32
	running  bool
	clocks   []uint8 // the writes to the clock register
	status   uint32
	powerOns int
	started  int
	problems []string

	station // the firmware
}

type core struct{ control, reset uint32 }

var errBroken = errors.New("broken")

func newChip(firmware, settings []byte) *chip {
	return &chip{id: 0x1541a9a6, firmware: firmware, settings: settings}
}

func (c *chip) problem(format string, args ...any) {
	if len(c.problems) < 10 {
		c.problems = append(c.problems, fmt.Sprintf(format, args...))
	}
}

// Set operates the power.
func (c *chip) Set(active bool) {
	if active && !c.on {
		c.card = map[uint32]uint8{0x09: 0, 0x0a: 0x10, 0x0b: 0, 0x1000: 0x20, 0x1001: 4, 0x1002: 0xd0, 0x1003: 2, 0x1004: 0xa6, 0x1005: 0xa9}
		c.memory = bytes.Repeat([]byte{0xa5}, 512<<10)
		c.powerOns++
		c.station.reset()
		c.clocks, c.status = nil, 0
		c.low, c.window, c.running, c.mailbox, c.bank, c.sleep, c.radioOK = [16]uint8{15: 0x0f}, 0x18000000, false, 0, 0, 0, false
		c.remap = [8]uint32{3: 1}
		// The memory is in reset, and the other two cores run.
		c.core = map[uint32]*core{0x18101000: {control: 1}, 0x18103000: {control: 1}, 0x18104000: {reset: 1}}
	}
	c.on = active
}

func (c *chip) Start() error               { return nil }
func (c *chip) SetBus(uint32, uint8) error { return nil }

func (c *chip) Send(command *sdhcd.Command) error {
	if c.failOnce > 0 {
		if c.failOnce--; c.failOnce == 0 {
			return errBroken
		}
	}
	if c.sendError > 0 {
		if c.sendError--; c.sendError == 0 {
			c.sendError = 1
			return errBroken
		}
	}
	if !c.on {
		return sdhcd.ErrTimeout
	}
	a := command.Argument
	function, address, write := a>>28&7, a>>9&0x1ffff, a>>31 != 0
	switch command.Index {
	case 5:
		command.Reply = 1<<31 | 2<<28 | 0xffff00
	case 3, 7:
	case 52:
		var value uint8
		switch {
		case function == 0 && write:
			c.card[address] = uint8(a)
		case function == 0 && address == 3:
			value = c.card[2] & 2
			if c.card[2]&4 != 0 && c.running && c.mailbox == 4<<16 && c.low[14]&2 != 0 {
				value = c.card[2]
			}
		case function == 0:
			value = c.card[address]
		case function == 1 && address>>4 == 0x1000 && c.card[2]&2 != 0:
			value = c.register(address&15, uint8(a), write)
		case function == 1 && address == 0x10019 || address == 0x1001a:
			value = c.stuck(&c.writing)
		case function == 1 && address == 0x1001b || address == 0x1001c:
			value = c.stuck(&c.reading)
		case function == 1 && address == 0x1001f && c.card[2]&2 != 0:
			if write {
				c.sleep = uint8(a)
			}
			value = c.sleep
		default:
			c.problem("CMD52 %08x", a)
		}
		command.Reply = uint32(value)
	case 53:
		if function == 2 {
			return c.frames(address, a, command)
		}
		if function != 1 || c.card[2]&2 == 0 || address < 0x8000 || address+uint32(len(command.Data)) > 0x10000 {
			c.problem("CMD53 %08x with %d bytes", a, len(command.Data))
			return nil
		}
		if c.low[14]&(1|8|16|2) == 0 {
			c.problem("no clock for the backplane")
		}
		for i := 0; i < len(command.Data); i += 4 {
			c.word(c.window|(address&0x7fff+uint32(i)), command.Data[i:i+4], write)
		}
	default:
		c.problem("command %d", command.Index)
	}
	return nil
}

// register is the register of function 1 at 0x10000 + n.
func (c *chip) register(n uint32, value uint8, write bool) uint8 {
	if write {
		c.low[n] = value
		switch n {
		case 13:
			c.stops = append(c.stops, [2]uint8{c.card[6], value})
			if value == 1 && len(c.queue) > 0 {
				c.queue, c.partial = c.queue[1:], false
			}
		case 14:
			c.clocks = append(c.clocks, value)
		case 10, 11, 12:
			c.window = uint32(c.low[12])<<24 | uint32(c.low[11])<<16 | uint32(c.low[10]&0x80)<<8
		}
		return 0
	}
	if n == 14 && !c.noClock {
		if value = c.low[14]; value&(8|1) != 0 {
			value |= 0x40
		}
		if value&(16|2) != 0 && c.running {
			value |= 0xc0
		}
		return value
	}
	return c.low[n]
}

func (c *chip) word(address uint32, data []byte, write bool) {
	value := binary.LittleEndian.Uint32(data)
	switch {
	case address < 512<<10:
		if m := c.core[0x18104000]; m.reset != 0 || m.control&1 == 0 {
			c.problem("access to the memory at %x while it is off", address)
		}
		if write {
			if c.core[0x18103000].reset == 0 {
				c.problem("write to the memory while the processor runs")
			}
			copy(c.memory[address:], data)
			return
		}
		value = binary.LittleEndian.Uint32(c.memory[address:])
	case address == 0x18000000:
		value = c.id
	case address == 0x18004010 && write:
		c.bank = value
	case address == 0x18004044 && write:
		c.remap[c.bank&7] = value
	case address == 0x18002020 && write:
		c.status = value
		c.interrupts &^= value
	case address == 0x18002020:
		value = c.interrupts
	case address == 0x18002024 && write:
		c.mask = value
	case address == 0x18002040 && write:
		c.replies = append(c.replies, value)
	case address == 0x1800204c && !write:
		value = c.message
	case address == 0x18002048 && write:
		c.mailbox = value
	case c.core[address&^0xfff] != nil:
		k := c.core[address&^0xfff]
		switch {
		case address&0xfff == 0x408 && write:
			k.control = value
			if address>>12 == 0x18101 && k.reset != 0 {
				c.radioOK = c.radioOK && value == 4|3
			}
		case address&0xfff == 0x408:
			value = k.control
		case address&0xfff == 0x800 && write:
			if k.control&3 != 3 {
				c.problem("reset of %x without its clock", address)
			}
			if address&^0xfff == c.broken && value == 0 {
				return
			}
			if value != 0 && address>>12 == 0x18101 {
				c.radioOK = k.control == 8|4|3
			}
			if k.reset = value; value == 0 && address>>12 == 0x18103 {
				c.boot()
			}
		case address&0xfff == 0x800:
			value = k.reset
		default:
			c.problem("access to %x", address)
		}
	default:
		c.problem("access to %x, write %v", address, write)
	}
	binary.LittleEndian.PutUint32(data, value)
}

// boot starts the firmware if the chip is ready for it.
func (c *chip) boot() {
	c.started++
	radio := c.core[0x18101000]
	c.running = c.status == 0xffffffff && c.radioOK && radio.reset == 0 && radio.control == 4|1 && c.remap[3] == 0 &&
		bytes.HasPrefix(c.memory, c.firmware) && bytes.HasSuffix(c.memory, c.settings)
}

func testFirmware(length int) []byte {
	firmware := make([]byte, length)
	for i := range firmware {
		firmware[i] = byte(i ^ i>>8 ^ i>>16*3)
	}
	return firmware
}

const testSettings = "# comment\nmanfid=0x2d0\r\n\n#a=b\nil0macaddr=00:90:4c:c5:12:38 \nspurconfig=0x3 # c=d\nnothing\n"

var testPacked = []byte("manfid=0x2d0\x00il0macaddr=00:90:4c:c5:12:38\x00spurconfig=0x3\x00\x00\x00\x00\x0f\x00\xf0\xff")

func TestPackSettings(t *testing.T) {
	if got := packSettings([]byte(testSettings)); !bytes.Equal(got, testPacked) {
		t.Errorf("%q\nwant %q", got, testPacked)
	}
	for text, want := range map[string]string{
		"":          "\x00\x00\x00\x00\x01\x00\xfe\xff",
		"ab=\n":     "ab=\x00\x00\x00\x00\x00\x02\x00\xfd\xff",
		"abc=def":   "abc=def\x00\x00\x00\x00\x00\x03\x00\xfc\xff",
		"abc=de":    "abc=de\x00\x00\x02\x00\xfd\xff",
		"=x\nab=c":  "ab=c\x00\x00\x00\x00\x02\x00\xfd\xff",
		" ab=c d\t": "ab=c d\x00\x00\x02\x00\xfd\xff",
	} {
		if got := packSettings([]byte(text)); string(got) != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

func TestStart(t *testing.T) {
	for _, length := range []int{399344, 64, 0x8000, 0x8000 + 4, 100001, 100002, 100003, 512<<10 - 64} {
		firmware := testFirmware(length)
		c := newChip(firmware, testPacked)
		d := &Driver{Controller: c, Power: c, Firmware: firmware, Settings: []byte(testSettings)}
		for range 2 {
			if err := d.Start(); err != nil {
				t.Errorf("%d bytes: %v", length, err)
			}
		}
		if c.started != 2 || c.card[2] != 6 || c.powerOns != 2 || c.mask != 0xf0 || c.low[8] != 8 || c.low[15] != 0 || c.sleep != 1 {
			t.Errorf("%d bytes: %d starts, functions %x, %d power cycles, status %x, sleep %x", length, c.started, c.card[2], c.powerOns, c.status, c.sleep)
		}
		if want := []uint8{0x28, 0x21, 0, 0x10, 0x12, 0x10}; !bytes.Equal(c.clocks, want) {
			t.Errorf("%d bytes: clock %x, want %x", length, c.clocks, want)
		}
		if got := [4]uint8{c.card[0x110], c.card[0x111], c.card[0x210], c.card[0x211]}; got != [4]uint8{64, 0, 0, 2} {
			t.Errorf("block sizes %v", got)
		}
		for _, p := range c.problems {
			t.Errorf("%d bytes: %s", length, p)
		}
	}
}

func TestWrite(t *testing.T) {
	c := newChip(nil, nil)
	c.Set(true)
	c.core[0x18103000].reset = 1
	device, err := sdhcd.Open(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := sdhcd.Enable(device, registers, registerBlockSize); err != nil {
		t.Fatal(err)
	}
	b := &backplane{device: device}
	b.writeByte(clockControl, clockRequestSlow)
	b.resetCore(memoryWrapper, 0, 0, 0)
	data := testFirmware(0x10000)
	b.write(0x7ff0, data)
	if b.err != nil || !bytes.Equal(c.memory[0x7ff0:0x17ff0], data) {
		t.Errorf("the data in the memory is not correct, %v", b.err)
	}
	for _, p := range c.problems {
		t.Error(p)
	}
}

func TestStartErrors(t *testing.T) {
	for name, test := range map[string]struct {
		change func(c *chip, d *Driver)
		want   error
	}{
		"other chip":  {func(c *chip, d *Driver) { c.id = 0x1541a9af }, errChip},
		"no clock":    {func(c *chip, d *Driver) { c.noClock = true }, errClock},
		"large":       {func(c *chip, d *Driver) { d.Firmware = make([]byte, 512<<10-63) }, errSize},
		"incorrect":   {func(c *chip, d *Driver) { d.Firmware = testFirmware(100)[1:] }, errFirmware},
		"memory core": {func(c *chip, d *Driver) { c.broken = 0x18104000 }, errCore},
		"radio core":  {func(c *chip, d *Driver) { c.broken = 0x18101000 }, errCore},
		"no settings": {func(c *chip, d *Driver) { d.Settings = nil }, errFirmware},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			firmware := testFirmware(1000)
			c := newChip(firmware, testPacked)
			d := &Driver{Controller: c, Power: c, Firmware: firmware, Settings: []byte(testSettings)}
			test.change(c, d)
			if err := d.Start(); err != test.want {
				t.Errorf("%v, want %v", err, test.want)
			}
		})
	}
}

// Each command can have an error, and Start must return it.
func TestStartBusErrors(t *testing.T) {
	t.Parallel()
	firmware := testFirmware(1000)
	for n := 10; ; n++ { // Open repeats the first commands
		c := newChip(firmware, testPacked)
		c.sendError = n
		d := &Driver{Controller: c, Power: c, Firmware: firmware, Settings: []byte(testSettings)}
		err := d.Start()
		if err == nil {
			if n < 60 {
				t.Errorf("%d commands is too few", n)
			}
			return
		}
		if err != errBroken {
			t.Fatalf("command %d: %v", n, err)
		}
	}
}
