package main

import (
	"device/rp"
	"image/color"
	"machine"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/amg88xx"
	"tinygo.org/x/drivers/st7735"
	"tinygo.org/x/machine/gpio"
	"tinygo.org/x/machine/spi"
)

var (
	bus spi.Bus = spi.NewPL022(rp.SPI0,
		gpio.NewPin(18, gpio.ActiveHigh).WithFunction(gpio.FunctionSPI).Output(),
		gpio.NewPin(19, gpio.ActiveHigh).WithFunction(gpio.FunctionSPI).Output(),
		nil,
	)

	display = &st7735.Driver{
		Conn: spi.Conn{
			Bus:       bus,
			CS:        gpio.NewPin(17, gpio.ActiveLow).Output(),
			Frequency: 8_000_000,
		},
		DC:        gpio.NewPin(20, gpio.ActiveHigh).Output(),
		Reset:     gpio.NewPin(21, gpio.ActiveLow).Output(),
		Backlight: gpio.NewPin(22, gpio.ActiveHigh).Output(),
		Rotation:  drivers.Rotation90,
	}
)

func main() {
	machine.I2C0.Configure(machine.I2CConfig{})

	if err := display.Start(); err != nil {
		println("failed to start display:", err.Error())
		return
	}
	display.FillScreen(color.RGBA{0, 0, 0, 255})

	camera := amg88xx.New(machine.I2C0)
	if err := camera.Configure(amg88xx.Config{}); err != nil {
		println("failed to configure camera:", err.Error())
	}

	var data [64]int32
	var value int32
	for {
		// get the values of the sensor in millicelsius
		if err := camera.ReadPixels(&data); err != nil {
			println("failed to read pixels:", err.Error())
			continue
		}

		for j := int16(0); j < 8; j++ {
			for i := int16(0); i < 8; i++ {
				value = data[63-(i+j*8)]
				// treat anything below 18°C as 18°C
				if value < 18000 {
					value = 0
				} else {
					value = (value - 18000) / 36
					// our color array only have 433 values, avoid getting a value that doesn't exist
					if value > 432 {
						value = 432
					}
				}
				// show the image on the display
				display.FillRectangle(16+i*16, j*16, 16, 16, colors[value])
			}
		}
	}

}
