package repl

import (
	"errors"

	"tinygo.org/x/drivers/internal/ascii"
)

var errNoDevice = errors.New("repl: no device with this index")

// indexed returns a command for a list of devices. The first argument is the
// position of the device in the list. Without arguments, the command prints the list.
func indexed[T any](name, usage string, devices []T, describe func(T) string, run func(out Port, device T, args []string) error) Command {
	return Command{
		Name:  name,
		Usage: "[<index> " + usage + "]",
		Run: func(out Port, args []string) error {
			if len(args) == 0 {
				for i, device := range devices {
					out.Write([]byte(ascii.Itoa(i) + ": " + describe(device) + "\r\n"))
				}
				return nil
			}
			i, ok := ascii.ParseUint(args[0])
			if !ok {
				return ErrUsage
			}
			if i >= uint(len(devices)) {
				return errNoDevice
			}
			return run(out, devices[i], args[1:])
		},
	}
}

// describe returns the description of a device that has one.
func describe(device any) string {
	if s, ok := device.(interface{ String() string }); ok {
		return s.String()
	}
	return "no description"
}
