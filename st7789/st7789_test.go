package st7789

import (
	"errors"
	"image/color"
	"slices"
	"testing"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/internal/paneltest"
	"tinygo.org/x/drivers/pixel"
	"tinygo.org/x/machine/spi"
)

var red = color.RGBA{R: 255, A: 255}

func start[T Color](t *testing.T, set func(d *DriverOf[T])) (*paneltest.Panel, *DriverOf[T]) {
	t.Helper()
	p := paneltest.New(t, 240, 320)
	d := &DriverOf[T]{Conn: p.Conn(), DC: p.DC(), Reset: p.Reset(), Backlight: p.Backlight()}
	set(d)
	p.Mode = d.Mode
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	if p.Selected() {
		t.Error("CS is active")
	}
	return p, d
}

func TestStart(t *testing.T) {
	positive, negative := &[14]byte{1, 2, 3}, &[14]byte{4, 5, 6}
	setup := func(invert byte, gamma ...byte) []byte {
		log := []byte{SWRESET, SLPOUT, COLMOD, MADCTL, CASET, RASET, RAMWR, FRCTRL2, PORCTRL, invert}
		return append(append(log, gamma...), NORON, DISPON)
	}
	for _, test := range []struct {
		name          string
		set           func(d *Driver)
		w, h          int16
		log           []byte
		madctl, rate  byte
		back, front   byte
		light, resets int
	}{
		{"default", func(d *Driver) {}, 240, 240, setup(INVON), 0, 0x0f, 8, 8, 1, 1},
		{"rotated", func(d *Driver) { d.Height, d.Rotation = 320, drivers.Rotation90 }, 320, 240, setup(INVON), 0x60, 0x0f, 8, 8, 1, 1},
		{"colors", func(d *Driver) { d.Invert, d.SwapRedBlue = true, true }, 240, 240, setup(INVOFF), 0x08, 0x0f, 8, 8, 1, 1},
		{"timing", func(d *Driver) { d.FrameRate, d.VSyncLines = FRAMERATE_111, 253 }, 240, 240, setup(INVON), 0, 1, 127, 126, 1, 1},
		{"gamma", func(d *Driver) { d.PositiveGamma, d.NegativeGamma = positive, negative }, 240, 240, setup(INVON, GMCTRP1, GMCTRN1), 0, 0x0f, 8, 8, 1, 1},
		{"no optional pins", func(d *Driver) { d.Reset, d.Backlight, d.Mode = nil, nil, spi.Mode3 }, 240, 240, setup(INVON), 0, 0x0f, 8, 8, 0, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			p, d := start(t, test.set)
			if w, h := d.Size(); w != test.w || h != test.h {
				t.Errorf("size is %dx%d, want %dx%d", w, h, test.w, test.h)
			}
			if !slices.Equal(p.Log, test.log) {
				t.Errorf("commands are %x, want %x", p.Log, test.log)
			}
			for code, want := range map[byte][]byte{
				COLMOD:  {0x55},
				MADCTL:  {test.madctl},
				FRCTRL2: {test.rate},
				PORCTRL: {test.back, test.front, 0, 0x22, 0x22},
			} {
				if !slices.Equal(p.Args[code], want) {
					t.Errorf("arguments of %x are %x, want %x", code, p.Args[code], want)
				}
			}
			if d.PositiveGamma != nil && (!slices.Equal(p.Args[GMCTRP1], positive[:]) || !slices.Equal(p.Args[GMCTRN1], negative[:])) {
				t.Errorf("gamma is %x and %x", p.Args[GMCTRP1], p.Args[GMCTRN1])
			}
			if p.Light != (test.light == 1) || p.Resets != test.resets {
				t.Errorf("backlight is %t after %d resets", p.Light, p.Resets)
			}
		})
	}
}

