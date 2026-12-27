package spi

import (
	"errors"
	"fmt"
	"testing"

	"tinygo.org/x/drivers/gpio"
)

type fakeBus struct {
	log      string
	beginErr error
}

func (b *fakeBus) Begin(frequency uint32, mode Mode) error {
	b.log += fmt.Sprintf("begin %d %d;", frequency, mode)
	return b.beginErr
}

func (b *fakeBus) Write(w []byte) error {
	b.log += fmt.Sprintf("write %x;", w)
	return nil
}

func (b *fakeBus) Read(r []byte) error        { return nil }
func (b *fakeBus) Transfer(w, r []byte) error { return nil }

type fakePin struct {
	bus  *fakeBus
	name string
}

func (p fakePin) Set(active bool) {
	p.bus.log += fmt.Sprintf("%s %t;", p.name, active)
}

var _ gpio.Output = fakePin{}

func TestDo(t *testing.T) {
	bus := &fakeBus{}
	a := Conn{Bus: bus, CS: fakePin{bus, "a"}, Frequency: 1000}
	b := Conn{Bus: bus, CS: fakePin{bus, "b"}, Frequency: 2000}
	none := Conn{Bus: bus, Frequency: 3000}
	fail := errors.New("fail")

	check := func(name string, got, want error, log string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: error is %v, want %v", name, got, want)
		}
		if bus.log != log {
			t.Errorf("%s: log is %q, want %q", name, bus.log, log)
		}
		bus.log = ""
	}
	data := []byte{1, 2, 3}
	two := func(tx Tx, data []byte) error {
		tx.Write(data[:1])
		return tx.Write(data[1:])
	}
	check("a", Do(&a, Mode0, data, two), nil, "begin 1000 0;a true;write 01;write 0203;a false;")
	check("b", Do(&b, Mode3, data, two), nil, "begin 2000 3;b true;write 01;write 0203;b false;")
	check("no CS", Do(&none, Mode0, data, two), nil, "begin 3000 0;write 01;write 0203;")
	check("fn error", Do(&a, Mode0, data, func(Tx, []byte) error { return fail }), fail, "begin 1000 0;a true;a false;")
	bus.beginErr = fail
	check("begin error", Do(&a, Mode0, data, two), fail, "begin 1000 0;")
}

func TestPL022Divisors(t *testing.T) {
	const clock = 125_000_000
	for _, test := range []struct{ frequency, rate uint32 }{
		{4_294_967_295, 62_500_000},
		{62_500_000, 62_500_000},
		{62_499_999, 31_250_000},
		{8_000_000, 7_812_500},
		{100_000, 99_681},
		{1923, 1922},
	} {
		prescale, rate, err := pl022Divisors(clock, test.frequency)
		if err != nil {
			t.Errorf("%d: %v", test.frequency, err)
			continue
		}
		if prescale < 2 || prescale > 254 || prescale%2 != 0 || rate < 1 || rate > 256 {
			t.Errorf("%d: divisors %d and %d are out of range", test.frequency, prescale, rate)
		}
		if got := clock / (prescale * rate); got != test.rate {
			t.Errorf("%d: bit rate is %d, want %d", test.frequency, got, test.rate)
		}
	}
	for _, frequency := range []uint32{0, 1, 1922} {
		if _, _, err := pl022Divisors(clock, frequency); err != errFrequency {
			t.Errorf("%d: error is %v", frequency, err)
		}
	}
}

func TestAVRClock(t *testing.T) {
	const clock = 16_000_000
	// The divisors for SPR and SPI2X, ATmega328P datasheet table 19-5.
	divisors := [2][4]uint32{{4, 16, 64, 128}, {2, 8, 32, 64}}
	for _, test := range []struct{ frequency, rate uint32 }{
		{4_294_967_295, 8_000_000},
		{8_000_000, 8_000_000},
		{7_999_999, 4_000_000},
		{5_000_000, 4_000_000},
		{2_000_000, 2_000_000},
		{1_000_000, 1_000_000},
		{500_000, 500_000},
		{250_000, 250_000},
		{249_999, 125_000},
	} {
		control, double, err := avrClock(clock, test.frequency)
		if err != nil {
			t.Errorf("%d: %v", test.frequency, err)
			continue
		}
		if got := clock / divisors[double][control]; got != test.rate {
			t.Errorf("%d: bit rate is %d, want %d", test.frequency, got, test.rate)
		}
	}
	for _, frequency := range []uint32{0, 124_999} {
		if _, _, err := avrClock(clock, frequency); err != errFrequency {
			t.Errorf("%d: error is %v", frequency, err)
		}
	}
}

func TestMcSPIDivisor(t *testing.T) {
	for _, test := range []struct {
		frequency, divisor uint32
		err                error
	}{
		{48_000_000, 1, nil},
		{100_000_000, 1, nil},
		{47_999_999, 2, nil},
		{20_000_000, 3, nil}, // 16 MHz
		{1_000_000, 48, nil},
		{11_719, 4096, nil},
		{11_718, 0, errFrequency},
		{0, 0, errFrequency},
	} {
		divisor, err := mcspiDivisor(48_000_000, test.frequency)
		if divisor != test.divisor || err != test.err {
			t.Errorf("mcspiDivisor(%d) = %d, %v, want %d, %v", test.frequency, divisor, err, test.divisor, test.err)
		}
	}
}
