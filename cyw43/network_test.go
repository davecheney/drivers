package cyw43

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
	"time"

	"tinygo.org/x/drivers/sdhcd"
)

func init() { joinTimeout = 100 * time.Millisecond }

// station is the simulated firmware, with one network.
type station struct {
	name, password string // of the network
	refuse         string // a request that has an error
	silent         string // a request that has no reply
	credits        uint8  // for each frame, or 8 if it is 0
	noCredit       int    // the number of frames without a credit

	interrupts, mask, message uint32
	replies                   []uint32
	queue                     [][]byte
	partial                   bool // the first frame has 64 bytes less
	corrupt                   int  // the number of reads before an error, if it is not 0
	corruptWrite              bool
	stops                     [][2]uint8
	reading, writing          int // the bytes that stopFrame waits for

	expected uint8 // the sequence number
	toHost   uint8
	last     uint8 // the credit
	requests []string
	values   map[string][]byte
	channels []byte
	sent     [][]byte

	receiving []byte
	serial    uint16 // of the last request
	quiet     bool   // there is no event for an incorrect password
}

func (s *station) reset() {
	*s = station{name: s.name, password: s.password, refuse: s.refuse, silent: s.silent, credits: s.credits,
		values: map[string][]byte{}, last: 1, quiet: s.quiet, serial: s.serial}
}

// stuck counts the bytes in a queue down to 0.
func (s *station) stuck(count *int) uint8 {
	if *count > 0 {
		*count--
	}
	return uint8(*count)
}

// frames is CMD53 of function 2.
func (c *chip) frames(address, argument uint32, command *sdhcd.Command) error {
	if c.card[2]&4 == 0 || address < 0x8000 || c.window != 0x18000000 {
		c.problem("function 2 at %x, window %x", address, c.window)
	}
	if command.Write {
		if argument>>26&1 == 0 {
			c.problem("write without increment")
		}
		if c.corruptWrite {
			c.corruptWrite, c.writing, c.receiving = false, 20, nil
			return sdhcd.ErrCRC
		}
		if int(address) != 0x8000+len(c.receiving) {
			c.problem("write of a frame at %x", address)
		}
		c.receiving = append(c.receiving, command.Data...)
		if size := int(binary.LittleEndian.Uint16(c.receiving)); len(c.receiving) >= size {
			if len(c.receiving) != (size+3)&^3 {
				c.problem("%d bytes for a frame of %d", len(c.receiving), size)
			}
			if !bytes.Equal(c.receiving[size:], make([]byte, len(c.receiving)-size)) {
				c.problem("the frame ends with %x", c.receiving[size:])
			}
			frame := c.receiving[:size]
			c.receiving = nil
			c.request(frame)
		}
		return nil
	}
	if argument>>26&1 != 0 || address != 0x8000 {
		c.problem("read of the queue at %x", address)
	}
	if c.corrupt > 0 {
		if c.corrupt--; c.corrupt == 0 {
			c.reading = 20
			return sdhcd.ErrCRC
		}
	}
	clear(command.Data)
	if len(c.queue) == 0 {
		return nil
	}
	frame := c.queue[0]
	n := copy(command.Data, frame)
	switch {
	case !c.partial && len(command.Data) != 64:
		c.problem("the first read has %d bytes", len(command.Data))
	case n < len(frame):
		c.queue[0], c.partial = frame[n:], true
	default:
		c.queue, c.partial = c.queue[1:], false
	}
	return nil
}

// put adds a frame for the host.
func (c *chip) put(channel uint8, data []byte) {
	credits := c.credits
	if credits == 0 {
		credits = 8
	}
	if c.noCredit > 0 {
		c.noCredit--
		credits = c.last - c.expected
	}
	c.last = c.expected + credits
	start := uint8(12 + c.toHost%3*2) // the firmware can add bytes after the header
	size := uint16(int(start) + len(data))
	frame := binary.LittleEndian.AppendUint16(nil, size)
	frame = binary.LittleEndian.AppendUint16(frame, ^size)
	frame = append(frame, c.toHost, 0xa0|channel, 0, start, 0, c.last, 0, 0)
	frame = append(append(frame, make([]byte, start-12)...), data...)
	c.queue = append(c.queue, frame)
	c.interrupts |= 1 << 6
	c.toHost++
}

