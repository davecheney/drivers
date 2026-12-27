package repl

import (
	"strconv"

	"tinygo.org/x/drivers/spi"
)

// SPI returns a command that sends bytes in one transaction and prints the received bytes.
func SPI(name string, conn *spi.Conn, mode spi.Mode) Command {
	return Command{
		Name:  name,
		Usage: "<hex byte>...",
		Run: func(out Port, args []string) error {
			if len(args) == 0 {
				return ErrUsage
			}
			data := make([]byte, len(args))
			for i, arg := range args {
				b, err := strconv.ParseUint(arg, 16, 8)
				if err != nil {
					return ErrUsage
				}
				data[i] = byte(b)
			}
			err := spi.Do(conn, mode, data, func(tx spi.Tx, data []byte) error {
				return tx.Transfer(data, data)
			})
			if err != nil {
				return err
			}
			const digits = "0123456789abcdef"
			line := make([]byte, 0, 3*len(data)+2)
			for _, b := range data {
				line = append(line, digits[b>>4], digits[b&15], ' ')
			}
			_, err = out.Write(append(line, "\r\n"...))
			return err
		},
	}
}
