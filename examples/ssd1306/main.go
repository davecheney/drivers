// This example moves a pixel across the display, and accepts commands from a serial terminal.
package main

import (
	"image/color"
	"machine"
	"time"

	"tinygo.org/x/drivers/repl"
)

var console = &repl.REPL{
	Port: machine.Serial,
	Commands: []repl.Command{
		repl.Display(display),
	},
}

func main() {
	for {
		err := display.Start()
		if err == nil {
			err = bounce()
		}
		println(err.Error())
		time.Sleep(time.Second)
	}
}

// bounce changes each pixel in the path of a ball. It returns only after an error.
func bounce() error {
	w, h := display.Size()
	x, y, dx, dy := int16(0), int16(0), int16(1), int16(1)
	for {
		console.Poll()
		c := color.RGBA{R: 255, G: 255, B: 255, A: 255}
		if display.GetPixel(x, y) {
			c = color.RGBA{A: 255}
		}
		display.SetPixel(x, y, c)
		if err := display.Display(); err != nil {
			return err
		}
		if x+dx < 0 || x+dx >= w {
			dx = -dx
		}
		if y+dy < 0 || y+dy >= h {
			dy = -dy
		}
		x += dx
		y += dy
	}
}
