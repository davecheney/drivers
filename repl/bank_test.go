package repl

import (
	"strings"
	"testing"

	"tinygo.org/x/drivers/gpio"
)

type fakeBank [3]gpio.State

func (b *fakeBank) Pins() int                           { return len(b) }
func (b *fakeBank) State(pin uint8) (gpio.State, error) { return b[pin], nil }
func (b *fakeBank) String() string                      { return "fake" }

func (b *fakeBank) Output(pin uint8, p gpio.Polarity) gpio.Output {
	b[pin] = gpio.State{Function: gpio.FunctionOutput, High: bool(p)}
	return bankPin{&b[pin], p}
}

func (b *fakeBank) Input(pin uint8, p gpio.Polarity) gpio.Input {
	b[pin] = gpio.State{}
	return bankPin{&b[pin], p}
}

type bankPin struct {
	state    *gpio.State
	polarity gpio.Polarity
}

func (p bankPin) Set(active bool) { p.state.High = active != bool(p.polarity) }
func (p bankPin) Get() bool       { return p.state.High != bool(p.polarity) }

func TestGPIO(t *testing.T) {
	const usage = "usage: gpio [<index> [<pin> [input|output [active-low]|on|off]]]\r\n"
	for _, test := range []struct {
		name string
		in   []string
		out  string // the output of the last line
		pin  gpio.State
	}{
		{"banks", []string{"gpio"}, "0: fake, 3 pins\r\n", gpio.State{}},
		{"pins", []string{"gpio 0"}, "0: input 0\r\n1: input 1\r\n2: alternate 1\r\n", gpio.State{}},
		{"output", []string{"gpio 0 0 output", "gpio 0 0"}, "0: output 0\r\n", gpio.State{Function: gpio.FunctionOutput}},
		{"on", []string{"gpio 0 0 output", "gpio 0 0 on", "gpio 0 0"}, "0: output 1\r\n", gpio.State{Function: gpio.FunctionOutput, High: true}},
		{"off", []string{"gpio 0 0 output", "gpio 0 0 on", "gpio 0 0 off"}, "", gpio.State{Function: gpio.FunctionOutput}},
		{"active low", []string{"gpio 0 0 output active-low", "gpio 0 0"}, "0: output 1\r\n", gpio.State{Function: gpio.FunctionOutput, High: true}},
		{"active low on", []string{"gpio 0 0 output active-low", "gpio 0 0 on"}, "", gpio.State{Function: gpio.FunctionOutput}},
		{"input", []string{"gpio 0 0 output", "gpio 0 0 on", "gpio 0 0 input", "gpio 0 0 on"}, "repl: make the pin an output first\r\n", gpio.State{}},
		{"no pin", []string{"gpio 0 3"}, "repl: the bank has no pin with this number\r\n", gpio.State{}},
		{"incorrect word", []string{"gpio 0 0 output low"}, usage, gpio.State{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			b := &fakeBank{1: {High: true}, 2: {Function: gpio.FunctionAlternate, High: true}}
			port := &fakePort{}
			r := REPL{Port: port, Commands: []Command{GPIO(b)}}
			for _, line := range test.in {
				port.in, port.out = []byte(line+"\r"), nil
				r.Poll()
			}
			last := test.in[len(test.in)-1]
			got := strings.TrimSuffix(strings.TrimPrefix(string(port.out), last+"\r\n"), "> ")
			if got != test.out {
				t.Errorf("output is %q, want %q", got, test.out)
			}
			if b[0] != test.pin {
				t.Errorf("pin is %v, want %v", b[0], test.pin)
			}
		})
	}
}
