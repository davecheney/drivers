//go:build bcm2711 || bcm2837

package bank

import (
	"device/bcm"

	"tinygo.org/x/machine/gpio"
	"tinygo.org/x/machine/videocore"
)

// Firmware is the Bank of the pins that only the firmware can use, for example the LEDs.
// Its pins wait for the reply of the firmware, and Set and Get ignore an error.
type Firmware struct{}

// NewFirmware returns the bank of the firmware.
func NewFirmware() Firmware { return Firmware{} }

const firmwarePins = 8

// https://github.com/raspberrypi/linux/blob/rpi-6.12.y/include/soc/bcm2835/raspberrypi-firmware.h
const (
	getGPIOState  = 0x00030041
	getGPIOConfig = 0x00030043

	firstLine = 128
)

// Pins implements Bank.
func (Firmware) Pins() int { return firmwarePins }

// Output implements Bank.
func (Firmware) Output(pin uint8, p gpio.Polarity) Output { return videocore.NewPin(pin, p).Output() }

// Input implements Bank.
func (Firmware) Input(pin uint8, p gpio.Polarity) Input { return videocore.NewPin(pin, p).Input() }

// State implements Bank.
func (Firmware) State(pin uint8) (State, error) {
	if pin >= firmwarePins {
		panic("bank: no such pin")
	}
	// The values are the line, the direction, the polarity and two values for the pull.
	config := [11]uint32{2: getGPIOConfig, 3: 20, 5: firstLine + uint32(pin)}
	if err := bcm.Mailbox0.Property(config[:]); err != nil {
		return State{}, err
	}
	level := [8]uint32{2: getGPIOState, 3: 8, 5: firstLine + uint32(pin)}
	if err := bcm.Mailbox0.Property(level[:]); err != nil {
		return State{}, err
	}
	s := State{Function: FunctionInput, High: level[6] != 0}
	if config[6] != 0 {
		s.Function = FunctionOutput
	}
	return s, nil
}

// String returns the name of the bank.
func (Firmware) String() string { return "firmware" }
