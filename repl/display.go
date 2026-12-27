package repl

import (
	"image/color"
	"strconv"

	"tinygo.org/x/drivers"
)

// Screen is a display with a controller that accepts commands.
type Screen interface {
	Size() (w, h int16)
	FillRectangle(x, y, width, height int16, c color.RGBA) error
	SetRotation(rotation drivers.Rotation) error
	Command(code uint8, data []byte) error
}

// Display returns a command that draws on a display and sends commands to its controller.
func Display(name string, d Screen) Command {
	return Command{
		Name:  name,
		Usage: "fill <rrggbb> | rect <x> <y> <w> <h> <rrggbb> | rotate <0-3> | cmd <hex byte>...",
		Run: func(out Port, args []string) error {
			if len(args) < 2 {
				return ErrUsage
			}
			verb, args := args[0], args[1:]
			switch {
			case verb == "fill" && len(args) == 1:
				c, err := parseColor(args[0])
				if err != nil {
					return err
				}
				w, h := d.Size()
				return d.FillRectangle(0, 0, w, h, c)
			case verb == "rect" && len(args) == 5:
				var v [4]int16
				for i := range v {
					n, err := strconv.ParseInt(args[i], 10, 16)
					if err != nil {
						return ErrUsage
					}
					v[i] = int16(n)
				}
				c, err := parseColor(args[4])
				if err != nil {
					return err
				}
				return d.FillRectangle(v[0], v[1], v[2], v[3], c)
			case verb == "rotate" && len(args) == 1:
				n, err := strconv.ParseUint(args[0], 10, 8)
				if err != nil || n > 3 {
					return ErrUsage
				}
				return d.SetRotation(drivers.Rotation(n))
			case verb == "cmd":
				data, err := parseBytes(args)
				if err != nil {
					return err
				}
				return d.Command(data[0], data[1:])
			default:
				return ErrUsage
			}
		},
	}
}

func parseColor(s string) (color.RGBA, error) {
	n, err := strconv.ParseUint(s, 16, 24)
	if err != nil || len(s) != 6 {
		return color.RGBA{}, ErrUsage
	}
	return color.RGBA{R: uint8(n >> 16), G: uint8(n >> 8), B: uint8(n), A: 255}, nil
}
