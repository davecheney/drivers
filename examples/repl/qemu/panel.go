package main

import (
	"tinygo.org/x/drivers/spi"
	"tinygo.org/x/drivers/st7735"
)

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
