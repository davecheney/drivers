// This example runs the REPL in QEMU, on the MPS2 AN385 board.
//
//	tinygo run -target=cortex-m-qemu ./examples/repl/qemu
//
// The LED is a register of the board. The board has no display, so the program
// simulates one, and the show command prints it. Exit QEMU with Ctrl-A X.
package main

import (
	"machine"
	"runtime/volatile"
	"strconv"
	"time"
	"unsafe"

	"tinygo.org/x/drivers/repl"
	"tinygo.org/x/drivers/spi"
	"tinygo.org/x/drivers/st7735"
)

// led is LED0 of the board, see hw/misc/mps2-fpgaio.c in QEMU.
type led struct {
	register volatile.Register32
}

func (l *led) Set(active bool) {
	if active {
		l.register.SetBits(1)
	} else {
		l.register.ClearBits(1)
	}
}

// String describes the LED.
func (l *led) String() string { return "LED0" }

var (
	led0 = (*led)(unsafe.Pointer(uintptr(0x40028000)))

	screen  = &panel{}
	display = &st7735.Device{
		Conn: spi.Conn{Bus: screen, Frequency: 8_000_000},
		DC:   dataPin{screen},
	}

	console = &repl.REPL{
		Port: machine.Serial,
		Commands: []repl.Command{
			repl.Output(led0),
			repl.Display(display),
			{Name: "show", Usage: "", Run: show},
		},
	}
)

func main() {
	println("starting the display")
	if err := display.Start(); err != nil {
		println(err.Error())
	}
	print("type help for the commands\r\n> ")
	for {
		console.Poll()
		time.Sleep(time.Millisecond)
	}
}

// show prints the LED and each fourth pixel of the display.
func show(out repl.Port, args []string) error {
	const step = 4
	state := "off"
	if led0.register.Get()&1 != 0 {
		state = "on"
	}
	out.Write([]byte("led is " + state + "\r\n"))
	w, h := display.Size()
	for y := 0; y < int(h); y += 2 * step {
		var line []byte
		for x := 0; x < int(w); x += step {
			// The upper half block shows two pixels.
			line = appendColor(line, "\x1b[38;2;", screen.at(x, y))
			line = appendColor(line, "\x1b[48;2;", screen.at(x, y+step))
			line = append(line, "\u2580"...)
		}
		out.Write(append(line, "\x1b[0m\r\n"...))
	}
	return nil
}

func appendColor(line []byte, prefix string, c uint16) []byte {
	line = append(line, prefix...)
	line = strconv.AppendUint(line, uint64(c>>11)*255/31, 10)
	line = append(line, ';')
	line = strconv.AppendUint(line, uint64(c>>5&63)*255/63, 10)
	line = append(line, ';')
	line = strconv.AppendUint(line, uint64(c&31)*255/31, 10)
	return append(line, 'm')
}
