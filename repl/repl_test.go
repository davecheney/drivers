package repl

import (
	"errors"
	"testing"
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
	const list = "commands:\r\n  led on|off\r\n  fail \r\n"
	for _, test := range []struct {
		name, in, out, pin string
	}{
		{"on and off", "led on\rled off\r", "led on\r\n> led off\r\n> ", "10"},
		{"no line end", "led on", "led on", ""},
		{"CR LF", "led on\r\nled off\n", "led on\r\n> led off\r\n> ", "10"},
		{"backspace", "\x7fled ofx\x7ff\r", "led ofx\b \bf\r\n> ", "0"},
		{"spaces", "  led   on \r", "  led   on \r\n> ", "1"},
		{"empty line", "\r", "\r\n> ", ""},
		{"usage", "led blue\r", "led blue\r\nusage: led on|off\r\n> ", ""},
		{"error", "fail\r", "fail\r\nbroken\r\n> ", ""},
		{"unknown", "help\r", "help\r\n" + list + "> ", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			port := &fakePort{in: []byte(test.in)}
			pin := &fakePin{}
			r := REPL{Port: port, Commands: []Command{
				Output("led", pin),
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
