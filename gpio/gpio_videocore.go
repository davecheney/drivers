//go:build bcm2711 || bcm2837

package gpio

import (
	"device/bcm"

	"tinygo.org/x/drivers/internal/ascii"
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
	setGPIOState  = 0x00038041
	setGPIOConfig = 0x00038043

	firstLine = 128
)

// Pins implements Bank.
func (Firmware) Pins() int { return firmwarePins }

// Output implements Bank.
func (Firmware) Output(pin uint8, p Polarity) Output { return NewFirmwarePin(pin, p).Output() }

// Input implements Bank.
func (Firmware) Input(pin uint8, p Polarity) Input { return NewFirmwarePin(pin, p).Input() }

// State implements Bank.
func (Firmware) State(pin uint8) (State, error) {
	if pin >= firmwarePins {
		panic("gpio: no such pin")
	}
	// The values are the line, the direction, the polarity and two values for the pull.
	config := [11]uint32{2: getGPIOConfig, 3: 20, 5: firstLine + uint32(pin)}
	if err := bcm.Mailbox0.Property(config[:]); err != nil {
		return State{}, err
	}
	level, err := firmwareLevel(pin)
	if err != nil {
		return State{}, err
	}
	s := State{Function: FunctionInput, High: level}
	if config[6] != 0 {
		s.Function = FunctionOutput
	}
	return s, nil
}

// String returns the name of the bank.
func (Firmware) String() string { return "firmware" }

// FirmwarePin is a pin of the firmware that is not configured. Bits 0-2 are its line, and bit 7 is set for active low.
type FirmwarePin uint8

// NewFirmwarePin returns a pin and sends no message to the firmware. It panics if the pin does not exist.
func NewFirmwarePin(line uint8, p Polarity) FirmwarePin {
	if line >= firmwarePins {
		panic("gpio: no such pin")
	}
	if p == ActiveLow {
		line |= activeLow
	}
	return FirmwarePin(line)
}

// Output makes the pin an output and sets it to inactive.
func (p FirmwarePin) Output() FirmwareOutputPin {
	p.configure(1)
	return FirmwareOutputPin(p)
}

// Input makes the pin an input without a pull.
func (p FirmwarePin) Input() FirmwareInputPin {
	p.configure(0)
	return FirmwareInputPin(p)
}

func (p FirmwarePin) configure(direction uint32) {
	// The values are as for getGPIOConfig, and then the level.
	message := [12]uint32{2: setGPIOConfig, 3: 24, 5: firstLine + uint32(p&7), 6: direction}
	if p&activeLow != 0 {
		message[10] = 1
	}
	bcm.Mailbox0.Property(message[:])
}

// String returns the line and the polarity.
func (p FirmwarePin) String() string {
	s := "firmware line " + ascii.Itoa(int(p&7))
	if p&activeLow != 0 {
		return s + ", active low"
	}
	return s + ", active high"
}

// FirmwareOutputPin is an output pin of the firmware.
type FirmwareOutputPin uint8

// Set implements Output.
func (p FirmwareOutputPin) Set(active bool) {
	message := [8]uint32{2: setGPIOState, 3: 8, 5: firstLine + uint32(p&7)}
	if active != (p&activeLow != 0) {
		message[6] = 1
	}
	bcm.Mailbox0.Property(message[:])
}

// String returns the line and the polarity.
func (p FirmwareOutputPin) String() string { return FirmwarePin(p).String() }

// FirmwareInputPin is an input pin of the firmware.
type FirmwareInputPin uint8

// Get implements Input.
func (p FirmwareInputPin) Get() (active bool) {
	level, _ := firmwareLevel(uint8(p & 7))
	return level != (p&activeLow != 0)
}

// String returns the line and the polarity.
func (p FirmwareInputPin) String() string { return FirmwarePin(p).String() }

func firmwareLevel(pin uint8) (high bool, err error) {
	message := [8]uint32{2: getGPIOState, 3: 8, 5: firstLine + uint32(pin)}
	err = bcm.Mailbox0.Property(message[:])
	return message[6] != 0, err
}
