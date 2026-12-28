// Package st7735 implements a driver for ST7735 TFT displays, which are available in various sizes.
//
// Datasheet: https://www.crystalfontz.com/controllers/Sitronix/ST7735R/319/
package st7735 // import "tinygo.org/x/drivers/st7735"

import (
	"errors"
	"image/color"
	"time"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/pixel"
	"tinygo.org/x/drivers/spi"
)

// Model is the type of panel.
type Model uint8

const (
	GREENTAB   Model = iota // 128x160
	MINI80x160              // 80x160, inverted colors in BGR order
)

// Color is a pixel format that the display supports.
type Color interface {
	pixel.RGB444BE | pixel.RGB565BE

	pixel.BaseColor
}

var (
	errOutOfBounds = errors.New("st7735: rectangle is outside the display area")
	errBufferSize  = errors.New("st7735: buffer length does not match the rectangle size")
)

// output is a configured pin. Set makes its signal active or inactive.
type output = interface {
	Set(active bool)
}

// Driver operates a display with 16 bits per pixel.
type Driver = DriverOf[pixel.RGB565BE]

// DriverOf operates a display with a selectable pixel format.
// Set the exported fields before Start and do not change them after it.
type DriverOf[T Color] struct {
	Conn      spi.Conn // the maximum write frequency is 15 MHz
	DC        output   // active for data, inactive for commands
	Reset     output   // optional
	Backlight output   // optional

	Model         Model
	Width, Height int16 // the default is the size of the model
	ColumnOffset  int16 // position of the panel in the display memory
	RowOffset     int16
	Rotation      drivers.Rotation // SetRotation changes it after Start

	// Some panels differ from their model. These fields reverse its default.
	Invert      bool
	SwapRedBlue bool

	code   [1]byte
	buf    [4]byte
	pixels pixel.Image[T] // one line
}

// Each entry is a command, a delay in units of 10 ms, the data length and the data.
var (
	powerSetup = []byte{
		SWRESET, 15, 0,
		SLPOUT, 50, 0,
		FRMCTR1, 0, 3, 0x01, 0x2C, 0x2D,
		FRMCTR2, 0, 3, 0x01, 0x2C, 0x2D,
		FRMCTR3, 0, 6, 0x01, 0x2C, 0x2D, 0x01, 0x2C, 0x2D,
		INVCTR, 0, 1, 0x07,
		PWCTR1, 0, 3, 0xA2, 0x02, 0x84,
		PWCTR2, 0, 1, 0xC5,
		PWCTR3, 0, 2, 0x0A, 0x00,
		PWCTR4, 0, 2, 0x8A, 0x2A,
		PWCTR5, 0, 2, 0x8A, 0xEE,
		VMCTR1, 0, 1, 0x0E,
	}
	colorSetup = []byte{
		GMCTRP1, 0, 16,
		0x02, 0x1C, 0x07, 0x12, 0x37, 0x32, 0x29, 0x2D,
		0x29, 0x25, 0x2B, 0x39, 0x00, 0x01, 0x03, 0x10,
		GMCTRN1, 0, 16,
		0x03, 0x1D, 0x07, 0x06, 0x2E, 0x2C, 0x29, 0x2D,
		0x2E, 0x2E, 0x37, 0x3F, 0x00, 0x00, 0x02, 0x10,
		NORON, 1, 0,
		DISPON, 50, 0,
	}
)

// Start resets the display and sets it up. It sleeps for more than one second.
func (d *DriverOf[T]) Start() error {
	if d.Width == 0 {
		d.Width = 128
		if d.Model == MINI80x160 {
			d.Width = 80
		}
	}
	if d.Height == 0 {
		d.Height = 160
	}
	// RGB444BE needs an even number of pixels.
	line := max(d.Width, d.Height)
	line += line & 1
	d.pixels = pixel.NewImage[T](int(line), 1)

	if d.Reset != nil {
		d.Reset.Set(false)
		time.Sleep(5 * time.Millisecond)
		d.Reset.Set(true)
		time.Sleep(20 * time.Millisecond)
		d.Reset.Set(false)
		time.Sleep(150 * time.Millisecond)
	}

	if err := d.setup(powerSetup); err != nil {
		return err
	}
	d.buf[0] = 0x05 // 16 bits per pixel
	if bitsPerPixel[T]() == 12 {
		d.buf[0] = 0x03
	}
	if err := d.Command(COLMOD, d.buf[:1]); err != nil {
		return err
	}
	if err := d.InvertColors(d.Invert != (d.Model == MINI80x160)); err != nil {
		return err
	}
	if err := d.setup(colorSetup); err != nil {
		return err
	}
	if err := d.SetRotation(d.Rotation); err != nil {
		return err
	}
	d.EnableBacklight(true)
	return nil
}