func (c *chip) event(kind uint32, flags uint16, status, reason uint32) {
	e := append([]byte{0x20, 0, 0, 1, 9, 9, 9, 9}, make([]byte, 12)...)
	e = append(e, 0x88, 0x6c, 0x80, 1, 0, 62, 0, 0, 0x10, 0x18, 0, 1, 0, 2)
	e = binary.BigEndian.AppendUint16(e, flags)
	for _, v := range []uint32{kind, status, reason} {
		e = binary.BigEndian.AppendUint32(e, v)
	}
	if mask := c.values["event_msgs"]; len(mask) == 18 && mask[kind/8]>>(kind%8)&1 != 0 {
		c.put(1, append(e, make([]byte, 32)...))
	}
}

// request processes a frame from the host.
func (c *chip) request(f []byte) {
	if f[4] != c.expected || c.expected == c.last {
		c.problem("frame %d, expected %d, credit %d", f[4], c.expected, c.last)
	}
	c.expected++
	if binary.LittleEndian.Uint16(f) != ^binary.LittleEndian.Uint16(f[2:]) || f[7] != 12 || !bytes.Equal(f[8:12], make([]byte, 4)) {
		c.problem("header %x", f[:12])
	}
	switch f[5] {
	case 0:
	case 2:
		if !bytes.Equal(f[12:16], []byte{0x20, 0, 0, 0}) {
			c.problem("packet header %x", f[12:16])
		}
		c.sent = append(c.sent, bytes.Clone(f[16:]))
		return
	default:
		c.problem("channel %d", f[5])
	}
	r := bytes.Clone(f[12:])
	command, flags := binary.LittleEndian.Uint32(r), binary.LittleEndian.Uint32(r[8:])
	data := r[16:]
	if int(binary.LittleEndian.Uint32(r[4:])) != len(data) || flags&^(0xffff<<16|2) != 0 || (flags&2 == 0) != (command == 262) {
		c.problem("request %d, %d bytes, flags %x", command, len(data), flags)
	}
	if id := uint16(flags >> 16); id != c.serial+1 {
		c.problem("request ID %d after %d", id, c.serial)
	} else {
		c.serial = id
	}
	name, value := fmt.Sprint(command), data
	if command == 262 || command == 263 {
		n, v, ok := bytes.Cut(data, []byte{0})
		if !ok {
			c.problem("variable %q", data)
		}
		name, value = string(n), v
	}
	c.requests = append(c.requests, name)
	c.values[name] = bytes.Clone(value)
	if name == c.silent {
		return
	}
	if name == c.refuse {
		binary.LittleEndian.PutUint32(r[8:], flags|1)
		binary.LittleEndian.PutUint32(r[12:], 0xffffffe9)
		c.put(0, r)
		return
	}
	switch name {
	case "cur_etheraddr":
		copy(data, []byte{0xb8, 0x27, 0xeb, 1, 2, 3})
	case "clmload":
		flags, n := binary.LittleEndian.Uint16(value), int(binary.LittleEndian.Uint32(value[4:]))
		if flags>>12 != 1 || value[2] != 2 || value[3] != 0 || flags&2 != 0 != (len(c.channels) == 0) || flags&4 != 0 != (n < 1400) || n != len(value)-12 {
			c.problem("download with flags %x, %d bytes", flags, n)
		}
		c.channels = append(c.channels, value[12:]...)
	}
	// An old reply and an event come before the reply.
	old := bytes.Clone(r)
	binary.LittleEndian.PutUint32(old[8:], flags-1<<16)
	c.put(0, old)
	c.put(1, []byte{0x20, 0, 0, 0})
	c.put(0, r)
	if command == 26 {
		c.join(data)
	}
}

