//go:build macropad_rp2040

// This example plays a siren with two tones on the speaker of an Adafruit MacroPad RP2040.
package main

import (
	"time"

	"tinygo.org/x/drivers/gpio"
	"tinygo.org/x/drivers/pwm"
	"tinygo.org/x/drivers/tone"
)

var (
	amplifier = gpio.NewPin(14, gpio.ActiveHigh).Output()
	speaker   = tone.Driver{Output: pwm.NewPin(16, gpio.ActiveHigh).Output()}
)

func main() {
	amplifier.Set(true)
	for {
		println("nee")
		play(tone.B5)
		println("naw")
		play(tone.A5)
	}
}

func play(note tone.Note) {
	if err := speaker.SetNote(note); err != nil {
		println("could not play the note:", err.Error())
	}
	time.Sleep(time.Second / 2)
}
