package usbhost

import (
	"bytes"
	"fmt"
	"math/rand"
	"testing"
	"time"
)

// bus simulates the channel of the controller, a high-speed hub with a translator, and one device.
// Its clock counts ticks of about 2 microseconds. Each call takes some time.
const ticks = 64 // for each microframe

type bus struct {
	t       *testing.T
	random  *rand.Rand
	clock   uint32
	trouble int  // percentage of transactions that fail, and of transactions that receive a NAK
	silent  bool // the device does not respond
	address uint32
	packet  int
	pid     [2]uint32 // of the device for each direction, out and in
	stall   bool

	received []byte
	send     [][]byte // the packets of the device
	buf      []byte   // the DMA buffer

	// the translator
	pending  bool
	ready    uint32 // the clock when the result is available
	startAt  uint32 // the microframe of a periodic start
	flags    uint32
	response []byte

	starts int
}

func (b *bus) frame() uint32 {
	b.clock++
	return b.clock / ticks & frameMask
}

func (b *bus) read(p []byte) { copy(p, b.buf) }

func (b *bus) chance(percent int) bool { return b.random.Intn(100) < percent }

// device does a transaction. An error is before or after the device receives the data.
func (b *bus) device(o operation, data []byte) (flags uint32, response []byte) {
	in := o.channel&channelIn != 0
	if o.channel>>22&0x7f != b.address {
		b.t.Errorf("address is %d", o.channel>>22&0x7f)
	}
	if b.silent {
		return 1 << 7, nil
	}
	if o.pid == pidSetup {
		if b.chance(b.trouble) {
			return 1 << 7, nil
		}
		b.received = append(b.received, data...)
		b.pid = [2]uint32{pidData1, pidData1}
		return intComplete, nil
	}
	if b.stall {
		return intStall, nil
	}
	if b.chance(b.trouble) {
		return intNAK, nil
	}
	if in {
		if len(b.send) == 0 {
			return intNAK, nil
		}
		if o.pid != b.pid[1] {
			// A previous result was late. The controller ignores this packet.
			b.send = b.send[1:]
			b.pid[1] ^= pidData1
			return 1 << 10, nil
		}
		if b.chance(b.trouble) {
			return 1 << 7, nil
		}
		response = b.send[0]
		b.send = b.send[1:]
	} else {
		if b.chance(b.trouble) {
			return 1 << 7, nil // the device does not receive the packet
		}
		if o.pid == b.pid[0] {
			b.received = append(b.received, data...)
			b.pid[0] ^= pidData1
		}
		if b.chance(b.trouble) {
			return 1 << 7, nil // the controller does not receive the ACK, and sends the packet again
		}
		return intComplete, nil
	}
	b.pid[1] ^= pidData1
	return intComplete, response
}

func (b *bus) execute(o operation, end time.Time) (flags, left uint32) {
	b.clock += uint32(b.random.Intn(3)) // the time of the program
	now := b.clock/ticks + 1            // a transaction starts in the next microframe
	periodic := EndpointType(o.channel>>channelTypePos&3) == Interrupt
	if periodic && now&1 != o.channel>>29&1 {
		now++
	}
	b.clock = now*ticks + ticks/4
	if o.split == 0 {
		return b.direct(o)
	}

	left = o.pid<<sizePIDPos | uint32(o.packets)<<sizePacketsPos | uint32(o.size)
	if o.split&(1<<14-1) != 5<<7|3 || o.split>>14&3 != 3 || o.packets != 1 {
		b.t.Fatalf("split is %#x, %d packets", o.split, o.packets)
	}
	if o.split&splitComplete == 0 {
		b.starts++
		if b.pending && b.clock < b.ready {
			return intHalted | intNAK, left
		}
		if periodic && now&7 > 5 {
			b.t.Errorf("start split in microframe %d", now&7)
		}
		b.pending, b.startAt = true, now
		b.flags, b.response = b.device(o, o.data)
		b.ready = b.clock + uint32(ticks+b.random.Intn(2*ticks))
		return intHalted | intACK, left
	}

	if !b.pending {
		b.t.Error("complete split without a start split")
		return intHalted | 1<<7, left
	}
	if periodic && now < b.startAt+2 {
		b.t.Errorf("complete split %d microframes after the start", now-b.startAt)
	}
	if periodic && now > b.startAt+4 {
		b.pending = false // the hub removes a late result
		return intHalted | intNYET, left
	}
	if b.clock < b.ready {
		return intHalted | intNYET, left
	}
	b.pending = false
	if b.flags != intComplete {
		return intHalted | b.flags, left
	}
	if o.channel&channelIn == 0 && o.size != 0 {
		b.t.Errorf("complete split has %d bytes", o.size)
	}
	copy(b.buf, b.response)
	return intHalted | intComplete, (o.pid^pidData1)<<sizePIDPos | uint32(o.size-len(b.response))
}

