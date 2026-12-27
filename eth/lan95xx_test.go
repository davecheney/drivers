package eth

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
	"time"

	"tinygo.org/x/drivers/internal/usbtest"
	"tinygo.org/x/drivers/usbhost"
)

var testMAC = [6]byte{0xb8, 0x27, 0xeb, 1, 2, 3}

// chip simulates a LAN9514 and its cable.
type chip struct {
	t         *testing.T
	registers map[uint16]uint32
	phy       [32]uint16
	busy      int // reads until the present operation ends
	resets    []uint16
	partner   uint16 // the abilities of the other end of the cable
	cable     bool
	dropped   bool     // the link was down since the last read of the status
	stuck     uint16   // a register that does not change
	in        [][]byte // the transfers to the host
	sent      [][]byte // the frames from the host
	short     bool     // the host must send a short packet
	stall     bool
	halted    bool
}

func (c *chip) control(s usbhost.Setup, data []byte) (int, error) {
	if s.RequestType == 0x02 && s.Request == 1 {
		c.halted = false
		return 0, nil
	}
	if len(data) != 4 || s.Value != 0 || s.Index%4 != 0 {
		c.t.Errorf("incorrect request %+v with %d bytes", s, len(data))
	}
	switch {
	case s.RequestType == 0x40 && s.Request == 0xa0:
		c.write(s.Index, binary.LittleEndian.Uint32(data))
		return 4, nil
	case s.RequestType == 0xc0 && s.Request == 0xa1:
		binary.LittleEndian.PutUint32(data, c.read(s.Index))
		return 4, nil
	}
	return 0, usbhost.ErrStall
}

func (c *chip) write(register uint16, value uint32) {
	if c.busy > 0 {
		c.t.Errorf("write to %#x during an operation", register)
	}
	switch {
	case register == regConfig && value&configReset != 0:
		// U-Boot can leave the device in any state.
		c.registers = map[uint16]uint32{regConfig: configReset, regMACControl: 1<<18 | 1<<13}
		c.resets, c.busy = append(c.resets, register), 3
		return
	case register == regPower && value&powerResetPHY != 0:
		c.phy = [32]uint16{}
		c.resets, c.busy = append(c.resets, register), 3
	case register == regMIIAddress:
		c.busy = 3
		index := value >> 6 & 31
		if value>>11&31 != 1 || value&miiBusy == 0 {
			c.t.Errorf("incorrect PHY operation %#x", value)
		}
		if value&miiWrite != 0 {
			c.phy[index] = uint16(c.registers[regMIIData])
			break
		}
		c.phy[phyStatus] = 0x7809
		c.phy[phyPartner] = 0
		if up := c.cable && c.phy[phyControl]&controlNegotiate != 0; up {
			c.phy[phyPartner] = c.partner
			if !c.dropped {
				c.phy[phyStatus] |= statusLink
			}
		}
		if index == phyStatus {
			c.dropped = false
		}
		c.registers[regMIIData] = uint32(c.phy[index])
	}
	c.registers[register] = value
}

func (c *chip) read(register uint16) uint32 {
	if register == c.stuck {
		return c.registers[register]
	}
	switch register {
	case regConfig, regPower, regMIIAddress:
		if c.busy > 0 {
			if c.busy--; c.busy == 0 {
				c.registers[regConfig] &^= configReset
				c.registers[regPower] &^= powerResetPHY
				c.registers[regMIIAddress] &^= miiBusy
			}
		}
	default:
		if c.busy > 0 {
			c.t.Errorf("read of %#x during an operation", register)
		}
	}
	return c.registers[register]
}

func (c *chip) transfer(ep *usbhost.Endpoint, data []byte) (int, error) {
	if c.halted {
		return 0, usbhost.ErrStall
	}
	if c.stall {
		c.stall, c.halted = false, true
		return 0, usbhost.ErrStall
	}
	control := c.registers[regMACControl]
	if ep.In {
		if control&macRxEnable == 0 {
			c.t.Error("the receiver is off")
		}
		if len(c.in) == 0 {
			if c.registers[regConfig]&configEmptyIsNAK != 0 {
				return 0, usbhost.ErrTimeout
			}
			return 0, nil
		}
		n := copy(data, c.in[0])
		c.in = c.in[1:]
		return n, nil
	}
	if control&macTxEnable == 0 || c.registers[regTxConfig]&txConfigOn == 0 {
		c.t.Error("the transmitter is off")
	}
	if c.short {
		if len(data) != 0 {
			c.t.Error("no short packet after the previous frame")
		}
		c.short = false
		return 0, nil
	}
	if len(data) < 8 {
		c.t.Fatalf("transfer has %d bytes", len(data))
	}
	a, b, frame := binary.LittleEndian.Uint32(data), binary.LittleEndian.Uint32(data[4:]), data[8:]
	if a != 0x3000|uint32(len(frame)) || b != uint32(len(frame)) {
		c.t.Errorf("incorrect header %#x %#x for %d bytes", a, b, len(frame))
	}
	c.short = len(data)%int(ep.MaxPacket) == 0
	c.sent = append(c.sent, bytes.Clone(frame))
	return len(data), nil
}

