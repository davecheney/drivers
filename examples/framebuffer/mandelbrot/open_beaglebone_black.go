//go:build beaglebone_black

package main

import (
	"tinygo.org/x/drivers/framebuffer"
	"tinygo.org/x/drivers/tda19988"
	"tinygo.org/x/machine/i2c"
)

type pixel uint16

func newPixel(rgb uint32) pixel {
	return pixel(rgb>>8&0xf800 | rgb>>5&0x07e0 | rgb>>3&0x001f)
}

var hdmi = &tda19988.Driver{Bus: i2c.NewAM335x(0, 400_000)}

func open() (*framebuffer.Buffer[pixel], error) {
	mode := framebuffer.Mode1280x720
	fb, err := framebuffer.OpenLCDC[pixel](mode)
	if err != nil {
		return nil, err
	}
	return fb, hdmi.Start(mode)
}
