// Package ssd1306 implements a driver for the SSD1306 OLED controller, which is available with various panel sizes.
// It also supports the SH1106, which has almost the same commands.
//
// Datasheets: https://cdn-shop.adafruit.com/datasheets/SSD1306.pdf and
// https://cdn-shop.adafruit.com/datasheets/SH1106datasheet.pdf
package ssd1306 // import "tinygo.org/x/drivers/ssd1306"

import (
	"errors"
	"image/color"
	"time"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/gpio"
	"tinygo.org/x/drivers/pixel"
)

var (
	errBufferSize  = errors.New("ssd1306: buffer length does not match the display size")
	errOutOfBounds = errors.New("ssd1306: rectangle is outside the display area")
	errRotation    = errors.New("ssd1306: rotation is not 0 or 180 degrees")
	errCommand     = errors.New("ssd1306: command is too long")
	errSize        = errors.New("ssd1306: size is not possible")
)

// Device is a display with a frame buffer. Display shows the buffer on the panel.
// Set the exported fields before Start and do not change them after it.
type Device struct {
	Conn  Conn        // an I2C or an SPI
	Reset gpio.Output // optional

	Width, Height int16            // the default is 128x64
	ColumnOffset  int16            // position of the panel in the display memory for Rotation0
	Rotation      drivers.Rotation // Rotation0 or Rotation180, SetRotation changes it after Start
	Buffer        []byte           // the frame, exactly Width*Height/8 bytes
	ExternalVCC   bool             // the module supplies the panel voltage, the default is the charge pump
	SH1106        bool             // the controller is an SH1106, and ColumnOffset is 2 for most panels

	cmd [26]byte
}

// Start resets the display, sets it up and clears it.
func (d *Device) Start() error {
	if d.Width == 0 {
		d.Width = 128
	}
	if d.Height == 0 {
		d.Height = 64
	}
	if d.Width < 0 || d.ColumnOffset < 0 || int(d.Width)+int(d.ColumnOffset) > int(d.columns()) ||
		d.Height < 16 || d.Height > 64 || d.Height%8 != 0 {
		return errSize
	}
	if len(d.Buffer) != int(d.Width)*int(d.Height)/8 {
		return errBufferSize
	}

	if d.Reset != nil {
		d.Reset.Set(true)
		time.Sleep(10 * time.Millisecond)
		d.Reset.Set(false)
		time.Sleep(time.Millisecond)
	}

	pump, precharge := byte(0x14), byte(0xF1)
	if d.ExternalVCC {
		pump, precharge = 0x10, 0x22
	}
	setup := [...]byte{CHARGEPUMP, pump, MEMORYMODE, 0} // horizontal
	if d.SH1106 {
		// This controller has a different command for the pump, and only one memory mode.
		pump = 0x8B
		if d.ExternalVCC {
			pump = 0x8A
		}
		setup = [...]byte{setPump, pump, setPage, SETLOWCOLUMN}
	}
	pins, contrast := d.panel()
	if err := d.commands([]byte{
		DISPLAYOFF,
		SETDISPLAYCLOCKDIV, 0x80,
		SETMULTIPLEX, byte(d.Height - 1),
		SETDISPLAYOFFSET, 0,
		SETSTARTLINE,
		setup[0], setup[1], setup[2], setup[3],
		SETCOMPINS, pins,
		SETCONTRAST, contrast,
		SETPRECHARGE, precharge,
		SETVCOMDETECT, 0x40,
		DISPLAYALLON_RESUME,
		NORMALDISPLAY,
		DEACTIVATE_SCROLL,
	}); err != nil {
		return err
	}
	if err := d.SetRotation(d.Rotation); err != nil {
		return err
	}
	if err := d.ClearDisplay(); err != nil {
		return err
	}
	return d.Sleep(false)
}

// Commands of the SH1106.
const (
	setPump = 0xAD
	setPage = 0xB0
)

// columns returns the width of the display memory.
func (d *Device) columns() int16 {
	if d.SH1106 {
		return 132
	}
	return 128
}

// panel returns the COM pins configuration and the contrast.
func (d *Device) panel() (pins, contrast byte) {
	switch [2]int16{d.Width, d.Height} {
	case [2]int16{128, 64}, [2]int16{64, 48}:
		if d.ExternalVCC {
			return 0x12, 0x9F
		}
		return 0x12, 0xCF
	case [2]int16{128, 32}:
		return 0x02, 0x8F
	case [2]int16{96, 16}:
		if d.ExternalVCC {
			return 0x02, 0x10
		}
		return 0x02, 0xAF
	default:
		return 0x12, 0x7F // the values after a reset
	}
}

// Command sends a command with up to 25 bytes of data to the display.
func (d *Device) Command(code uint8, data []byte) error {
	if len(data) >= len(d.cmd) {
		return errCommand
	}
	d.cmd[0] = code
	n := copy(d.cmd[1:], data)
	return d.Conn.send(d.cmd[:1+n], nil)
}