// direct does all packets of an operation. It stops at an error, and at a NAK for data to the device.
func (b *bus) direct(o operation) (flags, left uint32) {
	in, periodic := o.channel&channelIn != 0, EndpointType(o.channel>>channelTypePos&3) == Interrupt
	offset, count := 0, o.packets
	for count > 0 {
		var data []byte
		if !in {
			data = o.data[offset:min(offset+b.packet, len(o.data))]
		}
		flags, response := b.device(o, data)
		if flags == intNAK && in && !periodic && len(b.send) > 0 {
			continue // the controller repeats the transaction
		}
		if flags != intComplete {
			// The byte count is not correct after an error.
			return intHalted | flags, o.pid<<sizePIDPos | uint32(count)<<sizePacketsPos | 0x7ffff
		}
		copy(b.buf[offset:], response)
		offset += len(data) + len(response)
		count--
		if o.pid != pidSetup {
			o.pid ^= pidData1
		}
		if in && len(response) < b.packet {
			break
		}
	}
	return intHalted | intComplete, o.pid<<sizePIDPos | uint32(count)<<sizePacketsPos | uint32(o.size-offset)
}

func newBus(t *testing.T, seed int64, packet, trouble int) *bus {
	return &bus{t: t, random: rand.New(rand.NewSource(seed)), clock: uint32(seed * 7), address: 9,
		packet: packet, trouble: trouble, buf: make([]byte, dwc2Buffer)}
}

func split(data []byte, packet int) (packets [][]byte) {
	for len(data) >= packet {
		packets = append(packets, data[:packet])
		data = data[packet:]
	}
	return append(packets, data)
}

func TestTransfer(t *testing.T) {
	hub := &Device{Address: 5}
	for _, slow := range []bool{false, true} {
		for _, trouble := range []int{0, 8} {
			t.Run(fmt.Sprintf("slow=%v,trouble=%d", slow, trouble), func(t *testing.T) {
				failed := 0
				for seed := range int64(300) {
					ep := &Endpoint{Device: &Device{Address: 9}, Type: Bulk, MaxPacket: 512}
					parent := (*Device)(nil)
					if slow {
						parent = hub
						ep.Device.Speed, ep.MaxPacket = Full, 64
					}
					b := newBus(t, seed, int(ep.MaxPacket), trouble)
					want := make([]byte, b.random.Intn(10000))
					b.random.Read(want)

					pid := uint32(pidData0)
					n, err := transfer(b, ep, &pid, want, parent, 3)
					if err == ErrBus && trouble > 0 {
						failed++ // three errors in succession
						continue
					}
					if n != len(want) || err != nil || !bytes.Equal(b.received, want) || pid != b.pid[0] {
						t.Fatalf("seed %d: sent %d of %d, %v", seed, len(b.received), len(want), err)
					}

					// The program has more space than the device has data.
					ep.In, pid = true, pidData0
					b.send = split(want, b.packet)
					got := make([]byte, len(want)+1+b.random.Intn(5000))
					n, err = transfer(b, ep, &pid, got, parent, 3)
					if err == ErrBus && trouble > 0 {
						failed++
						continue
					}
					if n != len(want) || err != nil || !bytes.Equal(got[:n], want) || pid != b.pid[1] {
						t.Fatalf("seed %d: received %d of %d, %v", seed, n, len(want), err)
					}
				}
				if failed > 150 {
					t.Errorf("%d of 600 transfers failed", failed)
				}
			})
		}
	}
}