func (c *chip) join(data []byte) {
	name := string(data[4 : 4+data[0]])
	word := func(name string) uint32 { return binary.LittleEndian.Uint32(c.values[name]) }
	if len(data) != 36 || word("20") != 1 || word("22") != 0 || word("2") != 0 || word("86") != 0 || word("bus:txglom") != 0 {
		c.problem("join before the settings")
	}
	if name != c.name {
		c.event(0, 0, 3, 0)
		return
	}
	secure := word("134") == 4 && word("sup_wpa") == 1 && word("165") == 0x80
	open := word("134") == 0 && word("sup_wpa") == 0 && word("165") == 0
	c.event(16, 1, 0, 0)
	switch {
	case c.password == "" && open:
		c.event(0, 0, 0, 0)
	case c.password == "" || !secure:
		c.event(0, 0, 1, 0)
	default:
		c.event(0, 0, 0, 0)
		key := append([]byte{byte(len(c.password)), 0, 1, 0}, c.password...)
		if !bytes.Equal(c.values["268"], append(key, make([]byte, 68-len(key))...)) {
			if !c.quiet {
				c.event(46, 0, 8, 15)
			}
			c.event(6, 0, 0, 15)
			return
		}
		c.event(46, 0, 4, 14)
		c.event(46, 0, 6, 0)
	}
}

func start(t *testing.T, change func(c *chip)) (*chip, *Driver) {
	t.Helper()
	firmware := testFirmware(1000)
	c := newChip(firmware, testPacked)
	c.name, c.password = "home", "password1"
	if change != nil {
		change(c)
	}
	d := &Driver{Controller: c, Power: c, Firmware: firmware, Settings: []byte(testSettings), Channels: testFirmware(4733)}
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	return c, d
}

func finish(t *testing.T, c *chip) {
	t.Helper()
	for _, p := range c.problems {
		t.Error(p)
	}
}

func TestSetup(t *testing.T) {
	c, d := start(t, nil)
	if d.MAC != [6]byte{0xb8, 0x27, 0xeb, 1, 2, 3} || d.Link() {
		t.Errorf("address %x, link %v", d.MAC, d.Link())
	}
	if !bytes.Equal(c.channels, d.Channels) {
		t.Errorf("%d bytes of channels", len(c.channels))
	}
	if got, want := strings.Join(c.requests, " "), "bus:txglom clmload clmload clmload clmload cur_etheraddr event_msgs 2 86"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
	if mask := c.values["event_msgs"]; !bytes.Equal(mask, []byte{0x61, 0x10, 1, 0, 0, 0x40, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}) {
		t.Errorf("events %x", mask)
	}
	finish(t, c)
}

func TestJoin(t *testing.T) {
	for _, test := range []struct {
		name, password        string // of the network
		joinName, joinedUsing string
		want                  error
	}{
		{"home", "password1", "home", "password1", nil},
		{"home", "", "home", "", nil},
		{strings.Repeat("n", 32), strings.Repeat("p", 63), strings.Repeat("n", 32), strings.Repeat("p", 63), nil},
		{"home", "password1", "other", "password1", errNoNetwork},
		{"home", "password1", "home", "password2", errKey},
		{"home", "password1", "home", "", errRefused},
		{"home", "", "home", "password1", errRefused},
		{"home", "", "home", "short", errPassword},
		{"home", "", "home", strings.Repeat("p", 64), errPassword},
		{"home", "", strings.Repeat("n", 33), "", errName},
	} {
		c, d := start(t, func(c *chip) { c.name, c.password = test.name, test.password })
		for range 2 {
			if err := d.Join(test.joinName, test.joinedUsing); err != test.want || d.Link() != (err == nil) {
				t.Errorf("%v: %v, link %v", test, err, d.Link())
			}
		}
		finish(t, c)
	}
}

