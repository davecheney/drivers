package repl

import (
	"image/color"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/internal/ascii"
)

// Screen is a display with a controller that accepts commands.
type Screen interface {
	Size() (w, h int16)
	FillRectangle(x, y, width, height int16, c color.RGBA) error
	SetRotation(rotation drivers.Rotation) error
	Command(code uint8, data []byte) error
	Display() error // shows the changes, if the driver has a frame buffer
}

// Display returns the lcd command, which draws on a display and sends commands to its controller.
func Display(displays ...Screen) Command {
	return indexed("lcd", "fill <rrggbb> | rect <x> <y> <w> <h> <rrggbb> | rotate <0-3> | cmd <hex byte>...", displays,
		func(d Screen) string {
			w, h := d.Size()
			return ascii.Itoa(int(w)) + "x" + ascii.Itoa(int(h))
		},
		func(out Port, d Screen, args []string) error {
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
				return show(d, d.FillRectangle(0, 0, w, h, c))
			case verb == "rect" && len(args) == 5:
				var v [4]int16
				for i := range v {
					n, err := parseUint(args[i], 0x7fff)
					if err != nil {
						return ErrUsage
					}
					v[i] = int16(n)
				}
				c, err := parseColor(args[4])
				if err != nil {
					return err
				}
				return show(d, d.FillRectangle(v[0], v[1], v[2], v[3], c))
			case verb == "rotate" && len(args) == 1:
				n, err := parseUint(args[0], 3)
				if err != nil {
					return ErrUsage
				}
				return show(d, d.SetRotation(drivers.Rotation(n)))
			case verb == "cmd":
				data, err := parseBytes(args)
				if err != nil {
					return err
				}
				return d.Command(data[0], data[1:])
			default:
				return ErrUsage
			}
		})
}

func show(d Screen, err error) error {
	if err != nil {
		return err
	}
	return d.Display()
}

func parseColor(s string) (color.RGBA, error) {
	n, ok := ascii.ParseHex[uint32](s)
	if !ok || len(s) != 6 {
		return color.RGBA{}, ErrUsage
	}
	return color.RGBA{R: uint8(n >> 16), G: uint8(n >> 8), B: uint8(n), A: 255}, nil
}
