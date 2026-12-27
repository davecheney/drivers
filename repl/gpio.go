package repl

import "tinygo.org/x/drivers/gpio"

// Output returns a command that sets pin to active or inactive.
func Output(name string, pin gpio.Output) Command {
	return Command{
		Name:  name,
		Usage: "on|off",
		Run: func(out Port, args []string) error {
			if len(args) != 1 || args[0] != "on" && args[0] != "off" {
				return ErrUsage
			}
			pin.Set(args[0] == "on")
			return nil
		},
	}
}
