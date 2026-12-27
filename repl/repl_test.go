package repl

import (
	"errors"
	"fmt"
	"image/color"
	"strings"
	"testing"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/i2c"
	"tinygo.org/x/drivers/internal/usbtest"
	"tinygo.org/x/drivers/spi"
	"tinygo.org/x/drivers/usbhost"
)

type fakePort struct {
	in, out []byte
}

func (p *fakePort) Buffered() int { return len(p.in) }

func (p *fakePort) ReadByte() (byte, error) {
	b := p.in[0]
	p.in = p.in[1:]
	return b, nil
}

func (p *fakePort) Write(b []byte) (int, error) {
	p.out = append(p.out, b...)
	return len(b), nil
}

type fakePin struct {
	log string
}

func (p *fakePin) Set(active bool) {
	if active {
		p.log += "1"
	} else {
		p.log += "0"
	}
}

func TestREPL(t *testing.T) {
	const list = "commands:\r\n  gpio [<index> on|off]\r\n  fail \r\n"
	for _, test := range []struct {
		name, in, out, pin string
	}{
		{"on and off", "gpio 0 on\rgpio 0 off\r", "gpio 0 on\r\n> gpio 0 off\r\n> ", "10"},
		{"no line end", "gpio 0 on", "gpio 0 on", ""},
		{"CR LF", "gpio 0 on\r\ngpio 0 off\n", "gpio 0 on\r\n> gpio 0 off\r\n> ", "10"},
		{"backspace", "\x7fgpio 0 ofx\x7ff\r", "gpio 0 ofx\b \bf\r\n> ", "0"},
		{"spaces", "  gpio   0 on \r", "  gpio   0 on \r\n> ", "1"},
		{"empty line", "\r", "\r\n> ", ""},
		{"usage", "gpio 0 blue\r", "gpio 0 blue\r\nusage: gpio [<index> on|off]\r\n> ", ""},
		{"list", "gpio\r", "gpio\r\n0: no description\r\n> ", ""},
		{"no index", "gpio on\r", "gpio on\r\nusage: gpio [<index> on|off]\r\n> ", ""},
		{"no device", "gpio 1 on\r", "gpio 1 on\r\nrepl: no device with this index\r\n> ", ""},
		{"error", "fail\r", "fail\r\nbroken\r\n> ", ""},
		{"unknown", "help\r", "help\r\n" + list + "> ", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			port := &fakePort{in: []byte(test.in)}
			pin := &fakePin{}
			r := REPL{Port: port, Commands: []Command{
				Output(pin),
				{Name: "fail", Run: func(Port, []string) error { return errors.New("broken") }},
			}}
			r.Poll()
			if string(port.out) != test.out {
				t.Errorf("output is %q, want %q", port.out, test.out)
			}
			if pin.log != test.pin {
				t.Errorf("pin is %q, want %q", pin.log, test.pin)
			}
		})
	}
}

func TestLongLine(t *testing.T) {
	port := &fakePort{in: make([]byte, 200)}
	for i := range port.in {
		port.in[i] = 'x'
	}
	r := REPL{Port: port}
	r.Poll()
	if len(port.out) != len(r.line) {
		t.Errorf("accepted %d bytes, want %d", len(port.out), len(r.line))
	}
}

// loopback is an SPI bus that receives the bytes that it sends.
type loopback struct{}

func (loopback) Begin(uint32, spi.Mode) error { return nil }
func (loopback) Write(w []byte) error         { return nil }
func (loopback) Read(r []byte) error          { return nil }
func (loopback) Transfer(w, r []byte) error   { copy(r, w); return nil }

