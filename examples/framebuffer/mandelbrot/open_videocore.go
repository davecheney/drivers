//go:build !beaglebone_black

package main

import "tinygo.org/x/drivers/framebuffer"

type pixel uint32

func newPixel(rgb uint32) pixel { return pixel(rgb) }

func open() (*framebuffer.Buffer[pixel], error) {
	return framebuffer.OpenVideoCore[pixel](0, 0)
}
