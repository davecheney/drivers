package st7735

import (
	"errors"
	"image/color"
	"testing"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/pixel"
	"tinygo.org/x/drivers/spi"
)

// panel is a simulated ST7735 on a simulated bus.
type panel struct {
	t       *testing.T
	cs, dc  bool
	light   bool
	resets  int
	err     error
	writes  int // number of transfers
	selects int // number of transactions

	command byte
	data    []byte // since the last command
	log     []byte // all commands
	args    map[byte][]byte
	x0, x1  int
	y0, y1  int
	next    int // next pixel in the window
	memory  [162][162]uint16
}

func (p *panel) Begin(frequency uint32, mode spi.Mode) error {
	if frequency != 8e6 || mode != spi.Mode0 {
		p.t.Errorf("Begin(%d, %d)", frequency, mode)
	}
	if p.cs {
		p.t.Error("Begin while CS is active")
	}
	return p.err
}

func (p *panel) Read(r []byte) error        { p.t.Error("Read"); return nil }
func (p *panel) Transfer(w, r []byte) error { p.t.Error("Transfer"); return nil }

func (p *panel) Write(w []byte) error {
	if !p.cs {
		p.t.Error("Write while CS is inactive")
	}
	p.writes++
	for _, b := range w {
		if !p.dc {
			p.command, p.data, p.next = b, nil, 0
			p.log = append(p.log, b)
			p.args[b] = nil
			continue
		}
		p.data = append(p.data, b)
		switch {
		case p.command == RAMWR && p.args[COLMOD][0] == 5:
			if len(p.data) == 2 {
				p.pixel(uint16(p.data[0])<<8 | uint16(p.data[1]))
				p.data = p.data[:0]
			}
		case p.command == RAMWR:
			if len(p.data) == 3 {
				p.pixel(uint16(p.data[0])<<4 | uint16(p.data[1])>>4)
				p.pixel(uint16(p.data[1]&15)<<8 | uint16(p.data[2]))
				p.data = p.data[:0]
			}
		default:
			p.args[p.command] = append(p.args[p.command], b)
		}
		if len(p.data) == 4 && p.command == CASET {
			p.x0, p.x1 = int(p.data[0])<<8|int(p.data[1]), int(p.data[2])<<8|int(p.data[3])
		}
		if len(p.data) == 4 && p.command == RASET {
			p.y0, p.y1 = int(p.data[0])<<8|int(p.data[1]), int(p.data[2])<<8|int(p.data[3])
		}
	}
	return nil
}

func (p *panel) pixel(c uint16) {
	w := p.x1 - p.x0 + 1
	x, y := p.x0+p.next%w, p.y0+p.next/w
	p.next++
	if y > p.y1 || x >= 162 || y >= 162 {
		if p.args[COLMOD][0] == 5 {
			p.t.Fatalf("pixel %d is outside the window", p.next)
		}
		return // padding of RGB444BE
	}
	p.memory[y][x] = c
}

type pin func(bool)

func (p pin) Set(active bool) { p(active) }

func newPanel[T Color](t *testing.T) (*panel, *DeviceOf[T]) {
	p := &panel{t: t, args: map[byte][]byte{}}
	return p, &DeviceOf[T]{
		Conn: spi.Conn{Bus: p, Frequency: 8e6, CS: pin(func(b bool) {
			p.cs = b
			if b {
				p.selects++
			}
		})},
		DC: pin(func(b bool) { p.dc = b }),
		Reset: pin(func(b bool) {
			if b {
				p.resets++
			}
		}),
		Backlight: pin(func(b bool) {
			p.light = b
			if b && (len(p.log) == 0 || p.log[len(p.log)-1] != MADCTL) {
				t.Error("backlight is on before the end of the setup")
			}
		}),
	}
}

// check compares the memory with a rectangle of color c on a black background.
func (p *panel) check(x, y, w, h int, c uint16) {
	p.t.Helper()
	for i := range p.memory {
		for j, got := range p.memory[i] {
			want := uint16(0)
			if j >= x && j < x+w && i >= y && i < y+h {
				want = c
			}
			if got != want {
				p.t.Fatalf("pixel %d,%d is %04x, want %04x", j, i, got, want)
			}
		}
	}
}

var red = color.RGBA{R: 255, A: 255}

