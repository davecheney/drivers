package ssd1306

import (
	"errors"
	"image/color"
	"testing"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/pixel"
	"tinygo.org/x/drivers/spi"
)

var (
	black = color.RGBA{A: 255}
	white = color.RGBA{R: 255, G: 255, B: 255, A: 255}
)

// controller simulates an SSD1306 or an SH1106.
type controller struct {
	t       *testing.T
	err     error // result of each transfer
	cs, dc  bool
	log     []byte // all commands
	pending []byte // an incomplete command

	settings       map[byte][]byte
	on             bool
	remap, scanDec bool
	c0, c1, p0, p1 int
	col, page      int
	memory         [8][132]byte
	sh1106         bool
}

func newController(t *testing.T) *controller {
	c := &controller{t: t, settings: map[byte][]byte{}, c1: 127, p1: 7}
	for p := range c.memory {
		for i := range c.memory[p] {
			c.memory[p][i] = 0xA5 // the contents are random after power-on
		}
	}
	return c
}

func (c *controller) command(b byte) {
	c.log = append(c.log, b)
	c.pending = append(c.pending, b)
	code, args := c.pending[0], c.pending[1:]
	want := 0
	switch code {
	case SETCONTRAST, SETDISPLAYOFFSET, SETCOMPINS, SETVCOMDETECT, SETDISPLAYCLOCKDIV, SETPRECHARGE, SETMULTIPLEX, MEMORYMODE, CHARGEPUMP, setPump:
		want = 1
	case COLUMNADDR, PAGEADDR:
		want = 2
	}
	if len(args) < want {
		return
	}
	c.pending = nil
	c.settings[code] = args
	if c.sh1106 {
		switch {
		case code < 0x10:
			c.col = c.col&^15 | int(code)
		case code < 0x20:
			c.col = c.col&15 | int(code&15)<<4
		case code >= 0xB0 && code < 0xB8:
			c.page = int(code & 7)
		case code == CHARGEPUMP, code == MEMORYMODE, code == COLUMNADDR, code == PAGEADDR:
			c.t.Errorf("the SH1106 does not have command %#x", code)
		}
	}
	switch code {
	case DISPLAYON:
		c.on = true
	case DISPLAYOFF:
		c.on = false
	case SEGREMAP, SEGREMAP | 1:
		c.remap = code&1 != 0
	case COMSCANINC, COMSCANDEC:
		c.scanDec = code == COMSCANDEC
	case COLUMNADDR:
		c.c0, c.c1 = int(args[0]), int(args[1])
		c.col = c.c0
	case PAGEADDR:
		c.p0, c.p1 = int(args[0]), int(args[1])
		c.page = c.p0
	}
}

func (c *controller) data(b byte) {
	c.memory[c.page][c.col] = b
	if c.sh1106 {
		c.col = min(c.col+1, 131)
		return
	}
	if c.col++; c.col > c.c1 {
		c.col = c.c0
		if c.page++; c.page > c.p1 {
			c.page = c.p0
		}
	}
}

// lit returns whether a person sees the pixel on. The panel is wired for Rotation0.
func (c *controller) lit(d *Driver, x, y int16) bool {
	last := int(d.columns()) - 1
	segment, com := last-int(x+d.ColumnOffset), int(d.Height-1-y)
	column, row := segment, com
	if c.remap {
		column = last - segment
	}
	if c.scanDec {
		row = int(d.Height) - 1 - com
	}
	return c.on && c.memory[row/8][column]>>(row%8)&1 != 0
}

type i2cBus struct{ *controller }

func (b i2cBus) Transfer(address uint8, prefix, w, r []byte) error {
	if b.err != nil {
		return b.err
	}
	if address != Address || len(prefix) != 1 || len(w) == 0 || len(r) != 0 {
		b.t.Errorf("incorrect transfer: %#x, % x, %d, %d", address, prefix, len(w), len(r))
		return nil
	}
	for _, c := range w {
		switch prefix[0] {
		case 0x00:
			b.command(c)
		case 0x40:
			b.controller.data(c)
		default:
			b.t.Errorf("control byte is %#x", prefix[0])
		}
	}
	return nil
}

type spiBus struct{ *controller }

func (b spiBus) Begin(frequency uint32, mode spi.Mode) error {
	if mode != spi.Mode0 {
		b.t.Errorf("mode is %d", mode)
	}
	return b.err
}

func (b spiBus) Read(r []byte) error { return errors.New("the display cannot send") }

func (b spiBus) Transfer(w, r []byte) error { return errors.New("the display cannot send") }

func (b spiBus) Write(w []byte) error {
	if !b.cs {
		b.t.Error("transfer without CS")
	}
	for _, c := range w {
		if b.dc {
			b.controller.data(c)
		} else {
			b.command(c)
		}
	}
	return nil
}

type pin struct{ level *bool }

func (p pin) Set(active bool) { *p.level = active }

var connections = map[string]func(c *controller) Conn{
	"I2C": func(c *controller) Conn { return &I2C{Bus: i2cBus{c}, Address: Address} },
	"SPI": func(c *controller) Conn {
		return &SPI{Conn: spi.Conn{Bus: spiBus{c}, CS: pin{&c.cs}}, DC: pin{&c.dc}}
	},
}

