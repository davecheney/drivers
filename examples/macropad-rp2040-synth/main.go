//go:build macropad_rp2040

// This example turns the Adafruit MacroPad RP2040 into a small synthesizer.
// Each key plays a note, the encoder selects the octave, and a press of the
// encoder turns the sound on or off.
package main

import (
	"device/rp"
	"image/color"
	"machine"
	"strconv"
	"time"

	"tinygo.org/x/drivers/pwm"
	"tinygo.org/x/drivers/tone"
	"tinygo.org/x/drivers/ws2812"
	"tinygo.org/x/machine/encoders"
	"tinygo.org/x/machine/gpio"
	"tinygo.org/x/machine/i2c"
	"tinygo.org/x/machine/spi"
	"tinygo.org/x/machine/ssd1306"
	"tinygo.org/x/tinyfont"
	"tinygo.org/x/tinyfont/freesans"
	"tinygo.org/x/tinyfont/proggy"
)

const (
	numKeys   = 12
	minOctave = 1
	maxOctave = 7
	idleGlow  = 16
	noKey     = -1
)

var (
	on = color.RGBA{R: 255, G: 255, B: 255, A: 255}

	noteNames = [numKeys]string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}

	screen = &ssd1306.Driver{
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

	knob = &encoders.Quadrature{
		A: gpio.NewPin(17, gpio.ActiveLow).InputPullUp(),
		B: gpio.NewPin(18, gpio.ActiveLow).InputPullUp(),
	}
)

type synth struct {
	held    [numKeys]bool
	glow    [numKeys]uint8
	active  int
	octave  int
	muted   bool
	playing tone.Note
}

func main() {
	if err := screen.Start(); err != nil {
		println("could not start the display:", err.Error())
	}
	if err := knob.Start(); err != nil {
		println("could not start the encoder:", err.Error())
	}

	machine.NEOPIXEL.Configure(machine.PinConfig{Mode: machine.PinOutput})
	leds := ws2812.NewWS2812(machine.NEOPIXEL)

	amplifier.Set(true)

	devices := countI2C()
	println("I2C devices:", devices)

	s := synth{active: noKey, octave: 4}
	knob.SetPosition(s.octave)

	var frame [numKeys]color.RGBA
	wasPressed := false
	for {
		pressed := button.Get()
		if pressed && !wasPressed {
			s.muted = !s.muted
		}
		wasPressed = pressed

		s.readKnob()
		s.readKeys()
		s.play()

		for i := range frame {
			frame[i] = scale(hue(i*768/numKeys), s.glow[i])
		}
		leds.WriteColors(frame[:])
		s.draw(devices)

		time.Sleep(10 * time.Millisecond)
	}
}

// newKeys returns the keys, from left to right and from top to bottom. They are on GP1 to GP12.
func newKeys() (keys [numKeys]gpio.InputPin) {
	for i := range keys {
		keys[i] = gpio.NewPin(uint8(i+1), gpio.ActiveLow).InputPullUp()
	}
	return keys
}

func (s *synth) readKnob() {
	position := knob.Position()
	s.octave = min(max(position, minOctave), maxOctave)
	if s.octave != position {
		knob.SetPosition(s.octave)
	}
}

// readKeys makes the most recently pressed key the active one.
func (s *synth) readKeys() {
	for i := range s.held {
		down := keys[i].Get()
		if down && !s.held[i] {
			s.active = i
		}
		s.held[i] = down

		if down {
			s.glow[i] = 255
		} else if s.glow[i] > idleGlow {
			s.glow[i] -= (s.glow[i]-idleGlow)/16 + 1
		} else {
			s.glow[i] = idleGlow
		}
	}

	if s.active != noKey && !s.held[s.active] {
		s.active = noKey
		for i, down := range s.held {
			if down {
				s.active = i
			}
		}
	}
}

func (s *synth) play() {
	var note tone.Note
	if s.active != noKey && !s.muted {
		note = tone.C1 + tone.Note((s.octave-1)*12+s.active)
	}
	if note != s.playing {
		if err := speaker.SetNote(note); err != nil {
			println("could not play the note:", err.Error())
		}
		s.playing = note
	}
}

func (s *synth) draw(devices int) {
	screen.ClearBuffer()

	name := "--"
	if s.active != noKey {
		name = noteNames[s.active] + strconv.Itoa(s.octave)
	}
	tinyfont.WriteLine(screen, &freesans.Bold18pt7b, 0, 28, name, on)

	sound := "Sound on"
	if s.muted {
		sound = "Sound off"
	}
	tinyfont.WriteLine(screen, &proggy.TinySZ8pt7b, 0, 42, "Octave "+strconv.Itoa(s.octave), on)
	tinyfont.WriteLine(screen, &proggy.TinySZ8pt7b, 0, 52, sound, on)
	tinyfont.WriteLine(screen, &proggy.TinySZ8pt7b, 0, 62, "I2C devices "+strconv.Itoa(devices), on)

	for i, down := range s.held {
		drawKey(int16(82+i%3*16), int16(i/3*16), down)
	}
	screen.Display()
}

// drawKey draws a 14 pixel square, filled when the key is down.
func drawKey(left, top int16, down bool) {
	const last = 13
	for y := int16(0); y <= last; y++ {
		for x := int16(0); x <= last; x++ {
			if down || x == 0 || y == 0 || x == last || y == last {
				screen.SetPixel(left+x, top+y, on)
			}
		}
	}
}

// countI2C counts the devices that acknowledge their address on the STEMMA QT port.
func countI2C() int {
	count := 0
	for addr := uint8(0x08); addr < 0x78; addr++ {
		if stemma.Transfer(addr, nil, nil, nil) == nil {
			count++
		}
	}
	return count
}

// hue returns a saturated color for an angle from 0 to 767.
func hue(angle int) color.RGBA {
	return color.RGBA{
		R: ramp(angle),
		G: ramp((angle + 512) % 768),
		B: ramp((angle + 256) % 768),
		A: 255,
	}
}

// ramp is brightest at 0 and falls to zero 256 steps away.
func ramp(angle int) uint8 {
	return uint8(max(255-min(angle, 768-angle), 0))
}

func scale(c color.RGBA, level uint8) color.RGBA {
	c.R = uint8(uint16(c.R) * uint16(level) / 255)
	c.G = uint8(uint16(c.G) * uint16(level) / 255)
	c.B = uint8(uint16(c.B) * uint16(level) / 255)
	return c
}
