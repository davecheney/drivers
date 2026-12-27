package i2c

import (
	"bytes"
	"testing"
	"time"
)

// wires simulates the two wires and one device with registers at address 0x48.
type wires struct {
	sdaLow, sclLow bool // the controller pulls low
	device         bool // the device pulls SDA low
	stretch        int  // number of reads of SCL that are low after each release
	remaining      int
	stuck          bool // the device holds SCL low
	refuse         bool // the device does not accept data
	writeOnly      bool // the device does not accept a read

	state   state
	bit     int // number of clock pulses in this byte
	shift   byte
	pointer byte
	regs    [256]byte

	starts, stops int
}

type state int

const (
	idle state = iota
	address
	register
	write
	read
)

type sdaPin struct{ *wires }
type sclPin struct{ *wires }

func (w *wires) low() bool { return w.sdaLow || w.device }

func (p sdaPin) Get() bool { return p.low() }

func (p sdaPin) Set(low bool) {
	before := p.low()
	p.sdaLow = low
	if p.sclLow || p.low() == before {
		return
	}
	// SDA changes when SCL is high.
	p.bit, p.device, p.state = 0, false, idle
	if low {
		p.starts++
		p.state = address
	} else {
		p.stops++
	}
}

func (p sclPin) Get() bool {
	if p.remaining > 0 && !p.sclLow {
		p.remaining--
		return true
	}
	return p.sclLow || p.stuck
}

func (p sclPin) Set(low bool) {
	if low == p.sclLow {
		return
	}
	p.sclLow = low
	if !low {
		p.rise()
	} else if p.state != idle {
		p.fall()
	}
}

func (w *wires) rise() {
	w.remaining = w.stretch
	w.bit++
	if w.bit <= 8 {
		w.shift <<= 1
		if !w.low() {
			w.shift |= 1
		}
	} else if w.state == read && !w.low() {
		w.state = idle // the controller does not want more data
	}
}

func (w *wires) fall() {
	switch {
	case w.bit == 8:
		w.device = w.accept()
		return
	case w.bit == 9:
		w.bit, w.device = 0, false
	}
	if w.state == read {
		if w.bit == 8 {
			return
		}
		w.device = w.regs[w.pointer]&(0x80>>w.bit) == 0
	}
}

// accept processes a byte, and returns whether the device acknowledges it.
func (w *wires) accept() bool {
	switch w.state {
	case address:
		if w.shift>>1 != 0x48 || w.writeOnly && w.shift&1 != 0 {
			w.state = idle
			return false
		}
		w.state = register
		if w.shift&1 != 0 {
			w.state = read
		}
		return true
	case register:
		w.pointer, w.state = w.shift, write
		return !w.refuse
	case write:
		w.regs[w.pointer] = w.shift
		w.pointer++
		return true
	case read:
		w.pointer++
	}
	return false
}

func newWires() (*wires, *Conn) {
	w := &wires{}
	return w, &Conn{Bus: NewBitBang(sdaPin{w}, sclPin{w}, 1_000_000), Address: 0x48}
}

func (w *wires) checkIdle(t *testing.T) {
	t.Helper()
	if w.sdaLow || w.sclLow || w.device || w.state != idle {
		t.Errorf("the bus is not idle: %+v", w.state)
	}
	if w.stops != 1 {
		t.Errorf("got %d stops, want 1", w.stops)
	}
}

func TestBitBang(t *testing.T) {
	for _, stretch := range []int{0, 3} {
		w, c := newWires()
		w.stretch = stretch
		data := []byte{0x00, 0xff, 0xa5, 0x5a}
		if err := WriteRegister(c, 0x10, data); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(w.regs[0x10:0x14], data) || w.regs[0x14] != 0 {
			t.Errorf("registers contain % x", w.regs[0x10:0x15])
		}
		if w.starts != 1 {
			t.Errorf("got %d starts, want 1", w.starts)
		}
		w.checkIdle(t)

		w.starts, w.stops = 0, 0
		got := make([]byte, 4)
		if err := ReadRegister(c, 0x10, got); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, data) {
			t.Errorf("got % x, want % x", got, data)
		}
		if w.starts != 2 {
			t.Errorf("got %d starts, want 2", w.starts)
		}
		w.checkIdle(t)
	}
}

func TestBitBangReadOnly(t *testing.T) {
	w, c := newWires()
	w.regs[0], w.regs[1] = 0x12, 0x34
	got := make([]byte, 2)
	if err := c.Bus.Transfer(0x48, nil, nil, got); err != nil {
		t.Fatal(err)
	}
	if got[0] != 0x12 || got[1] != 0x34 {
		t.Errorf("got % x", got)
	}
	w.checkIdle(t)
}

func TestBitBangProbe(t *testing.T) {
	w, c := newWires()
	w.writeOnly = true
	for _, test := range []struct {
		address uint8
		r       []byte
		want    error
	}{
		{0x48, nil, nil},
		{0x49, nil, ErrNoDevice},
		{0x48, make([]byte, 1), ErrNoDevice},
	} {
		w.starts, w.stops = 0, 0
		if err := c.Bus.Transfer(test.address, nil, nil, test.r); err != test.want {
			t.Errorf("address %#x, read %d: got %v, want %v", test.address, len(test.r), err, test.want)
		}
		if w.starts != 1 {
			t.Errorf("got %d starts, want 1", w.starts)
		}
		w.checkIdle(t)
	}
	if w.regs != [256]byte{} || w.pointer != 0 {
		t.Error("a probe changed the device")
	}
}

