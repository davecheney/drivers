package ssd1306

import (
	"tinygo.org/x/machine/i2c"
	"tinygo.org/x/machine/spi"
)

// Conn is the connection to a display, an I2C or an SPI.
type Conn interface {
	// send sends commands, and then data for the display memory. Data can be empty.
	send(commands, data []byte) error
}

// I2C connects a display to an I2C bus, up to 400 kHz.
type I2C i2c.Conn

// The control bytes at the start of a message, datasheet 8.1.5.2.
const (
	controlCommands = 0x00
	controlData     = 0x40
)

func (c *I2C) send(commands, data []byte) error {
	conn := (*i2c.Conn)(c)
	if err := i2c.WriteRegister(conn, controlCommands, commands); err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	return i2c.WriteRegister(conn, controlData, data)
}

// output is a configured pin. Set makes its signal active or inactive.
type output = interface {
	Set(active bool)
}

// SPI connects a display to an SPI bus, up to 10 MHz.
type SPI struct {
	Conn spi.Conn
	DC   output // active for data, inactive for commands
}

type message struct {
	dc             output
	commands, data []byte
}

func (c *SPI) send(commands, data []byte) error {
	return spi.Do(&c.Conn, spi.Mode0, message{c.DC, commands, data}, func(tx spi.Tx, m message) error {
		m.dc.Set(false)
		if err := tx.Write(m.commands); err != nil {
			return err
		}
		if len(m.data) == 0 {
			return nil
		}
		m.dc.Set(true)
		return tx.Write(m.data)
	})
}