func check(t *testing.T, c *controller, d *Driver, want func(x, y int16) bool) {
	t.Helper()
	w, h := d.Size()
	for y := int16(0); y < h; y++ {
		for x := int16(0); x < w; x++ {
			if got := c.lit(d, x, y); got != want(x, y) {
				t.Fatalf("pixel %d,%d is %v", x, y, got)
			}
		}
	}
}

func TestDisplay(t *testing.T) {
	image := func(x, y int16) bool { return x == 0 && y == 0 || x == 2 && y > 5 || (x*7+y*3)%11 == 0 }
	for name, connect := range connections {
		for _, size := range [][4]int16{{0, 0, 0}, {128, 32, 0}, {96, 16, 0}, {64, 48, 32}, {72, 40, 28}, {72, 40, 3}, {128, 64, 2, 1}, {128, 64, 4, 1}, {72, 40, 30, 1}} {
			for _, rotation := range []drivers.Rotation{drivers.Rotation0, drivers.Rotation180} {
				c := newController(t)
				c.sh1106 = size[3] != 0
				d := &Driver{Conn: connect(c), Width: size[0], Height: size[1], ColumnOffset: size[2], Rotation: rotation, SH1106: c.sh1106}
				d.Buffer = make([]byte, int(size[0])*int(size[1])/8)
				if size[0] == 0 {
					d.Buffer = make([]byte, 128*64/8)
				}
				t.Run(name, func(t *testing.T) {
					if err := d.Start(); err != nil {
						t.Fatal(err)
					}
					check(t, c, d, func(x, y int16) bool { return false })
					if !c.on || c.cs || len(c.pending) != 0 {
						t.Errorf("on is %v, CS is %v, pending is % x", c.on, c.cs, c.pending)
					}
					w, h := d.Size()
					for y := int16(-1); y <= h; y++ {
						for x := int16(-1); x <= w; x++ {
							if image(x, y) {
								d.SetPixel(x, y, white)
							}
						}
					}
					// Each frame must start at the same position.
					for range 3 {
						if err := d.Display(); err != nil {
							t.Fatal(err)
						}
					}
					check(t, c, d, func(x, y int16) bool {
						if rotation == drivers.Rotation180 {
							x, y = w-1-x, h-1-y
						}
						return image(x, y)
					})
				})
			}
		}
	}
}

func TestErrors(t *testing.T) {
	for name, connect := range connections {
		c := newController(t)
		d := &Driver{Conn: connect(c), Buffer: make([]byte, 128*64/8)}
		if err := d.Start(); err != nil {
			t.Fatal(err)
		}
		if err := d.SetRotation(drivers.Rotation90); err != errRotation || d.Rotation != drivers.Rotation0 {
			t.Errorf("%s: rotation 90: %v", name, err)
		}
		if err := d.Command(SETCONTRAST, make([]byte, 26)); err != errCommand {
			t.Errorf("%s: long command: %v", name, err)
		}
		c.err = errors.New("failed")
		if err := d.Display(); err != c.err {
			t.Errorf("%s: Display returned %v", name, err)
		}
		if err := d.Start(); err != c.err {
			t.Errorf("%s: Start returned %v", name, err)
		}
	}
	for _, size := range [][3]int16{{129, 64, 0}, {128, 65, 0}, {128, 20, 0}, {128, 8, 0}, {-1, 64, 0}, {72, 40, 57}, {72, 40, -1}} {
		d := &Driver{Conn: connections["I2C"](newController(t)), Width: size[0], Height: size[1], ColumnOffset: size[2]}
		if err := d.Start(); err != errSize {
			t.Errorf("%v: %v", size, err)
		}
	}
	d := &Driver{Conn: connections["I2C"](newController(t)), Buffer: make([]byte, 128*64/8-1)}
	if err := d.Start(); err != errBufferSize {
		t.Errorf("short buffer: %v", err)
	}
}

func TestDraw(t *testing.T) {
	c := newController(t)
	d := &Driver{Conn: connections["I2C"](c), Buffer: make([]byte, 128*64/8)}
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	if err := d.FillRectangle(0, 0, 128, 64, white); err != nil {
		t.Fatal(err)
	}
	// A black line that ends in the last corner must not clear the display.
	if err := d.FillRectangle(100, 63, 28, 1, black); err != nil {
		t.Fatal(err)
	}
	d.Display()
	check(t, c, d, func(x, y int16) bool { return x < 100 || y != 63 })

	for _, r := range [][4]int16{{-1, 0, 1, 1}, {0, 0, 0, 1}, {127, 0, 2, 1}, {0, 63, 1, 2}, {1, 1, 32767, 32767}} {
		if err := d.FillRectangle(r[0], r[1], r[2], r[3], white); err != errOutOfBounds {
			t.Errorf("%v: %v", r, err)
		}
	}

	bitmap := pixel.NewImage[pixel.Monochrome](3, 2)
	bitmap.Set(1, 1, pixel.NewMonochrome(255, 255, 255))
	if err := d.DrawBitmap(10, 20, bitmap); err != nil {
		t.Fatal(err)
	}
	d.Display()
	check(t, c, d, func(x, y int16) bool {
		if x >= 10 && x < 13 && y >= 20 && y < 22 {
			return x == 11 && y == 21
		}
		return x < 100 || y != 63
	})
	if err := d.SetBuffer(make([]byte, 3)); err != errBufferSize {
		t.Errorf("SetBuffer returned %v", err)
	}
}