func (d *DriverOf[T]) setup(table []byte) error {
	for len(table) > 0 {
		command, delay, end := table[0], table[1], 3+int(table[2])
		if err := d.Command(command, table[3:end]); err != nil {
			return err
		}
		time.Sleep(time.Duration(delay) * 10 * time.Millisecond)
		table = table[end:]
	}
	return nil
}

func bitsPerPixel[T Color]() int {
	var c T
	return c.BitsPerPixel()
}

type command[T Color] struct {
	d    *DriverOf[T]
	code uint8
	data []byte
}

// Command sends a command and its data to the display.
func (d *DriverOf[T]) Command(code uint8, data []byte) error {
	return spi.Do(&d.Conn, spi.Mode0, command[T]{d, code, data}, func(tx spi.Tx, c command[T]) error {
		return c.d.command(tx, c.code, c.data)
	})
}

func (d *DriverOf[T]) command(tx spi.Tx, code uint8, data []byte) error {
	d.DC.Set(false)
	d.code[0] = code
	if err := tx.Write(d.code[:]); err != nil {
		return err
	}
	d.DC.Set(true)
	return tx.Write(data)
}

type window[T Color] struct {
	d          *DriverOf[T]
	x, y, w, h int16
	data       []byte
	repeat     int // number of pixels to send from the line buffer if data is nil
}

// draw sends a window and its pixels in one transaction.
func (d *DriverOf[T]) draw(w window[T]) error {
	return spi.Do(&d.Conn, spi.Mode0, w, func(tx spi.Tx, w window[T]) error {
		d := w.d
		if err := d.setWindow(tx, w.x, w.y, w.w, w.h); err != nil {
			return err
		}
		if err := d.command(tx, RAMWR, w.data); err != nil {
			return err
		}
		for w.repeat > 0 {
			n := min(w.repeat, d.pixels.Len())
			if err := tx.Write(d.pixels.Rescale(n, 1).RawBuffer()); err != nil {
				return err
			}
			w.repeat -= n
		}
		return nil
	})
}

// setWindow selects the rectangle that the next RAMWR fills.
func (d *DriverOf[T]) setWindow(tx spi.Tx, x, y, w, h int16) error {
	if d.portrait() {
		x += d.ColumnOffset
		y += d.RowOffset
	} else {
		x += d.RowOffset
		y += d.ColumnOffset
	}
	d.setRange(x, w)
	if err := d.command(tx, CASET, d.buf[:]); err != nil {
		return err
	}
	d.setRange(y, h)
	return d.command(tx, RASET, d.buf[:])
}

func (d *DriverOf[T]) setRange(start, length int16) {
	end := start + length - 1
	d.buf = [4]byte{uint8(start >> 8), uint8(start), uint8(end >> 8), uint8(end)}
}

func (d *DriverOf[T]) portrait() bool {
	return d.Rotation%2 == 0
}

func (d *DriverOf[T]) contains(x, y, width, height int16) bool {
	w, h := d.Size()
	return x >= 0 && y >= 0 && width > 0 && height > 0 &&
		int(x)+int(width) <= int(w) && int(y)+int(height) <= int(h)
}

// Size returns the current size of the display.
func (d *DriverOf[T]) Size() (w, h int16) {
	if d.portrait() {
		return d.Width, d.Height
	}
	return d.Height, d.Width
}

// Display does nothing, because the driver has no frame buffer.
func (d *DriverOf[T]) Display() error {
	return nil
}

// SetPixel sets a pixel. It ignores a position outside the display.
func (d *DriverOf[T]) SetPixel(x, y int16, c color.RGBA) {
	d.FillRectangle(x, y, 1, 1, c)
}