// receive adds a transfer with frames from the network.
func (c *chip) receive(status uint32, frames ...[]byte) {
	var b []byte
	for _, f := range frames {
		for len(b)%4 != 0 {
			b = append(b, 0xee)
		}
		b = binary.LittleEndian.AppendUint32(b, uint32(len(f)+4)<<16|status)
		b = append(append(b, f...), 0xcc, 0xcc, 0xcc, 0xcc)
	}
	c.in = append(c.in, b)
}

func newChip(t *testing.T) *chip {
	return &chip{t: t, partner: 0x1e1, cable: true}
}

func start(t *testing.T, c *chip) (*LAN95xx, *usbhost.Host, *usbtest.Bus, error) {
	t.Helper()
	bus := usbtest.NewBus(t)
	d := &LAN95xx{MAC: func() ([6]byte, error) { return testMAC, nil }}
	h := &usbhost.Host{Controller: bus, Drivers: []usbhost.Driver{d}}
	if err := h.Start(); err != nil {
		t.Fatal(err)
	}
	bus.Plug(&usbtest.Device{
		Speed: usbhost.High, Vendor: 0x0424, Product: 0xec00, NumInterfaces: 1,
		Interfaces: []byte{9, 4, 0, 0, 3, 0xff, 0, 0xff, 0,
			7, 5, 0x81, 2, 0, 2, 0, 7, 5, 0x02, 2, 0, 2, 0, 7, 5, 0x83, 3, 16, 0, 4},
		Control: c.control, Transfer: c.transfer,
	})
	return d, h, bus, h.Poll()
}

// check makes the driver check the link now.
func check(d *LAN95xx, h *usbhost.Host) {
	d.check = time.Time{}
	h.Poll()
}

func frame(length int) []byte {
	b := make([]byte, length)
	for i := range b {
		b[i] = byte(i * 7)
	}
	return b
}

func TestAttach(t *testing.T) {
	c := newChip(t)
	d, _, _, err := start(t, c)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Link() {
		t.Error("no link")
	}
	if len(c.resets) != 2 || c.resets[0] != regConfig || c.resets[1] != regPower {
		t.Errorf("resets are %#x", c.resets)
	}
	if low, high := c.registers[regAddressLow], c.registers[regAddressHigh]; low != 0x01eb27b8 || high != 0x0302 {
		t.Errorf("address is %#x %#x", low, high)
	}
	if v := c.registers[regMACControl]; v&(1<<18|1<<13) != 0 {
		t.Errorf("the filter of the addresses is off: %#x", v)
	}
	if c.phy[phyAdvertise] != 0x1e1 {
		t.Errorf("abilities are %#x", c.phy[phyAdvertise])
	}
}

func TestAttachErrors(t *testing.T) {
	c := newChip(t)
	c.stuck = regPower
	if d, _, _, err := start(t, c); err != errTimeout || d.Link() {
		t.Errorf("error is %v, link is %v", err, d.Link())
	}

	want := errors.New("no address")
	bus := usbtest.NewBus(t)
	d := &LAN95xx{MAC: func() ([6]byte, error) { return [6]byte{}, want }}
	h := &usbhost.Host{Controller: bus}
	if err := d.Attach(h, &usbhost.Interface{Device: &usbhost.Device{}, Endpoints: []usbhost.Endpoint{
		{In: true, Type: usbhost.Bulk}, {Type: usbhost.Bulk}}}); err != want {
		t.Errorf("error is %v, want %v", err, want)
	}
	if err := d.Attach(h, &usbhost.Interface{Device: &usbhost.Device{}}); err != errEndpoint {
		t.Errorf("error is %v, want %v", err, errEndpoint)
	}
}