func TestJoinAfterFailure(t *testing.T) {
	c, d := start(t, nil)
	for _, password := range []string{"password2", "password1", "password2"} {
		c.quiet = !c.quiet
		want := errKey
		if password == "password1" {
			want = nil
		}
		if err := d.Join("home", password); err != want || d.Link() != (err == nil) {
			t.Errorf("%s: %v, link %v", password, err, d.Link())
		}
	}
	finish(t, c)
}

func TestJoinWithLink(t *testing.T) {
	c, d := start(t, func(c *chip) { c.password = "" })
	if err := d.Join("home", ""); err != nil {
		t.Fatal(err)
	}
	if err := d.Join("other", ""); err != errNoNetwork || d.Link() {
		t.Errorf("%v, link %v", err, d.Link())
	}
	finish(t, c)
}

// After an error of the bus, the driver continues.
func TestOneBusError(t *testing.T) {
	c, d := start(t, nil)
	if err := d.Join("home", "password1"); err != nil {
		t.Fatal(err)
	}
	frame := make([]byte, 700)
	d.Receive(frame) // the queue is empty
	for n := 1; ; n++ {
		c.message, c.interrupts, c.failOnce = 0, 1<<7, n
		c.put(2, append([]byte{0x20, 0, 0, 0}, frame...))
		_, err := d.Receive(frame)
		if err == nil {
			err = d.Send(frame)
			c.receiving = nil
		}
		if c.failOnce > 0 {
			if n < 8 {
				t.Errorf("%d commands is too few", n)
			}
			break
		}
		if err != errBroken {
			t.Errorf("command %d: %v", n, err)
		}
		for range 3 {
			d.Receive(frame)
		}
		if err := d.Send(frame); err != nil || c.interrupts != 0 || len(c.queue) != 0 {
			t.Fatalf("after command %d: %v, status %x, %d frames", n, err, c.interrupts, len(c.queue))
		}
	}
	finish(t, c)
}

func TestJoinErrors(t *testing.T) {
	c, d := start(t, nil)
	c.values["event_msgs"] = nil
	if err := d.Join("home", "password1"); err != errJoin {
		t.Error(err)
	}
	for request, name := range map[string]string{"134": "wsec", "sup_wpa": "sup_wpa", "268": "password", "20": "infra", "22": "auth", "165": "wpa_auth", "26": "network"} {
		c.refuse = request
		if err := d.Join("home", "password1"); err == nil || err.Error() != "cyw43: chip refuses "+name+", status -23" {
			t.Errorf("%s: %v", request, err)
		}
	}
	finish(t, c)
}

func TestNoReply(t *testing.T) {
	t.Parallel()
	c, d := start(t, nil)
	c.silent = "134"
	begin := time.Now()
	if err := d.Join("home", "password1"); err != errNoReply || time.Since(begin) < 2*time.Second {
		t.Errorf("%v after %v", err, time.Since(begin))
	}
	finish(t, c)
}

