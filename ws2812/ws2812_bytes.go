//go:build tinygo && !avr

package ws2812

import (
	"image/color"
	"runtime/interrupt"
)

func (d Device) writeBytes(buf []byte) (err error) {
	// An interrupt between bytes can latch the strip mid-frame, see
	// https://github.com/tinygo-org/drivers/issues/923
	mask := interrupt.Disable()
	for _, c := range buf {
		err = d.WriteByte(c)
	}
	interrupt.Restore(mask)
	return
}

func (d Device) writePixels(buf []color.RGBA, brightness uint8, alpha bool) (err error) {
	mask := interrupt.Disable()
	for _, color := range buf {
		r, g, b := applyBrightness(color, brightness)
		d.WriteByte(g)
		d.WriteByte(r)
		err = d.WriteByte(b)
		if alpha {
			err = d.WriteByte(color.A)
		}
	}
	interrupt.Restore(mask)
	return
}
