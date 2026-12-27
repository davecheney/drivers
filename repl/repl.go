// Package repl operates devices from a serial terminal.
package repl

import (
	"errors"
	"strings"
)

// Port is the terminal connection. machine.Serial implements it.
type Port interface {
	Buffered() int
	ReadByte() (byte, error)
	Write(p []byte) (int, error)
}

// Command is one command of a REPL.
type Command struct {
	Name  string
	Usage string // the arguments, for example "on|off"

	// Run runs the command. It returns ErrUsage if the arguments are not correct.
	Run func(out Port, args []string) error
}

// ErrUsage makes the REPL print the usage of the command.
var ErrUsage = errors.New("repl: incorrect arguments")

// REPL reads command lines from Port and runs them.
type REPL struct {
	Port     Port
	Commands []Command

	line   [80]byte
	n      int
	lastCR bool
}

// Poll processes the bytes that are available. It does not wait for more.
func (r *REPL) Poll() {
	for r.Port.Buffered() > 0 {
		b, err := r.Port.ReadByte()
		if err != nil {
			return
		}
		r.input(b)
	}
}

func (r *REPL) input(b byte) {
	lastCR := r.lastCR
	r.lastCR = b == '\r'
	switch {
	case b == '\n' && lastCR:
		// CR LF is one line end.
	case b == '\r' || b == '\n':
		r.print("\r\n")
		line := string(r.line[:r.n])
		r.n = 0
		r.run(strings.Fields(line))
		r.print("> ")
	case b == '\b' || b == 0x7f:
		if r.n > 0 {
			r.n--
			r.print("\b \b")
		}
	case b >= ' ' && b < 0x7f && r.n < len(r.line):
		r.line[r.n] = b
		r.n++
		r.Port.Write(r.line[r.n-1 : r.n])
	}
}

func (r *REPL) run(args []string) {
	if len(args) == 0 {
		return
	}
	for _, c := range r.Commands {
		if c.Name != args[0] {
			continue
		}
		if err := c.Run(r.Port, args[1:]); err == ErrUsage {
			r.print("usage: " + c.Name + " " + c.Usage + "\r\n")
		} else if err != nil {
			r.print(err.Error() + "\r\n")
		}
		return
	}
	r.print("commands:\r\n")
	for _, c := range r.Commands {
		r.print("  " + c.Name + " " + c.Usage + "\r\n")
	}
}

func (r *REPL) print(s string) {
	r.Port.Write([]byte(s))
}
