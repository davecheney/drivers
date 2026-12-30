// This example draws a test pattern, then accepts commands from a serial terminal.
//
//	GP17 CS, GP18 SCK, GP19 SDA, GP20 DC, GP21 RESET, GP22 backlight
//
// The corners are red (top left), green (top right), blue (bottom left) and white (bottom right).
// If the colors are not correct, set Invert or SwapRedBlue. If the edges are not correct, set the size and the offsets.
// Some modules have no CS pin. Remove CS and set Mode to spi.Mode3 for them.
package main

import (
	"device/rp"
	"image/color"
	"machine"
	"time"

	"tinygo.org/x/drivers/repl"
	"tinygo.org/x/machine/gpio"
	"tinygo.org/x/machine/spi"
	"tinygo.org/x/machine/st7789"
)

var (
	bus spi.Bus = spi.NewPL022(rp.SPI0,
		gpio.NewPin(18, gpio.ActiveHigh).WithFunction(gpio.FunctionSPI).Output(),
		gpio.NewPin(19, gpio.ActiveHigh).WithFunction(gpio.FunctionSPI).Output(),
		nil,
	)

	display = &st7789.Driver{
		Conn: spi.Conn{
			Bus:       bus,
			CS:        gpio.NewPin(17, gpio.ActiveLow).Output(),
			Frequency: 8_000_000,
		},
		DC:        gpio.NewPin(20, gpio.ActiveHigh).Output(),
		Reset:     gpio.NewPin(21, gpio.ActiveLow).Output(),
		Backlight: gpio.NewPin(22, gpio.ActiveHigh).Output(),
		Width:     240,
		Height:    240,
		RowOffset: 80,
	}

	console = &repl.REPL{
		Port: machine.Serial,
		Commands: []repl.Command{
			repl.Display(display),
		},
	}
)

func main() {
	err := display.Start()
	if err == nil {
		err = drawPattern()
	}
	if err != nil {
		println(err.Error())
	}
	for {
		console.Poll()
		time.Sleep(time.Millisecond)
	}
}

func drawPattern() error {
	w, h := display.Size()
	if err := display.FillScreen(color.RGBA{A: 255}); err != nil {
		return err
	}
	const size = 40
	for _, r := range [...]struct {
		x, y int16
		c    color.RGBA
	}{
		{0, 0, color.RGBA{R: 255, A: 255}},
		{w - size, 0, color.RGBA{G: 255, A: 255}},
		{0, h - size, color.RGBA{B: 255, A: 255}},
		{w - size, h - size, color.RGBA{R: 255, G: 255, B: 255, A: 255}},
	} {
		if err := display.FillRectangle(r.x, r.y, size, size, r.c); err != nil {
			return err
		}
	}
	return nil
}
