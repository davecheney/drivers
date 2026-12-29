package repl

import (
	"errors"

	"tinygo.org/x/drivers/internal/ascii"
	"tinygo.org/x/drivers/repl/bank"
	"tinygo.org/x/machine/gpio"
)

var (
	errNoPin     = errors.New("repl: the bank has no pin with this number")
	errNotOutput = errors.New("repl: make the pin an output first")
)

// bankOutputs is a bank.Bank and the outputs that the command got from it.
type bankOutputs struct {
	bank.Bank
	outputs []bank.Output
}

// GPIO returns the gpio command, which shows and changes the pins of banks.
func GPIO(banks ...bank.Bank) Command {
	list := make([]bankOutputs, len(banks))
	for i, b := range banks {
		list[i] = bankOutputs{b, make([]bank.Output, b.Pins())}
	}
	return indexed("gpio", "[<pin> [input|output [active-low]|on|off]]", list,
		func(b bankOutputs) string { return describe(b.Bank) + ", " + ascii.Itoa(b.Pins()) + " pins" },
		func(out Port, b bankOutputs, args []string) error {
			if len(args) == 0 {
				for pin := range b.outputs {
					if err := b.print(out, uint8(pin)); err != nil {
						return err
					}
				}
				return nil
			}
			pin, ok := ascii.ParseUint(args[0])
			if !ok {
				return ErrUsage
			}
			if pin >= uint(len(b.outputs)) {
				return errNoPin
			}
			if len(args) == 1 {
				return b.print(out, uint8(pin))
			}
			return b.set(uint8(pin), args[1:])
		})
}

func (b bankOutputs) set(pin uint8, args []string) error {
	polarity := gpio.ActiveHigh
	if len(args) == 2 && args[0] == "output" && args[1] == "active-low" {
		polarity = gpio.ActiveLow
	} else if len(args) != 1 {
		return ErrUsage
	}
	switch args[0] {
	case "input":
		b.Input(pin, gpio.ActiveHigh)
		b.outputs[pin] = nil
	case "output":
		b.outputs[pin] = b.Output(pin, polarity)
	case "on", "off":
		if b.outputs[pin] == nil {
			return errNotOutput
		}
		b.outputs[pin].Set(args[0] == "on")
	default:
		return ErrUsage
	}
	return nil
}

// print writes the function and the level of a pin, for example "17: output 1".
func (b bankOutputs) print(out Port, pin uint8) error {
	s, err := b.State(pin)
	if err != nil {
		return err
	}
	line := ascii.Itoa(int(pin)) + ": "
	switch s.Function {
	case bank.FunctionInput:
		line += "input "
	case bank.FunctionOutput:
		line += "output "
	case bank.FunctionAlternate:
		line += "alternate "
	default:
		line += "unused "
	}
	if s.High {
		line += "1"
	} else {
		line += "0"
	}
	out.Write([]byte(line + "\r\n"))
	return nil
}
