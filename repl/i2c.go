package repl

import "tinygo.org/x/drivers/i2c"

// I2C returns the i2c command. The scan and the probe read one byte from an address.
// All numbers are hexadecimal, except the index and the count. A register with 4 digits has 2 bytes.
func I2C(buses ...i2c.Bus) Command {
	return indexed("i2c", "scan | probe <address> | read <address> <register> <count> | write <address> <register> <byte>...", buses,
		func(bus i2c.Bus) string { return describe(bus) },
		func(out Port, bus i2c.Bus, args []string) error {
			if len(args) == 1 && args[0] == "scan" {
				return scan(out, bus)
			}
			if len(args) == 2 && args[0] == "probe" {
				address, err := parseBytes(args[1:])
				if err != nil {
					return err
				}
				return bus.Transfer(address[0], nil, nil, make([]byte, 1))
			}
			if len(args) < 4 {
				return ErrUsage
			}
			head := []string{args[1], args[2]}
			if len(args[2]) == 4 {
				head = []string{args[1], args[2][:2], args[2][2:]}
			}
			data, err := parseBytes(head)
			if err != nil {
				return err
			}
			address, register := data[0], data[1:]
			switch {
			case args[0] == "read" && len(args) == 4:
				count, err := parseUint(args[3], 256)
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
