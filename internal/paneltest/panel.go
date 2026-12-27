// Package paneltest simulates a display controller with MIPI DCS commands on an SPI bus.
package paneltest

import (
	"testing"

	"tinygo.org/x/drivers/gpio"
	"tinygo.org/x/drivers/spi"
)

const (
	caset  = 0x2A
	raset  = 0x2B
	ramwr  = 0x2C
	madctl = 0x36
	colmod = 0x3A
)

// Panel is the simulated controller. It implements spi.Bus.
type Panel struct {
	Mode spi.Mode // expected mode
	Err  error    // result of Begin
	Scan []uint16 // results of the scan line command, the last one repeats

	Light   bool // the backlight is on
	Resets  int
	Writes  int // number of transfers
	Selects int // number of transactions

	Log  []byte          // all commands
	Args map[byte][]byte // the last arguments of each command

	t             *testing.T
	cs, dc        bool
	command       byte
	data          []byte // since the last command
	x0, x1        int
	y0, y1        int
	next          int // next pixel in the window
	width, height int
	memory        []uint16
}

// New returns a panel with a memory of width by height pixels.
func New(t *testing.T, width, height int) *Panel {
	return &Panel{t: t, Args: map[byte][]byte{}, width: width, height: height, memory: make([]uint16, width*height)}
}

type pin func(bool)

func (p pin) Set(active bool) { p(active) }

// Conn returns a connection to the panel.
func (p *Panel) Conn() spi.Conn {
	return spi.Conn{Bus: p, Frequency: 8e6, CS: pin(func(active bool) {
		p.cs = active
		if active {
			p.Selects++
		}
	})}
}

// DC returns the pin that selects data.
func (p *Panel) DC() gpio.Output {
	return pin(func(active bool) { p.dc = active })
}

// Reset returns the reset pin.
func (p *Panel) Reset() gpio.Output {
	return pin(func(active bool) {
		if active {
			p.Resets++
		}
	})
}

// Backlight returns the backlight pin.
func (p *Panel) Backlight() gpio.Output {
	return pin(func(active bool) { p.Light = active })
}

// Selected reports whether CS is active.
func (p *Panel) Selected() bool { return p.cs }

// Clear sets the memory to black.
func (p *Panel) Clear() { clear(p.memory) }

// Check compares the memory with a rectangle of color c on a black background.
func (p *Panel) Check(x, y, w, h int, c uint16) {
	p.t.Helper()
	for i, got := range p.memory {
		px, py, want := i%p.width, i/p.width, uint16(0)
		if px >= x && px < x+w && py >= y && py < y+h {
			want = c
		}
		if got != want {
			p.t.Fatalf("pixel %d,%d is %04x, want %04x", px, py, got, want)
		}
	}
}

func (p *Panel) Begin(frequency uint32, mode spi.Mode) error {
	if frequency != 8e6 || mode != p.Mode {
		p.t.Errorf("Begin(%d, %d)", frequency, mode)
	}
	if p.cs {
		p.t.Error("Begin while CS is active")
	}
	return p.Err
}

func (p *Panel) Read(r []byte) error {
	p.t.Error("Read is not simulated")
	return nil
}

// Transfer returns the scan line.
func (p *Panel) Transfer(w, r []byte) error {
	if !p.cs || !p.dc || p.command != 0x45 || len(r) != 2 {
		p.t.Errorf("Transfer of %d bytes after command %02x", len(r), p.command)
		return nil
	}
	if len(p.Scan) > 0 {
		r[0], r[1] = byte(p.Scan[0]>>8), byte(p.Scan[0])
		if len(p.Scan) > 1 {
			p.Scan = p.Scan[1:]
		}
	}
	return nil
}

func (p *Panel) Write(w []byte) error {
	if !p.cs {
		p.t.Error("Write while CS is inactive")
	}
	p.Writes++
	for _, b := range w {
		if !p.dc {
			p.command, p.data, p.next = b, nil, 0
			p.Log = append(p.Log, b)
			p.Args[b] = nil
			continue
		}
		p.data = append(p.data, b)
		if p.command == ramwr {
			p.pixels()
			continue
		}
		p.Args[p.command] = append(p.Args[p.command], b)
		if len(p.data) == 4 {
			start, end := int(p.data[0])<<8|int(p.data[1]), int(p.data[2])<<8|int(p.data[3])
			switch p.command {
			case caset:
				p.x0, p.x1 = start, end
			case raset:
				p.y0, p.y1 = start, end
			}
		}
	}
	return nil
}

func (p *Panel) pixels() {
	d := p.data
	switch p.Args[colmod][0] & 7 {
	case 5: // 16 bits
		if len(d) < 2 {
			return
		}
		p.pixel(uint16(d[0])<<8|uint16(d[1]), false)
	case 3: // 12 bits
		if len(d) < 3 {
			return
		}
		p.pixel(uint16(d[0])<<4|uint16(d[1])>>4, false)
		p.pixel(uint16(d[1]&15)<<8|uint16(d[2]), true)
	}
	p.data = d[:0]
}

func (p *Panel) pixel(c uint16, padding bool) {
	w := p.x1 - p.x0 + 1
	x, y := p.x0+p.next%w, p.y0+p.next/w
	width, height := p.width, p.height
	exchange := p.Args[madctl] != nil && p.Args[madctl][0]&0x20 != 0 // MV
	if exchange {
		width, height = height, width
	}
	p.next++
	if y > p.y1 && padding {
		return
	}
	if y > p.y1 || x >= width || y >= height {
		p.t.Fatalf("pixel %d is outside the window or the memory", p.next)
	}
	if exchange {
		x, y = y, x
	}
	p.memory[y*p.width+x] = c
}
