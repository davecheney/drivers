//go:build esp32c3

package gpio

import (
	"device/esp"

	"tinygo.org/x/drivers/internal/ascii"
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
func (SoC) Output(pin uint8, p Polarity) Output { return NewPin(pin, p).Output() }

// Input implements Bank.
func (SoC) Input(pin uint8, p Polarity) Input { return NewPin(pin, p).Input() }

// State implements Bank. The level of an unused pin is always low.
func (SoC) State(pin uint8) (State, error) {
	if pin >= pins {
		panic("gpio: no such pin")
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

// setFunction connects a pin to the GPIO and enables its input. The pull does not change.
func setFunction(pin uint8) {
	esp.GPIO.FUNC_OUT_SEL_CFG[pin].Set(signalGPIO)
	esp.IO_MUX.GPIO[pin].ReplaceBits(padGPIO<<esp.IO_MUX_GPIO_MCU_SEL_Pos|esp.IO_MUX_GPIO_FUN_IE,
		esp.IO_MUX_GPIO_MCU_SEL_Msk|esp.IO_MUX_GPIO_FUN_IE, 0)
}

// ESP32C3Pin is a pin that is not configured. Bits 0-4 are the pin number, and bit 7 is set for active low.
// The types of the pins are integers because the compiler does not reduce Set to one store for a struct.
type ESP32C3Pin uint8

const activeLow = 1 << 7

// NewPin returns a pin and writes no registers. It panics if the pin does not exist.
func NewPin(number uint8, p Polarity) ESP32C3Pin {
	if number >= pins {
		panic("gpio: no such pin")
	}
	if p == ActiveLow {
		number |= activeLow
	}
	return ESP32C3Pin(number)
}

// Output makes the pin an output and sets it to inactive.
func (p ESP32C3Pin) Output() ESP32C3OutputPin {
	out := ESP32C3OutputPin(p)
	out.setup()
	return out
}

// Input makes the pin an input without a pull.
func (p ESP32C3Pin) Input() ESP32C3InputPin {
	in := ESP32C3InputPin(p)
	in.setup()
	return in
}

// String returns the pin number and the polarity.
func (p ESP32C3Pin) String() string {
	s := "GPIO" + ascii.Itoa(int(p&^activeLow))
	if p&activeLow != 0 {
		return s + ", active low"
	}
	return s + ", active high"
}

// ESP32C3OutputPin is an output pin.
type ESP32C3OutputPin uint8

// setup is separate from Output because a branch on the setup in Output
// prevents evaluation of the pin at compile time.
func (p ESP32C3OutputPin) setup() {
	offset := uint8(p &^ activeLow)
	p.Set(false)
	esp.GPIO.ENABLE_W1TS.Set(1 << offset)
	setFunction(offset)
}

// Set implements Output.
func (p ESP32C3OutputPin) Set(active bool) {
	mask := uint32(1) << (p & 31)
	if active != (p&activeLow != 0) {
		esp.GPIO.OUT_W1TS.Set(mask)
	} else {
		esp.GPIO.OUT_W1TC.Set(mask)
	}
}

// String returns the pin number and the polarity.
func (p ESP32C3OutputPin) String() string { return ESP32C3Pin(p).String() }

// ESP32C3InputPin is an input pin.
type ESP32C3InputPin uint8

func (p ESP32C3InputPin) setup() {
	offset := uint8(p &^ activeLow)
	esp.GPIO.ENABLE_W1TC.Set(1 << offset)
	esp.IO_MUX.GPIO[offset].ClearBits(esp.IO_MUX_GPIO_FUN_WPU | esp.IO_MUX_GPIO_FUN_WPD)
	setFunction(offset)
}

// Get implements Input.
func (p ESP32C3InputPin) Get() (active bool) {
	return esp.GPIO.IN.HasBits(1<<(p&31)) != (p&activeLow != 0)
}

// String returns the pin number and the polarity.
func (p ESP32C3InputPin) String() string { return ESP32C3Pin(p).String() }
