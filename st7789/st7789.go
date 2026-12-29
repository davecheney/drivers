// Package st7789 implements a driver for ST7789 TFT displays, which are available in various sizes.
//
// Datasheets: https://cdn-shop.adafruit.com/product-files/3787/3787_tft_QT154H2201__________20190228182902.pdf
//
//	http://www.newhavendisplay.com/appnotes/datasheets/LCDs/ST7789V.pdf
package st7789 // import "tinygo.org/x/drivers/st7789"

import (
	"errors"
	"image/color"
	"time"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/pixel"
	"tinygo.org/x/machine/spi"
)

// Color is a pixel format that the display supports.
type Color interface {
	pixel.RGB444BE | pixel.RGB565BE

	pixel.BaseColor
}

var (
	errOutOfBounds = errors.New("st7789: rectangle is outside the display area")
	errBufferSize  = errors.New("st7789: buffer length does not match the rectangle size")
	errScanLine    = errors.New("st7789: display does not report its scan line")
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
	Conn      spi.Conn
	Mode      spi.Mode // some modules without a CS pin need spi.Mode3
	DC        output   // active for data, inactive for commands
	Reset     output   // optional
	Backlight output   // optional

	Width, Height int16 // the default is 240x240
	ColumnOffset  int16 // position of the panel in the display memory, not used for Rotation0
	RowOffset     int16
	Rotation      drivers.Rotation // SetRotation changes it after Start

	FrameRate  FrameRate // the default is FRAMERATE_60
	VSyncLines int16     // from 2 to MAX_VSYNC_SCANLINES, the default is 16

	// These values are in the datasheet or the example code of the panel.
	// The default is the setting of the controller.
	PositiveGamma *[14]byte
	NegativeGamma *[14]byte

	// Some panels have a different color order or polarity.
	Invert      bool
	SwapRedBlue bool

	code   [1]byte
	buf    [6]byte
	pixels pixel.Image[T] // one line
}

// Start resets the display, sets it up and fills it with black. It sleeps for about 350 ms.
func (d *DriverOf[T]) Start() error {
	if d.Width == 0 {
		d.Width = 240
	}
	if d.Height == 0 {
		d.Height = 240
	}
	if d.FrameRate == 0 {
		d.FrameRate = FRAMERATE_60
	}
	if d.VSyncLines < 2 || d.VSyncLines > MAX_VSYNC_SCANLINES {
		d.VSyncLines = 16
	}
	// RGB444BE needs an even number of pixels.
	line := max(d.Width, d.Height)
	line += line & 1
	d.pixels = pixel.NewImage[T](int(line), 1)

	if d.Reset != nil {
		d.Reset.Set(false)
		time.Sleep(50 * time.Millisecond)
		d.Reset.Set(true)
		time.Sleep(50 * time.Millisecond)
		d.Reset.Set(false)
		time.Sleep(50 * time.Millisecond)
	}

	if err := d.setup(SWRESET, nil, 150); err != nil {
		return err
	}
	if err := d.setup(SLPOUT, nil, 10); err != nil {
		return err
	}
	// Bits 0-2 are the SPI format. Bits 4-6 are for the RGB interface, which this driver does not use.
	d.buf[0] = 0x55 // 16 bits per pixel
	var c T
	if c.BitsPerPixel() == 12 {
		d.buf[0] = 0x53
	}
	if err := d.setup(COLMOD, d.buf[:1], 10); err != nil {
		return err
	}
	if err := d.SetRotation(d.Rotation); err != nil {
		return err
	}
	if err := d.FillScreen(color.RGBA{A: 255}); err != nil {
		return err
	}
	d.buf[0] = byte(d.FrameRate)
	if err := d.setup(FRCTRL2, d.buf[:1], 0); err != nil {
		return err
	}
	// A program can write to the memory without tearing during the porches.
	front := byte(d.VSyncLines / 2)
	back := byte(d.VSyncLines) - front
	d.buf = [6]byte{back, front, 0x00, 0x22, 0x22}
	if err := d.setup(PORCTRL, d.buf[:5], 0); err != nil {
		return err
	}
	if err := d.InvertColors(!d.Invert); err != nil {
		return err
	}
	time.Sleep(10 * time.Millisecond)
	if d.PositiveGamma != nil {
		if err := d.setup(GMCTRP1, d.PositiveGamma[:], 0); err != nil {
			return err
		}
	}
	if d.NegativeGamma != nil {
		if err := d.setup(GMCTRN1, d.NegativeGamma[:], 0); err != nil {
			return err
		}
	}
	if err := d.setup(NORON, nil, 10); err != nil {
		return err
	}
	if err := d.setup(DISPON, nil, 10); err != nil {
		return err
	}
	d.EnableBacklight(true)
	return nil
}

