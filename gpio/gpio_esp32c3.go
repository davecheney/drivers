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
func (SoC) Output(pin uint8, p Polarity) Output { return NewOutput(pin, p) }

// Input implements Bank. It does not change the pull of the pin.
func (SoC) Input(pin uint8, p Polarity) Input {
	in := InputPin(pin)
	if p == ActiveLow {
		in |= InputPin(activeLow)
	}
	in.setup()
	return in
}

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

// OutputPin is an output pin. Bits 0-4 are the pin number, and bit 7 is set for active low.
// It is an integer because the compiler does not reduce Set to one store for a struct.
type OutputPin uint8

const activeLow OutputPin = 1 << 7

// NewOutput enables an output pin and sets it to inactive. It panics if the pin does not exist.
func NewOutput(offset uint8, p Polarity) OutputPin {
	pin := OutputPin(offset)
	if p == ActiveLow {
		pin |= activeLow
	}
	pin.setup()
	return pin
}

// setup is separate from NewOutput because a branch on the setup in NewOutput
// prevents evaluation of the pin at compile time.
func (p OutputPin) setup() {
	offset := uint8(p &^ activeLow)
	if offset >= pins {
		panic("gpio: no such pin")
	}
	p.Set(false)
	esp.GPIO.ENABLE_W1TS.Set(1 << offset)
	setFunction(offset)
}

// Set implements Output.
func (p OutputPin) Set(active bool) {
	mask := uint32(1) << (p & 31)
	if active != (p&activeLow != 0) {
		esp.GPIO.OUT_W1TS.Set(mask)
	} else {
		esp.GPIO.OUT_W1TC.Set(mask)
	}
}

// String returns the pin number and the polarity.
func (p OutputPin) String() string {
	s := "GPIO" + ascii.Itoa(int(p&^activeLow))
	if p&activeLow != 0 {
		return s + ", active low"
	}
	return s + ", active high"
}

// InputPin is an input pin, with the same bits as OutputPin.
type InputPin uint8

func (p InputPin) setup() {
	offset := uint8(p &^ InputPin(activeLow))
	if offset >= pins {
		panic("gpio: no such pin")
	}
	esp.GPIO.ENABLE_W1TC.Set(1 << offset)
	setFunction(offset)
}

// Get implements Input.
func (p InputPin) Get() (active bool) {
	return esp.GPIO.IN.HasBits(1<<(p&31)) != (p&InputPin(activeLow) != 0)
}

// String returns the pin number and the polarity.
func (p InputPin) String() string { return OutputPin(p).String() }
