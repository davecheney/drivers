//go:build waveshare_esp32c6_lcd_1_47 && !ssd1306 && !ssd1306_128x32 && !ssd1306_64x48 && !ili9341 && !ili9325 && !st7789 && !st7735

package main

import (
	"image/color"
	"machine"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/st7789"
)

var display st7789.Device

func newDisplay() drivers.Displayer {
	machine.SPI0.Configure(machine.SPIConfig{
		Frequency: 12 * machine.MHz,
		SCK:       machine.SPI_SCK_PIN,
		SDO:       machine.SPI_SDO_PIN,
		SDI:       machine.SPI_SDI_PIN,
	})
	display = st7789.New(machine.SPI0, machine.LCD_RST_PIN, machine.LCD_DC_PIN, machine.LCD_CS_PIN, machine.LCD_BL_PIN)
	display.Configure(st7789.Config{
		Width:        172,
		Height:       320,
		ColumnOffset: 34,
		Rotation:     drivers.Rotation90,
		// Gamma tables from the Waveshare demo, LCD_Driver/Vernon_ST7789T/Vernon_ST7789T.c.
		PVGAMCTRL: []uint8{0xD0, 0x0D, 0x14, 0x0D, 0x0D, 0x09, 0x38, 0x44, 0x4E, 0x3A, 0x17, 0x18, 0x2F, 0x30},
		NVGAMCTRL: []uint8{0xD0, 0x09, 0x0F, 0x08, 0x07, 0x14, 0x37, 0x44, 0x4D, 0x38, 0x15, 0x16, 0x2C, 0x2E},
	})

	// Keep the backlight at 50% or lower, see https://docs.waveshare.com/ESP32-C6-LCD-1.47
	pwm := machine.PWM0
	pwm.Configure(machine.PWMConfig{Period: 1e9 / 1000})
	ch, _ := pwm.Channel(machine.LCD_BL_PIN)
	pwm.Set(ch, pwm.Top()/2)

	display.FillScreen(color.RGBA{0, 0, 0, 255})
	return &display
}