func TestStart(t *testing.T) {
	for _, test := range []struct {
		name           string
		set            func(d *Device)
		w, h           int16
		invert, madctl byte
	}{
		{"default", func(d *Device) {}, 128, 160, INVOFF, 0xc0},
		{"mini", func(d *Device) { d.Model = MINI80x160 }, 80, 160, INVON, 0xc8},
		{"size", func(d *Device) { d.Width, d.Height = 100, 90 }, 100, 90, INVOFF, 0xc0},
		{"rotated", func(d *Device) { d.Rotation = drivers.Rotation90 }, 160, 128, INVOFF, 0xa0},
		{"reversed", func(d *Device) { d.Invert, d.SwapRedBlue = true, true }, 128, 160, INVON, 0xc8},
		{"no optional pins", func(d *Device) { d.Reset, d.Backlight = nil, nil }, 128, 160, INVOFF, 0xc0},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			p, d := newPanel[pixel.RGB565BE](t)
			test.set(d)
			if err := d.Start(); err != nil {
				t.Fatal(err)
			}
			if w, h := d.Size(); w != test.w || h != test.h {
				t.Errorf("size is %dx%d, want %dx%d", w, h, test.w, test.h)
			}
			want := []byte{SWRESET, SLPOUT, FRMCTR1, FRMCTR2, FRMCTR3, INVCTR, PWCTR1, PWCTR2, PWCTR3, PWCTR4, PWCTR5,
				VMCTR1, COLMOD, test.invert, GMCTRP1, GMCTRN1, NORON, DISPON, MADCTL}
			if string(p.log) != string(want) {
				t.Errorf("commands are %x, want %x", p.log, want)
			}
			if got := p.args[MADCTL][0]; got != test.madctl {
				t.Errorf("MADCTL is %x, want %x", got, test.madctl)
			}
			if len(p.args[GMCTRP1]) != 16 || len(p.args[GMCTRN1]) != 16 || p.args[COLMOD][0] != 5 {
				t.Errorf("arguments are %x", p.args)
			}
			if optional := d.Reset != nil; p.light != optional || (p.resets == 1) != optional {
				t.Errorf("backlight is %t after %d resets", p.light, p.resets)
			}
			if p.cs {
				t.Error("CS is active")
			}
		})
	}
}

func TestDraw(t *testing.T) {
	t.Parallel()
	p, d := newPanel[pixel.RGB565BE](t)
	d.ColumnOffset, d.RowOffset = 2, 1
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	clear := func() { p.memory = [162][162]uint16{} }

	p.selects, p.writes = 0, 0
	if err := d.FillScreen(red); err != nil {
		t.Error(err)
	}
	p.check(2, 1, 128, 160, 0xf800)
	if p.selects != 1 || p.writes != 6+128 {
		t.Errorf("FillScreen used %d transactions and %d writes", p.selects, p.writes)
	}
	clear()
	d.FillRectangle(10, 20, 30, 7, red)
	p.check(12, 21, 30, 7, 0xf800)
	clear()
	d.SetPixel(127, 159, red)
	p.check(129, 160, 1, 1, 0xf800)
	clear()
	d.DrawFastHLine(9, 5, 3, red)
	p.check(7, 4, 5, 1, 0xf800)
	clear()
	d.DrawFastVLine(3, 9, 5, red)
	p.check(5, 6, 1, 5, 0xf800)

	clear()
	image := pixel.NewImage[pixel.RGB565BE](3, 2)
	image.FillSolidColor(pixel.NewColor[pixel.RGB565BE](0, 255, 0))
	if err := d.DrawBitmap(4, 5, image); err != nil {
		t.Error(err)
	}
	p.check(6, 6, 3, 2, 0x07e0)

	clear()
	buffer := make([]color.RGBA, 128*3)
	for i := range buffer {
		buffer[i] = color.RGBA{B: 255, A: 255}
	}
	if err := d.FillRectangleWithBuffer(0, 9, 128, 3, buffer); err != nil {
		t.Error(err)
	}
	p.check(2, 10, 128, 3, 0x001f)
	if err := d.FillRectangleWithBuffer(0, 9, 128, 2, buffer); err != errBufferSize {
		t.Error(err)
	}

	clear()
	d.SetRotation(drivers.Rotation90)
	d.FillRectangle(159, 127, 1, 1, red)
	p.check(160, 129, 1, 1, 0xf800)

	clear()
	n := len(p.log)
	for _, r := range [][4]int16{{-1, 0, 1, 1}, {0, -1, 1, 1}, {0, 0, 0, 1}, {0, 0, 1, 0}, {0, 0, 161, 1}, {0, 0, 1, 129}, {32767, 0, 1, 1}, {1, 0, 32767, 1}} {
		if err := d.FillRectangle(r[0], r[1], r[2], r[3], red); err != errOutOfBounds {
			t.Errorf("%v: error is %v", r, err)
		}
	}
	d.SetPixel(160, 0, red)
	if len(p.log) != n {
		t.Error("a rectangle outside the display sends commands")
	}

	p.err = errors.New("bus")
	if err := d.FillScreen(red); err != p.err {
		t.Errorf("error is %v", err)
	}
	if err := d.Start(); err != p.err {
		t.Errorf("error is %v", err)
	}
}

func TestRGB444(t *testing.T) {
	t.Parallel()
	p, d := newPanel[pixel.RGB444BE](t)
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	if p.args[COLMOD][0] != 3 {
		t.Errorf("COLMOD is %x", p.args[COLMOD])
	}
	d.FillScreen(red)
	p.check(0, 0, 128, 160, 0xf00)
}