func TestSPI(t *testing.T) {
	for _, test := range []struct{ in, out string }{
		{"spi 0 2a 0 FF\r", "spi 0 2a 0 FF\r\n2a 00 ff \r\n> "},
		{"spi 0 m3 2a\r", "spi 0 m3 2a\r\n2a \r\n> "},
		{"spi\r", "spi\r\n0: 5 Hz\r\n> "},
		{"spi 1 2a\r", "spi 1 2a\r\nrepl: no device with this index\r\n> "},
		{"spi 0\r", "spi 0\r\nusage: spi [<index> [m<mode>] <hex byte>...]\r\n> "},
		{"spi 0 m4 2a\r", "spi 0 m4 2a\r\nusage: spi [<index> [m<mode>] <hex byte>...]\r\n> "},
		{"spi x 2a\r", "spi x 2a\r\nusage: spi [<index> [m<mode>] <hex byte>...]\r\n> "},
		{"spi -1 2a\r", "spi -1 2a\r\nusage: spi [<index> [m<mode>] <hex byte>...]\r\n> "},
		{"spi 0 100\r", "spi 0 100\r\nusage: spi [<index> [m<mode>] <hex byte>...]\r\n> "},
		{"spi 0 zz\r", "spi 0 zz\r\nusage: spi [<index> [m<mode>] <hex byte>...]\r\n> "},
	} {
		port := &fakePort{in: []byte(test.in)}
		r := REPL{Port: port, Commands: []Command{SPI(&spi.Conn{Bus: loopback{}, Frequency: 5})}}
		r.Poll()
		if string(port.out) != test.out {
			t.Errorf("output is %q, want %q", port.out, test.out)
		}
	}
}

type fakeScreen struct {
	log string
}

func (s *fakeScreen) Size() (w, h int16) { return 128, 160 }

func (s *fakeScreen) FillRectangle(x, y, width, height int16, c color.RGBA) error {
	s.log += fmt.Sprint("fill ", x, y, width, height, c)
	return nil
}

func (s *fakeScreen) SetRotation(rotation drivers.Rotation) error {
	s.log += fmt.Sprint("rotate ", rotation)
	return nil
}

func (s *fakeScreen) Command(code uint8, data []byte) error {
	s.log += fmt.Sprintf("command %x %x", code, data)
	return nil
}

func (s *fakeScreen) Display() error {
	s.log += " show"
	return nil
}

func TestDisplay(t *testing.T) {
	for _, test := range []struct{ in, log string }{
		{"fill ff8001", "fill 0 0 128 160 {255 128 1 255} show"},
		{"rect 1 2 3 4 0000ff", "fill 1 2 3 4 {0 0 255 255} show"},
		{"rotate 3", "rotate 3 show"},
		{"cmd 36 c8", "command 36 c8"},
		{"cmd 21", "command 21 "},
		{"", ""},
		{"fill", ""},
		{"fill ff", ""},
		{"fill red", ""},
		{"rect 1 2 3 ff0000", ""},
		{"rect 1 2 x 4 ff0000", ""},
		{"rotate 4", ""},
		{"cmd 100", ""},
		{"spin 1", ""},
	} {
		s := &fakeScreen{}
		err := Display(nil, s).Run(nil, strings.Fields("1 "+test.in))
		if s.log != test.log || (err == ErrUsage) != (test.log == "") {
			t.Errorf("%q: log is %q, error is %v, want %q", test.in, s.log, err, test.log)
		}
	}
}

func TestParseUint(t *testing.T) {
	for _, test := range []struct {
		s           string
		base, limit uint32
		want        uint32
		ok          bool
	}{
		{"0", 10, 3, 0, true},
		{"3", 10, 3, 3, true},
		{"4", 10, 3, 0, false},
		{"32767", 10, 32767, 32767, true},
		{"32768", 10, 32767, 0, false},
		{"0fF", 16, 255, 255, true},
		{"100", 16, 255, 0, false},
		{"ffffffff", 16, 0xffffffff, 0xffffffff, true},
		{"100000000", 16, 0xffffffff, 0, false},
		{"99999999999999999999", 10, 0xffffffff, 0, false},
		{"", 10, 9, 0, false},
		{"-1", 10, 9, 0, false},
		{"a", 10, 99, 0, false},
		{"g", 16, 99, 0, false},
		{"/", 10, 0xffffffff, 0, false},
		{":", 10, 0xffffffff, 0, false},
		{"\x11", 10, 0xffffffff, 0, false},
		{"\x01", 16, 0xffffffff, 0, false},
	} {
		got, err := parseUint(test.s, test.base, test.limit)
		if got != test.want || (err == nil) != test.ok {
			t.Errorf("%q: got %d, %v", test.s, got, err)
		}
	}
}