func TestBitBangErrors(t *testing.T) {
	w, c := newWires()
	c.Address = 0x49
	if err := ReadRegister(c, 0, make([]byte, 1)); err != ErrNoDevice {
		t.Errorf("wrong address: got %v", err)
	}
	w.checkIdle(t)

	w, c = newWires()
	w.refuse = true
	if err := WriteRegister(c, 0, []byte{1}); err != errNoAck {
		t.Errorf("refused data: got %v", err)
	}
	w.checkIdle(t)

	w, c = newWires()
	w.stuck = true
	if err := WriteRegister(c, 0, []byte{1}); err != errBus {
		t.Errorf("stuck clock: got %v", err)
	}

	w, c = newWires()
	w.stretch = 1 << 60
	begin := time.Now()
	if err := WriteRegister(c, 0, []byte{1}); err != errTimeout {
		t.Errorf("long stretch: got %v", err)
	}
	if time.Since(begin) > time.Second {
		t.Error("the timeout is too long")
	}

	for _, address := range []uint8{0, 0x07, 0x78, 0xc8} {
		if err := c.Bus.Transfer(address, nil, nil, make([]byte, 1)); err != errAddress {
			t.Errorf("address %#x: got %v", address, err)
		}
	}
	if err := NewBitBang(sdaPin{w}, sclPin{w}, 0).Transfer(0x48, nil, nil, make([]byte, 1)); err != errFrequency {
		t.Errorf("no frequency: got %v", err)
	}
}

func TestDWTiming(t *testing.T) {
	for _, clock := range []uint32{12_000_000, 48_000_000, 125_000_000, 133_000_000, 200_000_000} {
		for _, frequency := range []uint32{10_000, 100_000, 400_000, 1_000_000} {
			got, err := dwTiming(clock, frequency)
			if err != nil {
				if clock > 12_000_000 {
					t.Errorf("%d, %d: %v", clock, frequency, err)
				}
				continue
			}
			if actual := clock / (got.low + got.high); actual > frequency {
				t.Errorf("%d, %d: the clock is %d", clock, frequency, actual)
			}
			// UM10204 table 10 has the minimum low periods, in nanoseconds.
			if ns := uint64(got.low) * 1e9 / uint64(clock); frequency == 400_000 && ns < 1300 || frequency == 1_000_000 && ns < 500 || frequency == 100_000 && ns < 4700 {
				t.Errorf("%d, %d: SCL is low for %d ns", clock, frequency, ns)
			}
		}
	}
	if got, _ := dwTiming(125_000_000, 400_000); got != (timing{low: 187, high: 126, hold: 38, spike: 11}) {
		t.Errorf("got %+v", got)
	}
	for _, frequency := range []uint32{0, 100, 1_000_001} {
		if _, err := dwTiming(125_000_000, frequency); err != errFrequency {
			t.Errorf("%d: got %v", frequency, err)
		}
	}
}

func TestOMAPTiming(t *testing.T) {
	for _, frequency := range []uint32{25_000, 99_999, 100_000, 100_001, 333_333, 400_000} {
		got, err := omapTiming(frequency)
		if err != nil {
			t.Errorf("%d: %v", frequency, err)
			continue
		}
		low, high := got.low+7, got.high+5
		if got.low > 255 || got.high > 255 {
			t.Errorf("%d: %+v does not fit in the registers", frequency, got)
		}
		if omapSampleClock/(low+high) > frequency {
			t.Errorf("%d: the clock is %d", frequency, omapSampleClock/(low+high))
		}
		// NXP UM10204 table 10, in ns.
		minLow, minHigh := uint32(4700), uint32(4000)
		if frequency > 100_000 {
			minLow, minHigh = 1300, 600
		}
		if low*1000/12 < minLow || high*1000/12 < minHigh {
			t.Errorf("%d: low is %d ns and high is %d ns", frequency, low*1000/12, high*1000/12)
		}
	}
	for _, frequency := range []uint32{0, 24_999, 400_001} {
		if _, err := omapTiming(frequency); err != errFrequency {
			t.Errorf("%d: error is %v", frequency, err)
		}
	}
}

func TestESPTimings(t *testing.T) {
	const clock = 40_000_000
	for frequency := uint32(1000); frequency <= 1_000_000; frequency += 13 {
		got, err := espTimings(clock, frequency)
		if err != nil {
			t.Fatalf("%d: %v", frequency, err)
		}
		if got.divisor > 256 || got.low-1 > 511 || got.high-got.wait > 511 || got.wait > 127 {
			t.Fatalf("%d: %+v does not fit in the registers", frequency, got)
		}
		if uint64(got.divisor)*uint64(got.low+got.high)*uint64(frequency) < clock {
			t.Fatalf("%d: %+v is too fast", frequency, got)
		}
		// NXP UM10204 table 10, in ns.
		minLow, minHigh := uint32(4700), uint32(4000)
		if frequency > 400_000 {
			minLow, minHigh = 500, 260
		} else if frequency > 100_000 {
			minLow, minHigh = 1300, 600
		}
		if low, high := got.low*got.divisor*25, got.high*got.divisor*25; low < minLow || high < minHigh {
			t.Fatalf("%d: low is %d ns and high is %d ns", frequency, low, high)
		}
	}
	for _, frequency := range []uint32{0, 999, 1_000_001} {
		if _, err := espTimings(clock, frequency); err != errFrequency {
			t.Errorf("%d: error is %v", frequency, err)
		}
	}
}