func TestDuplex(t *testing.T) {
	for _, test := range []struct {
		name    string
		partner uint16
		full    bool
	}{
		{"100 full", 0x1e1, true},
		{"100 half", 0x0a1, false},
		{"100 half and 10 full", 0x0e1, false},
		{"10 full", 0x061, true},
		{"10 half", 0x021, false},
		{"no negotiation", 0, false},
	} {
		c := newChip(t)
		c.partner = test.partner
		d, _, _, err := start(t, c)
		if err != nil || !d.Link() {
			t.Fatalf("%s: link is %v, %v", test.name, d.Link(), err)
		}
		v := c.registers[regMACControl]
		if full, own := v&(1<<20) != 0, v&(1<<23) == 0; full != test.full || own != test.full {
			t.Errorf("%s: MAC control is %#x", test.name, v)
		}
		if v&(macTxEnable|macRxEnable) != macTxEnable|macRxEnable {
			t.Errorf("%s: the MAC is off", test.name)
		}
	}
}

func TestCable(t *testing.T) {
	c := newChip(t)
	c.cable = false
	d, h, bus, err := start(t, c)
	if err != nil || d.Link() {
		t.Fatalf("link is %v, %v", d.Link(), err)
	}
	if err := d.Send(frame(60)); err != errNoLink {
		t.Errorf("Send returns %v", err)
	}
	if n, err := d.Receive(make([]byte, MaxFrame)); n != 0 || err != nil {
		t.Errorf("Receive returns %d, %v", n, err)
	}

	c.cable = true
	h.Poll()
	if d.Link() {
		t.Error("the driver checks the link in each Poll")
	}
	check(d, h)
	if !d.Link() {
		t.Error("no link after the cable is connected")
	}

	// A person moves the cable to a port with half duplex between two checks.
	c.dropped, c.partner = true, 0x0a1
	check(d, h)
	check(d, h)
	if v := c.registers[regMACControl]; !d.Link() || v&macFullDuplex != 0 {
		t.Errorf("link is %v, MAC control is %#x", d.Link(), v)
	}

	bus.Plug(nil)
	h.Poll()
	if d.Link() {
		t.Error("link without a device")
	}
	if _, err := d.Receive(make([]byte, MaxFrame)); err != errNoDevice {
		t.Errorf("Receive returns %v", err)
	}
}

func TestSend(t *testing.T) {
	c := newChip(t)
	d, _, _, err := start(t, c)
	if err != nil {
		t.Fatal(err)
	}
	// Frames of 504 and 1016 bytes end at the end of a packet.
	for _, length := range []int{14, 60, 503, 504, 505, 1016, 1514} {
		want := frame(length)
		if err := d.Send(want); err != nil {
			t.Fatal(err)
		}
		if got := c.sent[len(c.sent)-1]; !bytes.Equal(got, want) {
			t.Errorf("%d bytes: the network received %d different bytes", length, len(got))
		}
		if c.short {
			t.Errorf("%d bytes: no short packet", length)
		}
	}
	for _, length := range []int{0, 13, 1515} {
		if err := d.Send(frame(length)); err != errLength {
			t.Errorf("%d bytes: Send returns %v", length, err)
		}
	}
	c.stall = true
	if err := d.Send(frame(60)); err != usbhost.ErrStall {
		t.Errorf("Send returns %v", err)
	}
	if err := d.Send(frame(60)); err != nil {
		t.Errorf("Send after a stall returns %v", err)
	}
}

func TestReceive(t *testing.T) {
	c := newChip(t)
	d, _, _, err := start(t, c)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, MaxFrame)
	expect := func(name string, length int, wantErr error) {
		t.Helper()
		n, err := d.Receive(buf)
		if n != length || err != wantErr || !bytes.Equal(buf[:n], frame(length)) {
			t.Errorf("%s: received %d bytes, %v", name, n, err)
		}
	}
	expect("empty", 0, nil)
	for _, length := range []int{60, 61, 504, 1016, 1514} {
		c.receive(0, frame(length))
		expect("frame", length, nil)
	}
	expect("empty again", 0, nil)

	c.receive(0, frame(61), frame(62), frame(63))
	expect("first of three", 61, nil)
	expect("second of three", 62, nil)
	expect("third of three", 63, nil)
	expect("after three", 0, nil)

	c.receive(rxError, frame(60))
	expect("damaged", 0, nil)
	c.receive(0, frame(5))
	expect("too short", 0, nil)
	c.in = append(c.in, []byte{1, 2})
	expect("no header", 0, errHeader)
	c.in = append(c.in, append([]byte{0, 0, 200, 0}, frame(100)...))
	expect("length after the end", 0, errHeader)
	c.receive(0, frame(MaxFrame+4))
	expect("too long", 0, errBuffer)

	c.stall = true
	expect("stall", 0, usbhost.ErrStall)
	c.receive(0, frame(60))
	expect("after all errors", 60, nil)
}