// fakeI2C is a bus with devices at two addresses.
type fakeI2C struct {
	log string
	err error
}

func (b *fakeI2C) String() string { return "SDA 4" }

func (b *fakeI2C) Transfer(address uint8, prefix, w, r []byte) error {
	if b.err != nil {
		return b.err
	}
	if address != 0x48 && address != 0x50 {
		return i2c.ErrNoDevice
	}
	b.log += fmt.Sprintf("%x:%x,%x,%d ", address, prefix, w, len(r))
	for i := range r {
		r[i] = byte(i + 1)
	}
	return nil
}

func TestI2C(t *testing.T) {
	const usage = "usage: i2c [<index> scan | read <address> <register> <count> | write <address> <register> <byte>...]\r\n"
	for _, test := range []struct {
		in, out, log string
		err          error
	}{
		{in: "i2c", out: "0: SDA 4\r\n"},
		{in: "i2c 0 scan", out: "48 50 \r\n", log: "48:,,1 50:,,1 "},
		{in: "i2c 0 scan", out: "broken\r\n", err: errors.New("broken")},
		{in: "i2c 0 read 48 1 10", out: "01 02 03 04 05 06 07 08 09 0a \r\n", log: "48:01,,10 "},
		{in: "i2c 0 read 49 1 2", out: "i2c: no device at this address\r\n"},
		{in: "i2c 0 read 48 1", out: usage},
		{in: "i2c 0 read 148 1 2", out: usage},
		{in: "i2c 0 write 48 1 60 a0", log: "48:01,60a0,0 "},
		{in: "i2c 0 write 48 1", out: usage},
		{in: "i2c 0 erase 48 1 2", out: usage},
		{in: "i2c scan", out: usage},
		{in: "i2c 0", out: usage},
	} {
		port := &fakePort{in: []byte(test.in + "\r")}
		bus := &fakeI2C{err: test.err}
		r := REPL{Port: port, Commands: []Command{I2C(bus)}}
		r.Poll()
		if want := test.in + "\r\n" + test.out + "> "; string(port.out) != want {
			t.Errorf("%s: output is %q, want %q", test.in, port.out, want)
		}
		if bus.log != test.log {
			t.Errorf("%s: transfers are %q, want %q", test.in, bus.log, test.log)
		}
	}
}

func TestUSB(t *testing.T) {
	b := usbtest.NewBus(t)
	hub := usbtest.NewHub(usbhost.High, 2)
	b.PlugHub(hub, 2, &usbtest.Device{Speed: usbhost.Low, Vendor: 0x46d, Product: 0xc31c, NumInterfaces: 2,
		Interfaces: []byte{9, 4, 0, 0, 0, 3, 1, 1, 0, 9, 4, 1, 0, 0, 255, 0, 0, 0}})
	b.Plug(hub)
	h := &usbhost.Host{Controller: b}
	h.Start()
	if err := h.Poll(); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ in, out string }{
		{"usb", "0: 2 devices\r\n"},
		{"usb 0 tree", "1: 1234:0001 high speed, class 9\r\n  2: 046d:c31c low speed, class 3 255\r\n"},
		{"usb 0", "usage: usb [<index> tree]\r\n"},
		{"usb 0 reset", "usage: usb [<index> tree]\r\n"},
	} {
		port := &fakePort{in: []byte(test.in + "\r")}
		r := REPL{Port: port, Commands: []Command{USB(h)}}
		r.Poll()
		if want := test.in + "\r\n" + test.out + "> "; string(port.out) != want {
			t.Errorf("%s: output is %q, want %q", test.in, port.out, want)
		}
	}
}