func TestFrames(t *testing.T) {
	c, d := start(t, nil)
	frame := make([]byte, MaxFrame)
	if err := d.Send(frame); err != errNoLink {
		t.Errorf("no link: %v", err)
	}
	if err := d.Join("home", "password1"); err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{13, MaxFrame + 1} {
		if err := d.Send(make([]byte, size)); err != errLength {
			t.Errorf("%d bytes: %v", size, err)
		}
	}
	// The sequence number and the credit go through 255 more than one time.
	for i := range 600 {
		data := testFirmware(14 + i*37%(MaxFrame-13))
		c.put(2, append([]byte{0x20, 0, 0, byte(i % 3)}, append(make([]byte, 4*(i%3)), data...)...))
		if n, err := d.Receive(frame); err != nil || !bytes.Equal(frame[:n], data) {
			t.Fatalf("frame %d: received %d bytes, want %d, %v", i, n, len(data), err)
		}
		if err := d.Send(data); err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
		if got := c.sent[len(c.sent)-1]; len(c.sent) != i+1 || !bytes.Equal(got, data) {
			t.Fatalf("frame %d: the chip has %d bytes, want %d", i, len(got), len(data))
		}
	}
	if n, err := d.Receive(frame); n != 0 || err != nil {
		t.Errorf("no frame: %d, %v", n, err)
	}
	// Many frames after one interrupt.
	for i := range 5 {
		c.put(2, append([]byte{0x20, 0, 0, 0}, bytes.Repeat([]byte{byte(i)}, 100)...))
	}
	for i := range 5 {
		if n, err := d.Receive(frame); n != 100 || err != nil || frame[0] != byte(i) {
			t.Errorf("frame %d: %d bytes, first %d, %v", i, n, frame[0], err)
		}
	}
	c.put(2, append([]byte{0x20, 0, 0, 0}, make([]byte, 101)...))
	if _, err := d.Receive(frame[:100]); err != errBuffer {
		t.Errorf("small buffer: %v", err)
	}
	// Frames without a packet are not for the caller.
	c.put(2, nil)
	c.put(2, []byte{0x20, 0, 0, 200})
	c.put(1, make([]byte, 30))
	c.values["event_msgs"][0] = 0xff
	c.event(5, 0, 0, 0)
	c.queue[len(c.queue)-1][int(c.queue[len(c.queue)-1][7])+8+12] = 0 // this is not an event
	c.put(2, append([]byte{0x20, 0, 0, 0}, 1, 2, 3))
	if n, err := d.Receive(frame); n != 3 || err != nil || !d.Link() {
		t.Errorf("after empty frames: %d, %v, link %v", n, err, d.Link())
	}
	finish(t, c)
}

func TestCredit(t *testing.T) {
	c, d := start(t, func(c *chip) { c.credits = 2 })
	if err := d.Join("home", "password1"); err != nil {
		t.Fatal(err)
	}
	frame := make([]byte, 60)
	sent := 0
	for d.Send(frame) == nil {
		if sent++; sent > 100 {
			t.Fatal("no limit")
		}
	}
	if sent == 0 || len(c.sent) != sent {
		t.Errorf("%d frames, the chip has %d", sent, len(c.sent))
	}
	if err := d.Send(frame); err != errBusy {
		t.Error(err)
	}
	c.noCredit = 3 // these frames do not add space
	for range 4 {
		c.put(2, make([]byte, 20))
	}
	if err := d.Send(frame); err != nil {
		t.Errorf("after a credit: %v", err)
	}
	// The flow control stops the data. The requests continue.
	c.put(2, make([]byte, 20))
	c.queue[len(c.queue)-1][8] = 1
	if err := d.Send(frame); err != nil {
		t.Errorf("before the flow control: %v", err)
	}
	d.Receive(frame)
	if err := d.Send(frame); err != errBusy {
		t.Errorf("flow control: %v", err)
	}
	if err := d.Join("home", "password1"); err != nil {
		t.Error(err)
	}
	// A credit that is too large is an error of the firmware. Linux uses 2.
	c.put(2, nil)
	c.queue[len(c.queue)-1][9] = c.expected + 0x41
	d.Receive(frame)
	if got := d.credit - d.sequence; got != 2 {
		t.Errorf("%d credits", got)
	}
	finish(t, c)
}

