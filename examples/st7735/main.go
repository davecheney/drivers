// This example draws a test pattern, then accepts commands from a serial terminal.
//
//	GP17 CS, GP18 SCK, GP19 SDA, GP20 DC, GP21 RESET, GP22 backlight
//
// The corners are red (top left), green (top right), blue (bottom left) and white (bottom right).
// The README of the st7735 package describes what to change if the colors or the edges are not correct.
package main

import (
	"device/rp"
	"image/color"
	"machine"
	"time"

	"tinygo.org/x/drivers/repl"
	"tinygo.org/x/drivers/st7735"
	"tinygo.org/x/machine/gpio"
	"tinygo.org/x/machine/spi"
)

var (
	bus spi.Bus = spi.NewPL022(rp.SPI0,
		gpio.NewPin(18, gpio.ActiveHigh).WithFunction(gpio.FunctionSPI).Output(),
		gpio.NewPin(19, gpio.ActiveHigh).WithFunction(gpio.FunctionSPI).Output(),
		nil,
	)

	display = &st7735.Driver{
		Conn: spi.Conn{
			Bus:       bus,
			CS:        gpio.NewPin(17, gpio.ActiveLow).Output(),
			Frequency: 8_000_000,
		},
		DC:        gpio.NewPin(20, gpio.ActiveHigh).Output(),
		Reset:     gpio.NewPin(21, gpio.ActiveLow).Output(),
		Backlight: gpio.NewPin(22, gpio.ActiveHigh).Output(),
		Model:     st7735.GREENTAB,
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
	const size = 20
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
