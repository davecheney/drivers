// This example prints the temperature of a TMP102 on GP4 (SDA) and GP5 (SCL).
package main

import (
	"device/rp"
	"time"

	"tinygo.org/x/drivers/tmp102"
	"tinygo.org/x/machine/gpio"
	"tinygo.org/x/machine/i2c"
)

var (
	bus i2c.Bus = i2c.NewDesignWare(rp.I2C0,
		gpio.NewPin(4, gpio.ActiveLow).WithFunction(gpio.FunctionI2C).OpenDrain(), // SDA
		gpio.NewPin(5, gpio.ActiveLow).WithFunction(gpio.FunctionI2C).OpenDrain(), // SCL
		400_000)

	thermo = &tmp102.Driver{Conn: i2c.Conn{Bus: bus, Address: tmp102.Address}}
)

func main() {
	for {
		temp, err := thermo.ReadTemperature()
		if err != nil {
			println(err.Error())
		} else {
			printHundredths("", temp/10, "°C")
		}
		time.Sleep(time.Second)
	}
}

// printHundredths prints a line with v/100 using two decimals.
func printHundredths(label string, v int32, unit string) {
	sign := ""
	if v < 0 {
		sign = "-"
		v = -v
	}
	pad := ""
	if v%100 < 10 {
		pad = "0"
	}
	print(label, sign, v/100, ".", pad, v%100, unit)
	println()
}
