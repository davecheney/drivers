//go:build qemu

// This example runs the REPL in QEMU, on the MPS2 AN385 board.
//
//	tinygo run -target=cortex-m-qemu ./examples/repl
//
// The LED is a register of the board. The board has no display, so the program
// simulates one, and the show command prints it. Exit QEMU with Ctrl-A X.
//
// The I2C bus is on the Shield1 connector. To connect a temperature sensor at
// address 0x48, build an ELF file and run it with these QEMU options:
//
//	-M mps2-an385 -nographic -kernel qemu.elf -device tmp105,address=0x48,bus=i2c
package main

import (
	"machine"
	"runtime/volatile"
	"time"
	"unsafe"

	"tinygo.org/x/drivers/gpio"
	"tinygo.org/x/drivers/i2c"
	"tinygo.org/x/drivers/internal/ascii"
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

// wire is SCL (1) or SDA (2) of the I2C bus, see hw/i2c/arm_sbcon_i2c.c in QEMU.
type wire uint32

var shield1 = (*struct {
	set, clear volatile.Register32
})(unsafe.Pointer(uintptr(0x4002a000)))

func newWire(w wire) wire {
	w.Set(false) // the board starts with a low level
	return w
}

func (w wire) Set(low bool) {
	if low {
		shield1.clear.Set(uint32(w))
	} else {
		shield1.set.Set(uint32(w))
	}
}

func (w wire) Get() (low bool) { return shield1.set.Get()&uint32(w) == 0 }

var (
	sda gpio.OpenDrain = newWire(2)
	scl gpio.OpenDrain = newWire(1)
	bus i2c.Bus        = i2c.NewBitBang(sda, scl, 100_000)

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
			repl.I2C(bus),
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
	line = ascii.AppendUint(line, uint(c>>11)*255/31)
	line = append(line, ';')
	line = ascii.AppendUint(line, uint(c>>5&63)*255/63)
	line = append(line, ';')
	line = ascii.AppendUint(line, uint(c&31)*255/31)
	return append(line, 'm')
}

// panel is an SPI bus with a simulated ST7735. It has the window and the
// inversion, and retains pixels as the program sees them for the current rotation.
type panel struct {
	isData  bool
	invert  bool
	command byte
	args    [4]byte
	n       int // number of data bytes since the command

	x0, x1, y0, y1 int
	x, y           int
	pixels         [160][160]uint16
}

type dataPin struct{ p *panel }

func (d dataPin) Set(active bool) { d.p.isData = active }

func (p *panel) Begin(frequency uint32, mode spi.Mode) error { return nil }

func (p *panel) Read(r []byte) error { return nil }

func (p *panel) Transfer(w, r []byte) error { return p.Write(w) }

func (p *panel) Write(w []byte) error {
	for _, b := range w {
		if p.isData {
			p.data(b)
			continue
		}
		p.command, p.n = b, 0
		switch b {
		case st7735.INVON:
			p.invert = true
		case st7735.INVOFF:
			p.invert = false
		case st7735.RAMWR:
			p.x, p.y = p.x0, p.y0
		}
	}
	return nil
}

func (p *panel) data(b byte) {
	p.args[p.n&3] = b
	p.n++
	switch {
	case p.command == st7735.CASET && p.n == 4:
		p.x0, p.x1 = p.window()
	case p.command == st7735.RASET && p.n == 4:
		p.y0, p.y1 = p.window()
	case p.command == st7735.RAMWR && p.n == 2:
		p.n = 0
		if p.x < len(p.pixels) && p.y < len(p.pixels) {
			p.pixels[p.y][p.x] = uint16(p.args[0])<<8 | uint16(p.args[1])
		}
		if p.x++; p.x > p.x1 {
			p.x = p.x0
			p.y++
		}
	}
}

func (p *panel) window() (start, end int) {
	return int(p.args[0])<<8 | int(p.args[1]), int(p.args[2])<<8 | int(p.args[3])
}

func (p *panel) at(x, y int) uint16 {
	if p.invert {
		return ^p.pixels[y][x]
	}
	return p.pixels[y][x]
}
