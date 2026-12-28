package tmp102

import (
	"errors"
	"testing"

	"tinygo.org/x/drivers/i2c"
)

type sensor struct {
	regs map[byte][2]byte
	err  error
}

func (s *sensor) Transfer(address uint8, prefix, w, r []byte) error {
	if address != Address || len(prefix) != 1 || len(w) != 0 || len(r) != 2 {
		return errors.New("incorrect transfer")
	}
	data := s.regs[prefix[0]]
	copy(r, data[:])
	return s.err
}

func TestDevice(t *testing.T) {
	bus := &sensor{regs: map[byte][2]byte{RegConfiguration: {0x60, 0xA0}}}
	d := &Driver{Conn: i2c.Conn{Bus: bus, Address: Address}}
	if !d.Connected() {
		t.Error("Connected returned false")
	}
	// The values are from table 5 of the datasheet.
	for _, test := range []struct {
		data [2]byte
		want int32
	}{
		{[2]byte{0x7F, 0xF0}, 127937},
		{[2]byte{0x19, 0x00}, 25000},
		{[2]byte{0x00, 0x40}, 250},
		{[2]byte{0x00, 0x00}, 0},
		{[2]byte{0xFF, 0xC0}, -250},
		{[2]byte{0xE7, 0x00}, -25000},
		{[2]byte{0xC9, 0x00}, -55000},
	} {
		bus.regs[RegTemperature] = test.data
		if got, err := d.ReadTemperature(); got != test.want || err != nil {
			t.Errorf("% x: got %d, %v, want %d", test.data, got, err, test.want)
		}
	}
	bus.err = errors.New("failed")
	if _, err := d.ReadTemperature(); err != bus.err {
		t.Errorf("got %v", err)
	}
	if d.Connected() {
		t.Error("Connected returned true after an error")
	}
}
