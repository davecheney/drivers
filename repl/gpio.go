package repl

import "tinygo.org/x/drivers/gpio"

// Output returns the gpio command, which sets a pin to active or inactive.
func Output(pins ...gpio.Output) Command {
	return indexed("gpio", "on|off", pins,
		func(pin gpio.Output) string { return describe(pin) },
		func(out Port, pin gpio.Output, args []string) error {
			if len(args) != 1 || args[0] != "on" && args[0] != "off" {
				return ErrUsage
			}
			pin.Set(args[0] == "on")
			return nil
		})
}