// commands copies the commands, because an argument of Conn.send moves to the heap.
func (d *Device) commands(c []byte) error {
	return d.Conn.send(d.cmd[:copy(d.cmd[:], c)], nil)
}

// Display sends the frame buffer to the panel.
func (d *Device) Display() error {
	first := d.ColumnOffset
	if d.Rotation == drivers.Rotation180 {
		first = d.columns() - d.Width - d.ColumnOffset // the columns are in reverse order
	}
	if d.SH1106 {
		for page := range int(d.Height / 8) {
			d.cmd[0], d.cmd[1], d.cmd[2] = setPage|byte(page), SETLOWCOLUMN|byte(first&15), SETHIGHCOLUMN|byte(first>>4)
			if err := d.Conn.send(d.cmd[:3], d.Buffer[page*int(d.Width):][:d.Width]); err != nil {
				return err
			}
		}
		return nil
	}
	copy(d.cmd[:], []byte{
		COLUMNADDR, byte(first), byte(first + d.Width - 1),
		PAGEADDR, 0, byte(d.Height/8 - 1),
	})
	return d.Conn.send(d.cmd[:6], d.Buffer)
}

// ClearBuffer clears the frame buffer.
func (d *Device) ClearBuffer() {
	clear(d.Buffer)
}

// ClearDisplay clears the frame buffer and the panel.
func (d *Device) ClearDisplay() error {
	d.ClearBuffer()
	return d.Display()
}

// SetPixel sets a pixel in the frame buffer. Black is off, and all other colors are on.
// It ignores a position outside the display.
func (d *Device) SetPixel(x, y int16, c color.RGBA) {
	if x < 0 || x >= d.Width || y < 0 || y >= d.Height {
		return
	}
	i, bit := int(x)+int(y/8)*int(d.Width), byte(1)<<(y%8)
	if c.R|c.G|c.B != 0 {
		d.Buffer[i] |= bit
	} else {
		d.Buffer[i] &^= bit
	}
}

// GetPixel returns whether a pixel is on in the frame buffer.
func (d *Device) GetPixel(x, y int16) bool {
	if x < 0 || x >= d.Width || y < 0 || y >= d.Height {
		return false
	}
	return d.Buffer[int(x)+int(y/8)*int(d.Width)]>>(y%8)&1 != 0
}

// SetBuffer copies buffer to the frame buffer.
func (d *Device) SetBuffer(buffer []byte) error {
	if len(buffer) != len(d.Buffer) {
		return errBufferSize
	}
	copy(d.Buffer, buffer)
	return nil
}

// GetBuffer returns the frame buffer. Each byte has 8 pixels of one column, and bit 0 is the top one.
func (d *Device) GetBuffer() []byte {
	return d.Buffer
}

// Size returns the size of the display.
func (d *Device) Size() (w, h int16) {
	return d.Width, d.Height
}

// DrawBitmap copies the bitmap to the frame buffer.
func (d *Device) DrawBitmap(x, y int16, bitmap pixel.Image[pixel.Monochrome]) error {
	width, height := bitmap.Size()
	if !d.contains(x, y, width, height) {
		return errOutOfBounds
	}
	for i := 0; i < width; i++ {
		for j := 0; j < height; j++ {
			d.SetPixel(x+int16(i), y+int16(j), bitmap.Get(i, j).RGBA())
		}
	}
	return nil
}

// FillRectangle fills a rectangle in the frame buffer.
func (d *Device) FillRectangle(x, y, width, height int16, c color.RGBA) error {
	if !d.contains(x, y, int(width), int(height)) {
		return errOutOfBounds
	}
	for i := x; i < x+width; i++ {
		for j := y; j < y+height; j++ {
			d.SetPixel(i, j, c)
		}
	}
	return nil
}

func (d *Device) contains(x, y int16, width, height int) bool {
	return x >= 0 && y >= 0 && width > 0 && height > 0 &&
		int(x)+width <= int(d.Width) && int(y)+height <= int(d.Height)
}

// SetRotation changes the rotation of the display. Call Display after it, because the
// panel does not change the pixels that it already has.
func (d *Device) SetRotation(rotation drivers.Rotation) error {
	segments, scan := byte(SEGREMAP|1), byte(COMSCANDEC)
	switch rotation {
	case drivers.Rotation0:
	case drivers.Rotation180:
		segments, scan = SEGREMAP, COMSCANINC
	default:
		return errRotation
	}
	d.Rotation = rotation
	d.cmd[0], d.cmd[1] = segments, scan
	return d.Conn.send(d.cmd[:2], nil)
}

// Sleep turns the panel off or on. The display memory does not change.
func (d *Device) Sleep(sleepEnabled bool) error {
	code := uint8(DISPLAYON)
	if sleepEnabled {
		code = DISPLAYOFF
	}
	return d.Command(code, nil)
}
