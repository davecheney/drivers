//go:build macropad_rp2040

// This example uses the keys, encoder, NeoPixels, OLED, speaker and STEMMA QT
// port of the Adafruit MacroPad RP2040.
//
// It is a translation of Adafruit's MIT licensed Arduino demo for the MacroPad.
// See https://learn.adafruit.com/adafruit-macropad-rp2040/arduino and
// https://github.com/adafruit/Adafruit_CircuitPython_MacroPad
package main

import (
	"device/rp"
	"image/color"
	"machine"
	"strconv"
	"time"

	"tinygo.org/x/drivers/encoders"
	"tinygo.org/x/drivers/pwm"
	"tinygo.org/x/drivers/ssd1306"
	"tinygo.org/x/drivers/tone"
	"tinygo.org/x/drivers/ws2812"
	"tinygo.org/x/machine/gpio"
	"tinygo.org/x/machine/i2c"
	"tinygo.org/x/machine/spi"
	"tinygo.org/x/tinyfont"
	"tinygo.org/x/tinyfont/proggy"
)

// frameDelay sets the speed of the color wheel, which has 256 steps.
const frameDelay = 20 * time.Millisecond

var (
	white = color.RGBA{R: 255, G: 255, B: 255, A: 255}

	display = &ssd1306.Driver{
		Conn: &ssd1306.SPI{
			Conn: spi.Conn{
				Bus: spi.NewPL022(rp.SPI1,
					gpio.NewPin(26, gpio.ActiveHigh).WithFunction(gpio.FunctionSPI).Output(),
					gpio.NewPin(27, gpio.ActiveHigh).WithFunction(gpio.FunctionSPI).Output(),
					nil,
				),
				CS:        gpio.NewPin(22, gpio.ActiveLow).Output(),
				Frequency: 8_000_000,
			},
			DC: gpio.NewPin(24, gpio.ActiveHigh).Output(),
		},
		Reset:        gpio.NewPin(23, gpio.ActiveLow).Output(),
		SH1106:       true,
		ColumnOffset: 2,
		Buffer:       make([]byte, 128*64/8),
	}

	stemma = i2c.NewDesignWare(rp.I2C0,
		gpio.NewPin(20, gpio.ActiveLow).WithFunction(gpio.FunctionI2C).OpenDrain(), // SDA
		gpio.NewPin(21, gpio.ActiveLow).WithFunction(gpio.FunctionI2C).OpenDrain(), // SCL
		100_000)

	button    = gpio.NewPin(0, gpio.ActiveLow).InputPullUp() // of the encoder
	amplifier = gpio.NewPin(14, gpio.ActiveHigh).Output()
	speaker   = tone.Driver{Output: pwm.NewPin(16, gpio.ActiveHigh).Output()}
	keys      = newKeys()

	encoder = &encoders.Quadrature{
		A: gpio.NewPin(17, gpio.ActiveLow).InputPullUp(),
		B: gpio.NewPin(18, gpio.ActiveLow).InputPullUp(),
	}

	colors   [machine.NeopixelCount]color.RGBA
	i2cFound [128]bool
)

// newKeys returns the keys, from left to right and from top to bottom. They are on GP1 to GP12.
func newKeys() (keys [machine.NeopixelCount]gpio.InputPin) {
	for i := range keys {
		keys[i] = gpio.NewPin(uint8(i+1), gpio.ActiveLow).InputPullUp()
	}
	return keys
}

func main() {
	time.Sleep(100 * time.Millisecond)
	println("Adafruit Macropad with RP2040")

	machine.NEOPIXEL.Configure(machine.PinConfig{Mode: machine.PinOutput})
	pixels := ws2812.NewWS2812(machine.NEOPIXEL)
	pixels.WriteColors(colors[:])

	check("display", display.Start())
	check("encoder", encoder.Start())

	playTones()

	position := 0
	for j := uint8(0); ; j++ {
		display.ClearBuffer()
		print8(0, 0, "* Adafruit Macropad *")

		if p := encoder.Position(); p != position {
			direction := 1
			if p < position {
				direction = -1
			}
			println("Encoder:", p, "Direction:", direction)
			position = p
		}
		print8(0, 8, "Rotary encoder: "+strconv.Itoa(position))

		if j&0x3f == 0 {
			scanI2C()
		}
		line := "I2C Scan: "
		for address, found := range i2cFound {
			if found {
				line += hex(address) + " "
			}
		}
		print8(0, 16, line)

		if button.Get() {
			println("Encoder button")
			print8(0, 24, "Encoder pressed")
			pixels.SetBrightness(255)
		} else {
			pixels.SetBrightness(80)
		}

		for i := range colors {
			colors[i] = wheel(uint8(i*256/len(colors)) + j)
		}
		for i, key := range keys {
			if key.Get() {
				println("Switch", i+1)
				colors[i] = white
				print8(int16(i%3)*48, 32+int16(i/3)*8, "KEY"+strconv.Itoa(i+1))
			}
		}

		pixels.WriteColors(colors[:])
		check("display", display.Display())
		time.Sleep(frameDelay)
	}
}

// playTones enables the amplifier and plays B5 and then E6.
func playTones() {
	amplifier.Set(true)
	check("speaker", speaker.SetPeriod(1_000_000_000/988))
	time.Sleep(100 * time.Millisecond)
	check("speaker", speaker.SetPeriod(1_000_000_000/1319))
	time.Sleep(200 * time.Millisecond)
	speaker.Stop()
}

// scanI2C records which addresses respond on the STEMMA QT port.
func scanI2C() {
	print("Scanning I2C:")
	for address := range i2cFound {
		i2cFound[address] = stemma.Transfer(uint8(address), nil, nil, nil) == nil
		if i2cFound[address] {
			print(" ", hex(address))
		}
	}
	println()
}

// print8 draws s with the top left corner of its first 6x8 cell at x, y.
func print8(x, y int16, s string) {
	tinyfont.WriteLine(display, &proggy.TinySZ8pt7b, x, y+7, s, white)
}

func hex(v int) string {
	return "0x" + strconv.FormatInt(int64(v), 16)
}

// wheel maps 0 to 255 to a color that goes from red to blue to green to red.
func wheel(pos uint8) color.RGBA {
	switch {
	case pos < 85:
		return color.RGBA{R: 255 - pos*3, B: pos * 3, A: 255}
	case pos < 170:
		pos -= 85
		return color.RGBA{G: pos * 3, B: 255 - pos*3, A: 255}
	default:
		pos -= 170
		return color.RGBA{R: pos * 3, G: 255 - pos*3, A: 255}
	}
}

func check(name string, err error) {
	if err != nil {
		println(name, "error:", err.Error())
	}
}