func TestLink(t *testing.T) {
	frame := make([]byte, MaxFrame)
	for _, e := range []struct {
		kind, status uint32
		flags        uint16
		want         bool
	}{{16, 0, 0, false}, {16, 0, 1, true}, {5, 0, 0, false}, {6, 0, 0, false}, {12, 0, 0, false}, {46, 6, 0, true}, {46, 8, 0, true}} {
		c, d := start(t, nil)
		if err := d.Join("home", "password1"); err != nil {
			t.Fatal(err)
		}
		c.event(e.kind, e.flags, e.status, 0)
		c.put(2, append([]byte{0x20, 0, 0, 0}, make([]byte, 60)...))
		if n, err := d.Receive(frame); n != 60 || err != nil {
			t.Errorf("%v: %d, %v", e, n, err)
		}
		if d.Link() != e.want {
			t.Errorf("%v: link %v", e, d.Link())
		}
		if err := d.Join("home", "password1"); err != nil {
			t.Errorf("%v: %v", e, err)
		}
		finish(t, c)
	}
}

func TestDamagedFrames(t *testing.T) {
	c, d := start(t, nil)
	if err := d.Join("home", "password1"); err != nil {
		t.Fatal(err)
	}
	frame := make([]byte, MaxFrame)
	good := append([]byte{0x20, 0, 0, 0}, make([]byte, 300)...)
	for name, damage := range map[string]func(){
		"first read":  func() { c.corrupt = 1 },
		"second read": func() { c.corrupt = 2 },
		"complement":  func() { c.queue[0][2]++ },
		"large":       func() { binary.LittleEndian.PutUint32(c.queue[0], 0xf7fe0801) },
		"start":       func() { c.queue[0][7] = 11 },
		"small":       func() { binary.LittleEndian.PutUint32(c.queue[0], 0xfff4000b) },
	} {
		c.put(2, good)
		c.put(2, good)
		c.stops = nil
		damage()
		if n, err := d.Receive(frame); n != 0 || err == nil {
			t.Errorf("%s: %d, %v", name, n, err)
		}
		if len(c.stops) != 1 || c.stops[0] != [2]uint8{2, 1} || c.reading != 0 {
			t.Errorf("%s: stops %v, %d bytes in the queue", name, c.stops, c.reading)
		}
		if n, err := d.Receive(frame); n != 300 || err != nil {
			t.Errorf("%s: the next frame: %d, %v", name, n, err)
		}
		if n, err := d.Receive(frame); n != 0 || err != nil {
			t.Errorf("%s: no frame: %d, %v", name, n, err)
		}
	}
	c.stops, c.corruptWrite = nil, true
	if err := d.Send(frame); err != sdhcd.ErrCRC || len(c.stops) != 1 || c.stops[0] != [2]uint8{2, 2} || c.writing != 0 {
		t.Errorf("write: %v, stops %v, %d bytes in the queue", err, c.stops, c.writing)
	}
	if err := d.Send(frame); err != nil {
		t.Error(err)
	}
	finish(t, c)
}

func TestHalted(t *testing.T) {
	c, d := start(t, nil)
	if err := d.Join("home", "password1"); err != nil {
		t.Fatal(err)
	}
	d.Receive(make([]byte, 100)) // the queue is empty
	c.message, c.interrupts, c.replies = 1<<3|4<<16, 1<<7, nil
	if n, err := d.Receive(make([]byte, 100)); n != 0 || err != nil || len(c.replies) != 1 || c.replies[0] != 2 || !d.Link() {
		t.Errorf("message: %d, %v, replies %v", n, err, c.replies)
	}
	c.message, c.interrupts = 1<<4, 1<<7
	if _, err := d.Receive(make([]byte, 100)); err != errHalted || d.Link() {
		t.Errorf("%v, link %v", err, d.Link())
	}
	finish(t, c)
}

func TestNoAllocations(t *testing.T) {
	c, d := start(t, nil)
	if err := d.Join("home", "password1"); err != nil {
		t.Fatal(err)
	}
	frame := make([]byte, MaxFrame)
	if n := testing.AllocsPerRun(100, func() { d.Receive(frame) }); n != 0 {
		t.Errorf("Receive: %v allocations", n)
	}
	finish(t, c)
}
