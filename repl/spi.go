package repl

import "tinygo.org/x/machine/spi"

// SPI returns the spi command, which sends bytes to a device in one transaction
// and prints the received bytes. The default mode is 0.
func SPI(devices ...*spi.Conn) Command {
	return indexed("spi", "[m<mode>] <hex byte>...", devices, (*spi.Conn).String,
		func(out Port, conn *spi.Conn, args []string) error {
			mode := spi.Mode0
			if len(args) > 0 && len(args[0]) == 2 && args[0][0] == 'm' {
				if args[0][1] < '0' || args[0][1] > '3' {
					return ErrUsage
				}
				mode = spi.Mode(args[0][1] - '0')
				args = args[1:]
			}
			data, err := parseBytes(args)
			if err != nil || len(data) == 0 {
				return ErrUsage
			}
			err = spi.Do(conn, mode, data, func(tx spi.Tx, data []byte) error {
				return tx.Transfer(data, data)
			})
			if err != nil {
				return err
			}
			return printBytes(out, data)
		})
}

func printBytes(out Port, data []byte) error {
	const digits = "0123456789abcdef"
	line := make([]byte, 0, 3*len(data)+2)
	for _, b := range data {
		line = append(line, digits[b>>4], digits[b&15], ' ')
	}
	_, err := out.Write(append(line, "\r\n"...))
	return err
}