func TestInterruptTransfer(t *testing.T) {
	hub := &Device{Address: 5}
	for _, parent := range []*Device{nil, hub} {
		b := newBus(t, 1, 8, 0)
		b.address = 9
		ep := &Endpoint{Device: &Device{Address: 9, Speed: Low}, Type: Interrupt, In: true, MaxPacket: 8}
		pid := uint32(pidData0)
		var got [16]byte
		lost := 0
		for i := range 500 {
			b.clock += uint32(b.random.Intn(10 * ticks))
			if i%3 == 0 {
				if n, err := transfer(b, ep, &pid, got[:], parent, 3); n != 0 || err != ErrNAK {
					t.Fatalf("without data: %d, %v", n, err)
				}
			}
			report := []byte{byte(i), 1, 2, 3, 4, 5, 6, 7}[:1+i%8]
			b.send = [][]byte{report}
			n, err := transfer(b, ep, &pid, got[:], parent, 3)
			if err == ErrNAK {
				lost++
			} else if err != nil || !bytes.Equal(got[:n], report) {
				t.Fatalf("report %d: % x, %v", i, got[:n], err)
			}
		}
		// The microframe can change between the decision and the start of the channel.
		if lost > 25 {
			t.Errorf("%d of 500 reports are lost", lost)
		}
	}
}

func TestSplitControl(t *testing.T) {
	b := newBus(t, 3, 8, 0)
	ep := &Endpoint{Device: &Device{Address: 9, Speed: Low}, MaxPacket: 8}
	hub := &Device{Address: 5}
	pid := uint32(pidSetup)
	setup := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	if n, err := transfer(b, ep, &pid, setup, hub, 3); n != 8 || err != nil || !bytes.Equal(b.received, setup) {
		t.Errorf("setup: %d, %v, % x", n, err, b.received)
	}
	ep.In, pid = true, pidData1
	b.send = split([]byte("eighteen bytes long"), 8)
	got := make([]byte, 19)
	if n, err := transfer(b, ep, &pid, got, hub, 3); n != 19 || err != nil || string(got) != "eighteen bytes long" {
		t.Errorf("data: %d, %v, %q", n, err, got)
	}
	ep.In, pid = false, pidData1
	if n, err := transfer(b, ep, &pid, nil, hub, 3); n != 0 || err != nil {
		t.Errorf("status: %d, %v", n, err)
	}

	b.stall = true
	if _, err := transfer(b, ep, &pid, got, hub, 3); err != ErrStall {
		t.Errorf("stall: %v", err)
	}
	b.stall, b.silent, b.starts = false, true, 0
	if _, err := transfer(b, ep, &pid, got, hub, 3); err != ErrBus || b.starts != 3 {
		t.Errorf("no device: %v after %d attempts", err, b.starts)
	}
}

func TestTranslator(t *testing.T) {
	root := &Device{Address: 1}
	fast := &Device{Address: 2, Parent: root, Port: 1}
	slowHub := &Device{Address: 3, Parent: fast, Port: 4, Speed: Full}
	for _, test := range []struct {
		d    *Device
		hub  *Device
		port uint8
	}{
		{root, nil, 0},
		{fast, nil, 0},
		{slowHub, fast, 4},
		{&Device{Parent: slowHub, Port: 2, Speed: Low}, fast, 4},
		{&Device{Parent: root, Port: 3, Speed: Low}, root, 3},
	} {
		if hub, port := test.d.translator(); hub != test.hub || port != test.port {
			t.Errorf("%+v: got %+v, port %d", test.d, hub, port)
		}
	}
}
