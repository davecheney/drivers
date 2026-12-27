package repl

import "tinygo.org/x/drivers/i2c"

// I2C returns the i2c command. The scan reads one byte from each address.
// All numbers are hexadecimal, except the index and the count.
func I2C(buses ...i2c.Bus) Command {
	return indexed("i2c", "scan | read <address> <register> <count> | write <address> <register> <byte>...", buses,
		func(bus i2c.Bus) string { return describe(bus) },
		func(out Port, bus i2c.Bus, args []string) error {
			if len(args) == 1 && args[0] == "scan" {
				return scan(out, bus)
			}
			if len(args) < 4 {
				return ErrUsage
			}
			head, err := parseBytes(args[1:3])
			if err != nil {
				return err
			}
			address, register := head[0], head[1:]
			switch {
			case args[0] == "read" && len(args) == 4:
				count, err := parseUint(args[3], 10, 256)
				if err != nil {
					return err
				}
				data := make([]byte, count)
				if err := bus.Transfer(address, register, nil, data); err != nil {
					return err
				}
				return printBytes(out, data)
			case args[0] == "write":
				data, err := parseBytes(args[3:])
				if err != nil {
					return err
				}
				return bus.Transfer(address, register, data, nil)
			}
			return ErrUsage
		})
}

func scan(out Port, bus i2c.Bus) error {
	var data [1]byte
	found := make([]byte, 0, 16)
	for address := uint8(0x08); address <= 0x77; address++ {
		err := bus.Transfer(address, nil, nil, data[:])
		if err == nil {
			found = append(found, address)
		} else if err != i2c.ErrNoDevice {
			return err
		}
	}
	return printBytes(out, found)
}
