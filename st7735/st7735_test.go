package st7735

import (
	"errors"
	"image/color"
	"testing"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/internal/paneltest"
	"tinygo.org/x/drivers/pixel"
)

func newPanel[T Color](t *testing.T) (*paneltest.Panel, *DriverOf[T]) {
	p := paneltest.New(t, 162, 162)
	return p, &DriverOf[T]{Conn: p.Conn(), DC: p.DC(), Reset: p.Reset(), Backlight: p.Backlight()}
}

var red = color.RGBA{R: 255, A: 255}

func TestStart(t *testing.T) {
	for _, test := range []struct {
		name           string
		set            func(d *Driver)
		w, h           int16
		invert, madctl byte
	}{
		{"default", func(d *Driver) {}, 128, 160, INVOFF, 0xc0},
		{"mini", func(d *Driver) { d.Model = MINI80x160 }, 80, 160, INVON, 0xc8},
		{"size", func(d *Driver) { d.Width, d.Height = 100, 90 }, 100, 90, INVOFF, 0xc0},
		{"rotated", func(d *Driver) { d.Rotation = drivers.Rotation90 }, 160, 128, INVOFF, 0xa0},
		{"reversed", func(d *Driver) { d.Invert, d.SwapRedBlue = true, true }, 128, 160, INVON, 0xc8},
		{"no optional pins", func(d *Driver) { d.Reset, d.Backlight = nil, nil }, 128, 160, INVOFF, 0xc0},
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
			if string(p.Log) != string(want) {
				t.Errorf("commands are %x, want %x", p.Log, want)
			}
			if got := p.Args[MADCTL][0]; got != test.madctl {
				t.Errorf("MADCTL is %x, want %x", got, test.madctl)
			}
			if len(p.Args[GMCTRP1]) != 16 || len(p.Args[GMCTRN1]) != 16 || p.Args[COLMOD][0] != 5 {
				t.Errorf("arguments are %x", p.Args)
			}
			if optional := d.Reset != nil; p.Light != optional || (p.Resets == 1) != optional {
				t.Errorf("backlight is %t after %d resets", p.Light, p.Resets)
			}
			if p.Selected() {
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
	p.Selects, p.Writes = 0, 0
	if err := d.FillScreen(red); err != nil {
		t.Error(err)
	}
	p.Check(2, 1, 128, 160, 0xf800)
	if p.Selects != 1 || p.Writes != 6+128 {
		t.Errorf("FillScreen used %d transactions and %d writes", p.Selects, p.Writes)
	}
	p.Clear()
	d.FillRectangle(10, 20, 30, 7, red)
	p.Check(12, 21, 30, 7, 0xf800)
	p.Clear()
	d.SetPixel(127, 159, red)
	p.Check(129, 160, 1, 1, 0xf800)
	p.Clear()
	d.DrawFastHLine(9, 5, 3, red)
	p.Check(7, 4, 5, 1, 0xf800)
	p.Clear()
	d.DrawFastVLine(3, 9, 5, red)
	p.Check(5, 6, 1, 5, 0xf800)

	p.Clear()
	image := pixel.NewImage[pixel.RGB565BE](3, 2)
	image.FillSolidColor(pixel.NewColor[pixel.RGB565BE](0, 255, 0))
	if err := d.DrawBitmap(4, 5, image); err != nil {
		t.Error(err)
	}
	p.Check(6, 6, 3, 2, 0x07e0)

	p.Clear()
	buffer := make([]color.RGBA, 128*3)
	for i := range buffer {
		buffer[i] = color.RGBA{B: 255, A: 255}
	}
	if err := d.FillRectangleWithBuffer(0, 9, 128, 3, buffer); err != nil {
		t.Error(err)
	}
	p.Check(2, 10, 128, 3, 0x001f)
	if err := d.FillRectangleWithBuffer(0, 9, 128, 2, buffer); err != errBufferSize {
		t.Error(err)
	}

	p.Clear()
	d.SetRotation(drivers.Rotation90)
	d.FillRectangle(159, 127, 1, 1, red)
	p.Check(129, 160, 1, 1, 0xf800) // the memory is not rotated

	p.Clear()
	n := len(p.Log)
	for _, r := range [][4]int16{{-1, 0, 1, 1}, {0, -1, 1, 1}, {0, 0, 0, 1}, {0, 0, 1, 0}, {0, 0, 161, 1}, {0, 0, 1, 129}, {32767, 0, 1, 1}, {1, 0, 32767, 1}} {
		if err := d.FillRectangle(r[0], r[1], r[2], r[3], red); err != errOutOfBounds {
			t.Errorf("%v: error is %v", r, err)
		}
	}
	d.SetPixel(160, 0, red)
	if len(p.Log) != n {
		t.Error("a rectangle outside the display sends commands")
	}

	p.Err = errors.New("bus")
	if err := d.FillScreen(red); err != p.Err {
		t.Errorf("error is %v", err)
	}
	if err := d.Start(); err != p.Err {
		t.Errorf("error is %v", err)
	}
}

func TestRGB444(t *testing.T) {
	t.Parallel()
	p, d := newPanel[pixel.RGB444BE](t)
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	if p.Args[COLMOD][0] != 3 {
		t.Errorf("COLMOD is %x", p.Args[COLMOD])
	}
	d.FillScreen(red)
	p.Check(0, 0, 128, 160, 0xf00)
}
