// Draws the Lorenz attractor on the Waveshare ESP32-C6-LCD-1.47. A 3000 point
// trail traces the attractor while the view slowly rotates around the z axis.
package main

import (
	"image/color"
	"machine"
	"math"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/st7789"
)

const (
	trail = 3000
	sigma = 10
	rho   = 28
	beta  = 8.0 / 3
	dt    = 0.006
	scale = 4.0
)

var (
	black   = color.RGBA{0, 0, 0, 255}
	palette [64]color.RGBA
	px, py  [trail]int16
)

func main() {
	bus := machine.SPI0
	err := bus.Configure(machine.SPIConfig{
		Frequency: 12 * machine.MHz,
		SCK:       machine.SPI_SCK_PIN,
		SDO:       machine.SPI_SDO_PIN,
		SDI:       machine.SPI_SDI_PIN,
	})
	if err != nil {
		println("spi:", err.Error())
	}
	display := st7789.New(bus, machine.LCD_RST_PIN, machine.LCD_DC_PIN, machine.LCD_CS_PIN, machine.LCD_BL_PIN)
	display.Configure(st7789.Config{
		Width:        172,
		Height:       320,
		ColumnOffset: 34,
		Rotation:     drivers.Rotation90,
		// Gamma tables from the Waveshare demo, LCD_Driver/Vernon_ST7789T/Vernon_ST7789T.c.
		PVGAMCTRL: []uint8{0xD0, 0x0D, 0x14, 0x0D, 0x0D, 0x09, 0x38, 0x44, 0x4E, 0x3A, 0x17, 0x18, 0x2F, 0x30},
		NVGAMCTRL: []uint8{0xD0, 0x09, 0x0F, 0x08, 0x07, 0x14, 0x37, 0x44, 0x4D, 0x38, 0x15, 0x16, 0x2C, 0x2E},
	})

	// Keep the backlight at 50% or lower, see https://docs.waveshare.com/ESP32-C6-LCD-1.47
	pwm := machine.PWM0
	if err := pwm.Configure(machine.PWMConfig{Period: 1e9 / 1000}); err != nil {
		println("pwm:", err.Error())
	}
	ch, err2 := pwm.Channel(machine.LCD_BL_PIN)
	if err2 != nil {
		println("pwm channel:", err2.Error())
	}
	pwm.Set(ch, pwm.Top()/2)

	display.FillScreen(black)

	for i := range palette {
		palette[i] = hue(float32(i) / float32(len(palette)))
	}
	for i := range px {
		px[i] = -1
	}

	w, h := display.Size()
	println("display", w, "x", h)
	cx, cy := float32(w/2), float32(h-6)
	x, y, z := float32(0.1), float32(0), float32(0)
	theta := float64(0)
	cos, sin := float32(1), float32(0)
	for i := 0; ; i++ {
		dx := sigma * (y - x)
		dy := x*(rho-z) - y
		dz := x*y - beta*z
		x += dx * dt
		y += dy * dt
		z += dz * dt

		if i%64 == 0 {
			theta += 0.004
			cos, sin = float32(math.Cos(theta)), float32(math.Sin(theta))
		}
		sx := int16(cx + (x*cos-y*sin)*scale)
		sy := int16(cy - z*3.2)

		j := i % trail
		if px[j] >= 0 {
			display.SetPixel(px[j], py[j], black)
		}
		zi := int(z * 1.3)
		if zi < 0 {
			zi = 0
		}
		display.SetPixel(sx, sy, palette[zi%len(palette)])
		px[j], py[j] = sx, sy
		if i%20000 == 0 {
			println("step", i)
		}
	}
}

// hue returns a fully saturated colour for h in [0, 1).
func hue(h float32) color.RGBA {
	h6 := h * 6
	f := h6 - float32(int(h6))
	up, down := uint8(255*f), uint8(255*(1-f))
	switch int(h6) % 6 {
	case 0:
		return color.RGBA{255, up, 0, 255}
	case 1:
		return color.RGBA{down, 255, 0, 255}
	case 2:
		return color.RGBA{0, 255, up, 255}
	case 3:
		return color.RGBA{0, down, 255, 255}
	case 4:
		return color.RGBA{up, 0, 255, 255}
	default:
		return color.RGBA{255, 0, down, 255}
	}
}
