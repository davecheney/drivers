//go:build bcm2711 || bcm2835 || bcm2836 || bcm2837

// Package bcmfb draws on a framebuffer from the VideoCore firmware of the
// Raspberry Pi (BCM2711, BCM2835, BCM2836 and BCM2837).
//
// Mailbox property interface: https://github.com/raspberrypi/firmware/wiki/Mailbox-property-interface
package bcmfb // import "tinygo.org/x/drivers/bcmfb"

import (
	"device/arm"
	"device/bcm"
	"errors"
	"image/color"
	"unsafe"
)

// Config is the configuration for the framebuffer.
type Config struct {
	// Width and Height of the framebuffer. Zero uses the current display size.
	Width, Height int16
}

// Device is a 32 bpp framebuffer.
type Device struct {
	buf    []uint32
	stride int
	width  int16
	height int16
}

var errFramebuffer = errors.New("bcmfb: unexpected framebuffer")

// New returns a framebuffer device. Call Configure before drawing.
func New() *Device {
	return &Device{}
}

// Configure asks the firmware for a framebuffer.
func (d *Device) Configure(cfg Config) error {
	width, height := uint32(cfg.Width), uint32(cfg.Height)
	if width == 0 || height == 0 {
		size := []uint32{0, 0, 0x00040003, 8, 0, 0, 0, 0}
		if err := bcm.Mailbox0.Property(size); err != nil {
			return err
		}
		width, height = size[5], size[6]
	}
	msg := []uint32{
		0, 0,
		0x00048003, 8, 8, width, height, // set physical size
		0x00048004, 8, 8, width, height, // set virtual size
		0x00048005, 4, 4, 32, // set depth
		0x00048006, 4, 4, 1, // set pixel order RGB
		0x00040001, 8, 4, 16, 0, // allocate buffer, 16-byte aligned
		0x00040008, 4, 0, 0, // get pitch
		0,
	}
	if err := bcm.Mailbox0.Property(msg); err != nil {
		return err
	}
	width, height = msg[5], msg[6]
	depth, order := msg[15], msg[19]
	// The firmware returns a bus address.
	base := uintptr(msg[23] &^ 0xc0000000)
	length, pitch := msg[24], msg[28]
	if depth != 32 || order != 1 || base == 0 || pitch < width*4 || length < pitch*height {
		return errFramebuffer
	}
	d.buf = unsafe.Slice((*uint32)(unsafe.Pointer(base)), length/4)
	d.stride = int(pitch / 4)
	d.width, d.height = int16(width), int16(height)
	return nil
}

// Size returns the size of the framebuffer in pixels.
func (d *Device) Size() (x, y int16) {
	return d.width, d.height
}

// SetPixel sets the pixel at x, y. The alpha value is ignored.
func (d *Device) SetPixel(x, y int16, c color.RGBA) {
	if x < 0 || y < 0 || x >= d.width || y >= d.height {
		return
	}
	d.buf[int(y)*d.stride+int(x)] = uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
}

// Display writes the cached pixels to memory, where the VideoCore reads them.
func (d *Device) Display() error {
	if len(d.buf) == 0 {
		return nil
	}
	arm.CleanDCache(uintptr(unsafe.Pointer(&d.buf[0])), uintptr(len(d.buf)*4))
	return nil
}

// DisplayRow writes the cached pixels of row y to memory. Different goroutines
// can draw and display different rows at the same time.
func (d *Device) DisplayRow(y int16) {
	if y < 0 || y >= d.height {
		return
	}
	row := d.buf[int(y)*d.stride:]
	arm.CleanDCache(uintptr(unsafe.Pointer(&row[0])), uintptr(d.width)*4)
}