func (d *DriverOf[T]) setup(code uint8, data []byte, ms time.Duration) error {
	err := d.Command(code, data)
	time.Sleep(ms * time.Millisecond)
	return err
}

type command[T Color] struct {
	d    *DriverOf[T]
	code uint8
	data []byte
}

// Command sends a command and its data to the display.
func (d *DriverOf[T]) Command(code uint8, data []byte) error {
	return spi.Do(&d.Conn, d.Mode, command[T]{d, code, data}, func(tx spi.Tx, c command[T]) error {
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
	return spi.Do(&d.Conn, d.Mode, w, func(tx spi.Tx, w window[T]) error {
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
	column, row := d.offsets()
	d.setRange(x+column, w)
	if err := d.command(tx, CASET, d.buf[:4]); err != nil {
		return err
	}
	d.setRange(y+row, h)
	return d.command(tx, RASET, d.buf[:4])
}

func (d *DriverOf[T]) setRange(start, length int16) {
	d.put(0, start)
	d.put(2, start+length-1)
}

func (d *DriverOf[T]) put(i int, v int16) {
	d.buf[i], d.buf[i+1] = uint8(v>>8), uint8(v)
}

// offsets returns the position of the panel for the current rotation.
func (d *DriverOf[T]) offsets() (column, row int16) {
	switch d.Rotation {
	case drivers.Rotation0:
		return 0, 0
	case drivers.Rotation180:
		return d.ColumnOffset, d.RowOffset
	default:
		return d.RowOffset, d.ColumnOffset
	}
}

func (d *DriverOf[T]) contains(x, y, width, height int16) bool {
	w, h := d.Size()
	return x >= 0 && y >= 0 && width > 0 && height > 0 &&
		int(x)+int(width) <= int(w) && int(y)+int(height) <= int(h)
}

// Size returns the current size of the display.
func (d *DriverOf[T]) Size() (w, h int16) {
	if d.Rotation%2 == 0 {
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
		drivers.Rotation0:   0,
		drivers.Rotation90:  MADCTL_MX | MADCTL_MV,
		drivers.Rotation180: MADCTL_MX | MADCTL_MY,
		drivers.Rotation270: MADCTL_MY | MADCTL_MV,
	}[d.Rotation]
	if d.SwapRedBlue {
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
// A program must not enable the sleep mode in the 120 ms after it disables it.
func (d *DriverOf[T]) Sleep(sleepEnabled bool) error {
	if sleepEnabled {
		return d.setup(SLPIN, nil, 5)
	}
	return d.Command(SLPOUT, nil)
}

// InvertColors selects the polarity of the panel. Most panels need true for correct colors.
func (d *DriverOf[T]) InvertColors(invert bool) error {
	if invert {
		return d.Command(INVON, nil)
	}
	return d.Command(INVOFF, nil)
}

// Sync waits for the start of the next vertical sync.
func (d *DriverOf[T]) Sync() error {
	return d.SyncToScanLine(0)
}

// SyncToScanLine waits for a scan line. For 0, it waits for the start of the
// next vertical sync, also if the display is in a vertical sync now.
//
// The scan line increases by one for each two lines of the display.
// GetLowestScanLine and GetHighestScanLine return the limits.
//
// The bus needs an SDI wire, and the maximum read frequency is 6.6 MHz.
// SyncToScanLine returns an error if the scan line does not occur in 100 ms.
func (d *DriverOf[T]) SyncToScanLine(scanline uint16) error {
	scan, err := d.GetScanLine()
	if err == nil && scan == 0 {
		// The first scan line after a drawing operation is sometimes 0 and incorrect.
		scan, err = d.GetScanLine()
	}
	if err != nil {
		return err
	}
	if scanline == 0 {
		if scan, err = d.waitScanLine(scan, 1, 0xffff, time.Millisecond); err != nil {
			return err
		}
		_, err = d.waitScanLine(scan, 0, 0, 0)
		return err
	}
	// Wait for the next frame if the scan line is more than 4 lines ago.
	if scan, err = d.waitScanLine(scan, 0, scanline+4, time.Millisecond); err != nil {
		return err
	}
	_, err = d.waitScanLine(scan, scanline, 0xffff, 0)
	return err
}

// waitScanLine reads the scan line until it is from low to high, and returns it.
func (d *DriverOf[T]) waitScanLine(scan, low, high uint16, pause time.Duration) (uint16, error) {
	for start := time.Now(); scan < low || scan > high; {
		if time.Since(start) > 100*time.Millisecond {
			return scan, errScanLine
		}
		time.Sleep(pause)
		var err error
		if scan, err = d.GetScanLine(); err != nil {
			return scan, err
		}
	}
	return scan, nil
}

// GetScanLine reads the current scan line from the display.
func (d *DriverOf[T]) GetScanLine() (uint16, error) {
	err := spi.Do(&d.Conn, d.Mode, d, func(tx spi.Tx, d *DriverOf[T]) error {
		if err := d.command(tx, GSCAN, nil); err != nil {
			return err
		}
		d.buf[0], d.buf[1] = 0xff, 0xff
		return tx.Transfer(d.buf[:2], d.buf[:2])
	})
	return uint16(d.buf[0])<<8 | uint16(d.buf[1]), err
}

// GetHighestScanLine returns the last scan line before the vertical sync.
func (d *DriverOf[T]) GetHighestScanLine() uint16 {
	return uint16(d.VSyncLines+1)/4 + 160
}

// GetLowestScanLine returns the first scan line after the vertical sync.
func (d *DriverOf[T]) GetLowestScanLine() uint16 {
	return uint16(d.VSyncLines+1)/4 + 1
}

// SetScrollArea selects the area between two fixed areas for scrolling.
func (d *DriverOf[T]) SetScrollArea(topFixedArea, bottomFixedArea int16) error {
	// The scroll commands use the 320 rows of the memory, for each rotation.
	if d.Height < 320 {
		row := d.memoryRow()
		topFixedArea += row
		bottomFixedArea += 320 - d.Height - row
	}
	if d.Rotation == drivers.Rotation180 {
		topFixedArea, bottomFixedArea = bottomFixedArea, topFixedArea
	}
	d.put(0, topFixedArea)
	d.put(2, 320-topFixedArea-bottomFixedArea)
	d.put(4, bottomFixedArea)
	return d.Command(VSCRDEF, d.buf[:6])
}

// SetScroll sets the first line of the scroll area.
func (d *DriverOf[T]) SetScroll(line int16) error {
	switch d.Rotation {
	case drivers.Rotation90:
		line += d.memoryRow()
	case drivers.Rotation180:
		line = 319 - d.memoryRow() - line
	case drivers.Rotation270:
		line = d.memoryRow() + d.Height - 1 - line
	}
	d.put(0, line)
	return d.Command(VSCRSADD, d.buf[:2])
}

// memoryRow returns the first row of the panel in the display memory.
func (d *DriverOf[T]) memoryRow() int16 {
	column, row := d.offsets()
	if d.Rotation%2 != 0 {
		return column // MADCTL_MV exchanges rows and columns
	}
	return row
}

// StopScroll returns the display to its normal mode.
func (d *DriverOf[T]) StopScroll() error {
	return d.Command(NORON, nil)
}