// FillRectangle fills a rectangle with a color.
func (d *DriverOf[T]) FillRectangle(x, y, width, height int16, c color.RGBA) error {
	if !d.contains(x, y, width, height) {
		return errOutOfBounds
	}
	d.pixels.FillSolidColor(pixel.NewColor[T](c.R, c.G, c.B))
	return d.draw(window[T]{d: d, x: x, y: y, w: width, h: height, repeat: int(width) * int(height)})
}

// FillRectangleWithBuffer fills a rectangle with the colors in buffer.
func (d *DriverOf[T]) FillRectangleWithBuffer(x, y, width, height int16, buffer []color.RGBA) error {
	if !d.contains(x, y, width, height) {
		return errOutOfBounds
	}
	if len(buffer) != int(width)*int(height) {
		return errBufferSize
	}
	for ; height > 0; height-- {
		line := d.pixels.Rescale(int(width), 1)
		for i, c := range buffer[:width] {
			line.Set(i, 0, pixel.NewColor[T](c.R, c.G, c.B))
		}
		if err := d.draw(window[T]{d: d, x: x, y: y, w: width, h: 1, data: line.RawBuffer()}); err != nil {
			return err
		}
		buffer = buffer[width:]
		y++
	}
	return nil
}

// DrawBitmap copies the bitmap to the display. It returns after all data is sent.
func (d *DriverOf[T]) DrawBitmap(x, y int16, bitmap pixel.Image[T]) error {
	width, height := bitmap.Size()
	if !d.contains(x, y, int16(width), int16(height)) {
		return errOutOfBounds
	}
	return d.draw(window[T]{d: d, x: x, y: y, w: int16(width), h: int16(height), data: bitmap.RawBuffer()})
}

// DrawFastVLine draws a vertical line faster than SetPixel.
func (d *DriverOf[T]) DrawFastVLine(x, y0, y1 int16, c color.RGBA) error {
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	return d.FillRectangle(x, y0, 1, y1-y0+1, c)
}

// DrawFastHLine draws a horizontal line faster than SetPixel.
func (d *DriverOf[T]) DrawFastHLine(x0, x1, y int16, c color.RGBA) error {
	if x0 > x1 {
		x0, x1 = x1, x0
	}
	return d.FillRectangle(x0, y, x1-x0+1, 1, c)
}

// FillScreen fills the display with a color.
func (d *DriverOf[T]) FillScreen(c color.RGBA) error {
	w, h := d.Size()
	return d.FillRectangle(0, 0, w, h, c)
}

// SetRotation changes the rotation of the display, clockwise.
func (d *DriverOf[T]) SetRotation(rotation drivers.Rotation) error {
	d.Rotation = rotation % 4
	d.buf[0] = [4]uint8{
		drivers.Rotation0:   MADCTL_MX | MADCTL_MY,
		drivers.Rotation90:  MADCTL_MY | MADCTL_MV,
		drivers.Rotation180: 0,
		drivers.Rotation270: MADCTL_MX | MADCTL_MV,
	}[d.Rotation]
	if d.SwapRedBlue != (d.Model == MINI80x160) {
		d.buf[0] |= MADCTL_BGR
	}
	return d.Command(MADCTL, d.buf[:1])
}

// EnableBacklight enables or disables the backlight.
func (d *DriverOf[T]) EnableBacklight(enable bool) {
	if d.Backlight != nil {
		d.Backlight.Set(enable)
	}
}

// Sleep sets the sleep mode of the panel. The panel uses less power and shows
// no image, but it retains the contents of its memory.
func (d *DriverOf[T]) Sleep(sleepEnabled bool) error {
	code, delay := uint8(SLPOUT), 120*time.Millisecond
	if sleepEnabled {
		code, delay = SLPIN, 5*time.Millisecond
	}
	err := d.Command(code, nil)
	time.Sleep(delay) // required before the next command
	return err
}

// InvertColors inverts the colors of the display.
func (d *DriverOf[T]) InvertColors(invert bool) error {
	if invert {
		return d.Command(INVON, nil)
	}
	return d.Command(INVOFF, nil)
}