func TestDraw(t *testing.T) {
	t.Parallel()
	p, d := start(t, func(d *Driver) { d.RowOffset = 80 })

	p.Selects, p.Writes = 0, 0
	if err := d.FillScreen(red); err != nil {
		t.Error(err)
	}
	p.Check(0, 0, 240, 240, 0xf800)
	if p.Selects != 1 || p.Writes != 6+240 {
		t.Errorf("FillScreen used %d transactions and %d writes", p.Selects, p.Writes)
	}
	p.Clear()
	d.FillRectangle(10, 20, 30, 7, red)
	p.Check(10, 20, 30, 7, 0xf800)
	p.Clear()
	d.DrawFastHLine(9, 5, 3, red)
	p.Check(5, 3, 5, 1, 0xf800)
	p.Clear()
	d.DrawFastVLine(3, 9, 5, red)
	p.Check(3, 5, 1, 5, 0xf800)

	p.Clear()
	image := pixel.NewImage[pixel.RGB565BE](3, 2)
	image.FillSolidColor(pixel.NewColor[pixel.RGB565BE](0, 255, 0))
	if err := d.DrawBitmap(4, 5, image); err != nil {
		t.Error(err)
	}
	p.Check(4, 5, 3, 2, 0x07e0)

	p.Clear()
	buffer := make([]color.RGBA, 240*3)
	for i := range buffer {
		buffer[i] = color.RGBA{B: 255, A: 255}
	}
	if err := d.FillRectangleWithBuffer(0, 9, 240, 3, buffer); err != nil {
		t.Error(err)
	}
	p.Check(0, 9, 240, 3, 0x001f)
	if err := d.FillRectangleWithBuffer(0, 9, 240, 2, buffer); err != errBufferSize {
		t.Error(err)
	}

	// Rotation90 and Rotation180 use the offset.
	p.Clear()
	d.SetRotation(drivers.Rotation90)
	d.SetPixel(239, 1, red)
	p.Check(1, 319, 1, 1, 0xf800)
	p.Clear()
	d.SetRotation(drivers.Rotation180)
	d.SetPixel(1, 2, red)
	p.Check(1, 82, 1, 1, 0xf800)

	n := len(p.Log)
	for _, r := range [][4]int16{{-1, 0, 1, 1}, {0, -1, 1, 1}, {0, 0, 0, 1}, {0, 0, 241, 1}, {0, 0, 1, 241}, {32767, 0, 1, 1}, {1, 0, 32767, 1}} {
		if err := d.FillRectangle(r[0], r[1], r[2], r[3], red); err != errOutOfBounds {
			t.Errorf("%v: error is %v", r, err)
		}
	}
	d.SetPixel(240, 0, red)
	if len(p.Log) != n {
		t.Error("a rectangle outside the display sends commands")
	}

	p.Err = errors.New("bus")
	for name, err := range map[string]error{
		"FillScreen": d.FillScreen(red),
		"Start":      d.Start(),
		"Sync":       d.Sync(),
		"SetScroll":  d.SetScroll(1),
	} {
		if err != p.Err {
			t.Errorf("%s: error is %v", name, err)
		}
	}
}

func TestRGB444(t *testing.T) {
	t.Parallel()
	p, d := start(t, func(d *DriverOf[pixel.RGB444BE]) {})
	if p.Args[COLMOD][0] != 0x53 {
		t.Errorf("COLMOD is %x", p.Args[COLMOD])
	}
	d.FillScreen(red)
	p.Check(0, 0, 240, 240, 0xf00)
}

func TestScroll(t *testing.T) {
	t.Parallel()
	p, d := start(t, func(d *Driver) { d.RowOffset = 80 })
	for _, test := range []struct {
		rotation     drivers.Rotation
		area, scroll []byte
	}{
		{drivers.Rotation0, []byte{0, 10, 0, 210, 0, 100}, []byte{0, 5}},
		{drivers.Rotation90, []byte{0, 90, 0, 210, 0, 20}, []byte{0, 85}},
		{drivers.Rotation180, []byte{0, 20, 0, 210, 0, 90}, []byte{0, 234}},
		{drivers.Rotation270, []byte{0, 90, 0, 210, 0, 20}, []byte{1, 58}},
	} {
		d.SetRotation(test.rotation)
		d.SetScrollArea(10, 20)
		d.SetScroll(5)
		if !slices.Equal(p.Args[VSCRDEF], test.area) || !slices.Equal(p.Args[VSCRSADD], test.scroll) {
			t.Errorf("rotation %d: %v and %v, want %v and %v", test.rotation, p.Args[VSCRDEF], p.Args[VSCRSADD], test.area, test.scroll)
		}
	}
}

func TestSync(t *testing.T) {
	t.Parallel()
	p, d := start(t, func(d *Driver) {})
	if low, high := d.GetLowestScanLine(), d.GetHighestScanLine(); low != 5 || high != 164 {
		t.Errorf("scan lines are from %d to %d", low, high)
	}
	for _, test := range []struct {
		line uint16
		scan []uint16
		want error
	}{
		{0, []uint16{0, 0, 0, 5, 80, 164, 0, 7}, nil},
		{0, []uint16{0, 100, 164, 0, 7}, nil},
		{100, []uint16{0, 160, 164, 0, 5, 99, 100, 7}, nil},
		{100, []uint16{0, 103, 7}, nil},
		{0, []uint16{0}, errScanLine},      // no SDI wire
		{0, []uint16{0xffff}, errScanLine}, // no display
		{100, []uint16{0xffff}, errScanLine},
	} {
		p.Scan = test.scan
		if err := d.SyncToScanLine(test.line); err != test.want {
			t.Errorf("line %d, %v: error is %v, want %v", test.line, test.scan, err, test.want)
		}
		if test.want == nil && !slices.Equal(p.Scan, []uint16{7}) {
			t.Errorf("line %d, %v: scan lines %v remain", test.line, test.scan, p.Scan)
		}
	}
}
