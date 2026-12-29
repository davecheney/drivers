//go:build esp32c3

package bank

import (
	"device/esp"

	"tinygo.org/x/machine/gpio"
)

// SoC is the Bank of the pins of the chip. Its flash uses pins 12 to 17, and its USB port uses 18 and 19.
type SoC struct{}

// New returns the bank of the chip.
func New() SoC { return SoC{} }

const pins = 22

// Pad functions, ESP32-C3 datasheet table 2-4. Function 1 is GPIO on each pin.
const (
	padGPIO = 1
	// Function 0 of these pins is not GPIO.
	alternatePins = 0xf<<4 | 0x3f<<12 | 3<<20
	usbPins       = 3 << 18
)

// signalGPIO in a FUNC_OUT_SEL_CFG register selects the GPIO, and not the signal of a peripheral.
// ESP32-C3 TRM 5.5.3.
const signalGPIO = 128

// Pins implements Bank.
func (SoC) Pins() int { return pins }

// Output implements Bank.
func (SoC) Output(pin uint8, p gpio.Polarity) Output { return gpio.NewPin(pin, p).Output() }

// Input implements Bank.
func (SoC) Input(pin uint8, p gpio.Polarity) Input { return gpio.NewPin(pin, p).Input() }

// State implements Bank. The level of an unused pin is always low.
func (SoC) State(pin uint8) (State, error) {
	if pin >= pins {
		panic("bank: no such pin")
	}
	mask := uint32(1) << pin
	pad := esp.IO_MUX.GPIO[pin].Get()
	function := pad & esp.IO_MUX_GPIO_MCU_SEL_Msk >> esp.IO_MUX_GPIO_MCU_SEL_Pos
	signal := esp.GPIO.FUNC_OUT_SEL_CFG[pin].Get() & esp.GPIO_FUNC_OUT_SEL_CFG_OUT_SEL_Msk

	s := State{Function: FunctionUnused, High: esp.GPIO.IN.HasBits(mask)}
	switch {
	case function > padGPIO,
		function == 0 && alternatePins&mask != 0,
		usbPins&mask != 0 && esp.USB_DEVICE.GetCONF0_USB_PAD_ENABLE() != 0,
		signal != signalGPIO:
		s.Function = FunctionAlternate
	case esp.GPIO.ENABLE.HasBits(mask):
		s.Function = FunctionOutput
	case pad&esp.IO_MUX_GPIO_FUN_IE != 0:
		s.Function = FunctionInput
	}
	return s, nil
}

// String returns the name of the bank.
func (SoC) String() string { return "ESP32-C3" }
