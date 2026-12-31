# New driver model

Status: draft 54, 2026-12-31. This is the design for the `ndm` branch. The USB host code and its design are in `tinygo.org/x/machine`. The other packages will move there too, one at a time. `gpio`, `spi`, `i2c`, `st7789`, `ssd1306` and `encoders` are there now.

| Package | State |
|---|---|
| `gpio` | In `tinygo.org/x/machine/gpio`. The pins of the Raspberry Pi firmware are in `tinygo.org/x/machine/videocore` |
| `i2c` | In `tinygo.org/x/machine/i2c`. RP2040, RP2350, AM335x and ESP32-C3 controllers, and a bus in software |
| `mcp23017`, `ft2232h` | In `tinygo.org/x/machine`. The pins of an I2C expander and of a USB device, for any driver that uses pins. `ft2232h` also has an SPI bus |
| `repl` | `Output`, `SPI`, `I2C` and `Display` commands |
| `spi` | In `tinygo.org/x/machine/spi`. RP2040, RP2350, ATmega328P and AM335x controllers, a bus in software, and `Do` |
| `pwm` | RP2040 pins |
| `tone` | Uses `pwm.Output` |
| `st7735` | Uses `spi.Conn` and output pins |
| `st7789` | In `tinygo.org/x/machine/st7789` |
| `tmp102` | Uses `i2c.Conn` |
| `ssd1306` | In `tinygo.org/x/machine/ssd1306` |
| `dma` | Buffers for the BCM283x |
| `encoders` | In `tinygo.org/x/machine/encoders` |
| `sdhcd` | The SDHCI controller of the BCM283x, and the registers and data of SDIO devices. See [SDIO](#sdio) |
| `cyw43` | The BCM43430 Wi-Fi chip, with WPA2 and open networks. See [SDIO](#sdio) |
| `sdcard`, `block` | Design only, not agreed, on hold. See [Storage](#storage) |
| `framebuffer` | The BCM283x and the BCM2711 |

## Goal

This design has six parts. The driver parts use the same rules for construction and `Start`.

- **A GPIO output pin** is the small proof. It shows that a driver behind an interface can cost the same as `machine.Pin`.
- **An SPI bus with an ST7735 display** shows how a device uses a bus.
- **An I2C bus with a TMP102 temperature sensor** shows a bus where each transfer is a complete transaction.
- **A REPL** operates the devices from a serial terminal, for experiments.
- **An SD card** shows a device that a program opens at run time.
- **A framebuffer** shows a device that is only memory.

The GPIO, SPI and I2C parts use the RP2040.

## Package rule

**A package is a class of device, as a uclass in U-Boot.** For example, `gpio`, `spi` and `i2c`.

- **The package has the interface of the class and its helpers.** These are available for all targets.
- **Each other file is a driver for that class.** For example, `spi/pl022_rp2040.go` contains `spi.NewPL022`.
- **Build tags select the drivers.** `spi.NewPL022` is available only for a chip that has this controller.

## Methods and functions

**An interface contains only the methods that each driver must write.** Everything that uses only those methods is a function in the package of the class.

- `i2c.Bus` has `Transfer`. `i2c.ReadRegister` and `i2c.WriteRegister` are functions.
- `spi.Bus` has the transfer methods. `spi.Do` is a function.
- U-Boot has the same division. A driver supplies `struct blk_ops`, and callers use `blk_read`.

A new helper then operates with all drivers, and no driver changes.

**The consumer defines the interface.** Code that uses a value names only the methods that it calls, usually in an inline interface. It does not import a package to get an interface.

- `st7789` needs a pin with `Set`. The pin can be on the chip or on an I2C expander.
- `examples/lorenz` needs a display with `Size`, `SetPixel` and `Display`. It does not import `drivers.Displayer`.
- A constructor returns a concrete type, so each consumer can select the methods that it needs.

An interface of a class, for example `spi.Bus`, is for the drivers of that class. It is the list of methods that each driver must write.

## Constraints

These apply to the Raspberry Pi and the BeagleBone Black.

- **There are no interrupt handlers on these targets.** The driver must poll.
- **BCM2835 has no goroutines.** The API must work from one loop.
- **The program inherits its cache and MMU settings from U-Boot.** DMA buffers need cache maintenance.

## Construction

**A reference to a device is a reference to a fully configured device.** The configuration is part of the value, and there is no `Configure` method.

**A device is an instance of a driver.** The type of a driver is `Driver`, for example `st7789.Driver`.

A program constructs a device with a struct literal, or with a helper that returns the value.

- **Construction does not wait or transfer data.** A helper has no error result.
- **The definition of a pin does not write registers.** A file for a board can then define all the pins of the board.
- **The definition of a bus configures the pins that it receives.** The controller starts on the first transfer.
- **The definition of a device sets up its pins.** A program defines only the devices that it uses. See [Pins in a device](#pins-in-a-device).
- **An incorrect pin number is an error in the source,** and the helper panics.
- **A required value is a parameter of a helper.** Go accepts a literal with missing fields, so a literal alone cannot enforce a required value.
- **An optional value is an exported field.** Its zero value is a documented default.
- **State is in fields that are not exported.** Their zero value is correct.

A constructor of a controller has no parameters if the chip has one controller. The build tags then select its address. `sdhcd.NewSDHCI` is an example.

## Start

A device has a `Start` method only if its setup waits, transfers data or can fail at run time.

`Start() error` operates the hardware for the first time. It has no parameters, because the value already contains the configuration.

```go
func main() {
	if err := display.Start(); err != nil {
		println(err.Error())
		return
	}
	...
}
```

## DMA buffers

A device with its own DMA engine needs memory that it can share with the program.

```go
func NewBuffer(size int) *Buffer

func (b *Buffer) Bytes() []byte
func (b *Buffer) Address() uint32
func (b *Buffer) Flush(n int)
func (b *Buffer) Invalidate(n int)
```

- **The buffer contains only whole cache lines.** Otherwise, `Invalidate` can remove data of other variables from the cache.
- **`Address` returns the address on the bus of the device.** It is different from the address in the program on the BCM283x.
- **DMA channels are not in this package yet.** They will come with the first driver that needs one, for example SPI.

## GPIO pin

A pin describes the properties of a GPIO pin: its bank or port, its index and its polarity. It does not operate the pin.

A method configures the pin, for example `Output`, `Input` or `InputPullUp`. It returns a new value, which operates the pin in its configured state. Another call of such a method configures the pin again, and the program then uses the new value.

```go
// In a file for the board. This writes no registers.
var LED = gpio.NewPin(25, gpio.ActiveHigh)

// In a program.
led := LED.Output()
led.Set(true)
```

There are two rules:

1. **An operation on a GPIO pin of the chip compiles to one volatile register operation.** Without this, the design cannot replace `machine.Pin`.
2. **The definition of a pin does not write registers.** A file for a board can then define all the pins of the board.

The details are:

- **`NewPin` panics if the chip does not have that pin number.**
- **`Pin` has no `Set` and no `Get`.** They are methods of the result of `Output` or `Input`. A program that does not set up its pin does not compile.
- **`Output` sets the pin to inactive, then enables the output.**
- **`Set(true)` makes the signal active.** For an active-low pin, that is a low level. The code that uses the pin does not need to know the polarity. `machine.Pin.Set(true)` means a high level, so an existing driver must change when it receives an output of `gpio`.
- **A method for a feature exists only on a chip that has the feature.** An example is `InputPullUp`. On a chip without pull-ups, a program that calls it does not compile.
- **There is no ownership check.** U-Boot records the owner of each pin, because its device tree and its shell select pins at run time. A TinyGo program names its pins in its source. `machine.Pin` has no check either.

### Pins in a device

A device receives pins that are already configured. The program configures them in the definition of the device.

```go
var display = &st7789.Driver{
	DC: gpio.NewPin(20, gpio.ActiveHigh).Output(),
	...
}
```

- **The driver does not configure a pin.** So it does not need to know the type of the pin, or if the board has an external pull-up.
- **An optional pin is `nil` or `gpio.NoPin`** if the board does not have it. `NoPin` is connected to nothing, so a driver does not need to check for it.
- **The CS pins of all the devices are inactive before `main` runs,** if the devices are package variables. The CS pin of a device that the program does not define is not configured. This is the same with `machine.Pin`. A program can call `Output` on such a pin.

**The definition of a device activates its pins, also if the program does not use the device.** So a file for a board defines pins, and the program defines the buses and the devices.

Programs do this today. I counted the 206 example programs of `x/drivers`:

| Source of the external device | Programs |
|---|---|
| The program defines it | 179 |
| A function returns the device of the board, for example `probe.Probe` | 24 |
| A package variable | 1 |
| The program has no external device | 3 |

One program is in two rows. The `machine` package defines only devices that are part of the chip. If a package supplies an external device of a board, it uses a function.

```go
var display *st7789.Driver

func Display() *st7789.Driver {
	if display == nil {
		display = &st7789.Driver{...}
	}
	return display
}
```

- **The device is active only if the program calls the function.** If not, the function is not in the program.
- **The function stores the device, and returns the same one each time.** `sync.OnceValue` does this too, but adds 1624 bytes of flash on the `pico` and 5141 on the `arduino`.
- **`Set` in the driver is then not one operation,** because the program makes the device at run time. This is also true if the function does not store the device. For a display this has little effect, because the SPI transfers use most of the time.

### Types of pins

A `gpio.Pin` is a pin of the chip. A pin of the firmware of a Raspberry Pi, or of an I2C expander, has its own types in the package of that device.

```go
func (p gpio.Pin) Output() gpio.OutputPin
func (p videocore.Pin) Output() videocore.OutputPin
```

- **The pin is opaque.** It is a struct with one integer, which contains the number, the bank, the polarity and a bit for a valid pin.
- **`NewPin`, `Output` and `Input` return concrete types.** The code that uses a value defines the interface that it needs. For `DC`, this is an interface with only `Set`.
- **That interface is an alias,** `type output = interface{ Set(active bool) }`. Each package then uses the same type. With a type for each package, `examples/st7735` is 112 bytes larger.
- **`bank.Output` and `bank.Input` are for the REPL,** because it selects a pin at run time.
- **A pin of the chip contains no pointer,** so it is not a root of the garbage collector. Only a pin of an expander contains a pointer to its device.
- **The value that operates a pin must not be larger than a pointer.** If it is larger, its conversion to an interface at run time allocates memory.

### Change of direction

A program can use one pin as an output and then as an input. It retains the pin, and calls `Output` or `Input` for each change. A keypad without diodes needs this.

```go
row.Output().Set(true)
...
in := row.Input()
```

After `Input`, the program must not use an earlier result of `Output`. The compiler does not detect this.

**`Input` turns the pull off.** The state of the pin then does not depend on an earlier `InputPullUp`, on U-Boot or on the reset value. `machine.PinInput` does the same on the RP2040. `Get` remains one read of a register.

I compiled a program with one input. The cost occurs once, during the setup:

| Target | Flash, before and after | Added work |
|---|---|---|
| `pico` | 9536, 9536 | One change of a register. The alignment of the program contains the instructions |
| `xiao-esp32c3` | 5236, 5260 | One change of a register |
| `beaglebone-black` | 4092, 4104 | One change of a register |
| `raspberrypi-4b` | 364, 376 | One change of a register |
| `raspberrypi-3b` | 364, 476 | Four writes, and two waits of 10 µs |
| `raspberrypi-zero-w` | 564, 676 | The same |

The older Raspberry Pi chips need the two waits, BCM2835 ARM Peripherals section 6.1. A Raspberry Pi firmware pin has no added cost, because its message always contains the pull.

### Result

I compiled a driver with one pin, and a method that only calls `Set(true)`. The table has the number of instructions of this method, with the return.

| The field of the driver | `pico` | `arduino` |
|---|---|---|
| A `machine.Pin` | 5 | 2 |
| The result of `NewOutput`, as in the previous code | 5 | 2 |
| The result of `NewPin(...).Output()` | 5 | 2 |
| A pin that `Start` configures. `Start` stores the concrete result in a second field | 9 | 15 |
| The same, and the second field is an interface | 17 | 24 |

- **In the first three rows, `Set` is one store on the `pico`, and one `sbi` instruction on the `arduino`.** The field does not change after the definition of the device, so the compiler knows the pin. An interface does not prevent this.
- **A driver must not store the result of `Output` in `Start`.** The compiler then does not know the pin, and the method decodes it at run time. On the ATmega328P, the operation is also not atomic. The cause is the store at run time and not the interface.
- **A pin of a different type in the same program does not change the first three rows.**
- **Two devices that share a driver decode their pins at run time.** The same occurs with `machine.Pin`, because one method operates two pins.
- **The program for the `pico` is byte-identical** with `NewOutput` and with `NewPin(...).Output()`.

`TestOutputOneStore` checks the first rule for a pin in a variable and for a pin in a device. `TestPinWritesNoRegisters` checks the second rule. It compares a program that defines two pins with a program that does not. Both tests are in `tinygo.org/x/machine/gpio`.

### Pins of an expander

- **A pin of an expander can be in a package variable.** Its `Output` uses the I2C bus before `main` runs. This works with the MCP23017 on a Raspberry Pi Pico.

### Banks

`bank.Bank` in `repl/bank` is for the REPL, which selects pins at run time. `Output` and `Input` of a bank use the same setup as the methods of a pin.

- **`State` reads the function and the level of a pin,** and does not change the pin. The REPL uses it to show all the pins.
- **The AM335x has four banks of 32 pins.** `New(1)` returns bank 1, and its pin 21 is GPIO1_21 in the documents of the chip. For `NewPin`, the number is 32 for each bank plus the pin, so GPIO1_21 is 53.
- **The RP2350A has one bank of 30 pins, and the RP2350B has 48.** `NewPin` panics for a pin that the chip does not have.
- **The ESP32-C3 has one bank of 22 pins.** `State` shows the pins of the flash and the USB port as pins of another device.
- **The Raspberry Pi 3B has two banks.** `NewFirmware` returns the second one. `videocore.NewPin` returns one of its pins. Its 8 lines are on a chip that only the firmware can use, so each operation is a mailbox message. The two LEDs are on lines 2 and 7.
- **The ATmega328P does not have a bank yet.**

A logic analyser showed the correct pulses from the REPL, with the last pin as active low: GPIO17, 27, 22 and 23 of a Raspberry Pi 3B, and GP2 to GP5 of a Pico.

### Open-drain pins

```go
wire := gpio.NewPin(6, gpio.ActiveLow).OpenDrain()
wire.Pull(true)      // pull the wire low
low := wire.IsLow() // true if this pin or a device pulls it low
```

The I2C bus in software needs pins that it can pull low, release and read. `OpenDrain` releases the pin and enables its pull-up. It does not use the polarity, because only a low level is active on such a wire.

On the RP2040 and the RP2350, `InputPullUp` returns an input pin for a switch to ground. The ATmega328P has no inputs. There are no other pulls.

### Pin interrupts

The RP2040 is the first chip, and the rotary encoder in `encoders` is the first device.

The result of `Input` has one more method on a chip with pin interrupts. A driver that needs it defines an interface with these methods.

```go
type interrupt interface {
	Get() (active bool)

	// OnChange selects the function to call, or none if it is nil.
	// The function runs in an interrupt handler.
	OnChange(handler func(active bool)) error
}
```

`machine.Pin.SetInterrupt` had three users in this repository, and none of them needs to select an edge. The infrared receiver and `sx126x` still use it.

| Driver | Changes that it uses | Work in the handler |
|---|---|---|
| Rotary encoder | Both | Reads two pins and changes a count |
| Infrared receiver | Both | Measures the time from the last change |
| `sx126x` radio | To active | Tells the main code to read the radio, because the handler must not use SPI |

- **There are no constants for the edges.** The handler receives the new state of the signal, and can ignore one of the two.
- **`active` includes the polarity.** For a button to ground, `true` means that a person presses it. With `machine.Pin`, this is `PinFalling`.
- **There is no new constructor.** The input pin of the RP2040 receives the method. On a chip without pin interrupts, the pin does not have it, and a program that needs it does not compile.
- **The driver of the device calls `OnChange` in its `Start`.** The program only supplies the pins:

```go
var knob = &encoders.Quadrature{
	A: gpio.NewPin(17, gpio.ActiveLow).InputPullUp(),
	B: gpio.NewPin(18, gpio.ActiveLow).InputPullUp(),
}
```

The program calls `InputPullUp`, because the switches of an encoder connect the pins to ground. On a board with external resistors, it calls `Input`.

- **The handler is not a parameter of the constructor.** It is a method of the device that contains the pin, and Go reports an initialization cycle. A change could also occur before the device is ready.
- **`OnChange` returns an error,** because a chip can have fewer interrupt channels than pins. The nRF52 has 8.
- **A handler must not wait, allocate memory or use a bus.** It records the change, and the main code does the work.

The limits are:

- **The Raspberry Pi and the BeagleBone Black do not have it.** TinyGo has no interrupt handlers for them, so their drivers poll.
- **A program cannot use `OnChange` and `machine.Pin.SetInterrupt` on the same chip.** TinyGo accepts only one handler for each interrupt.
- **A short pulse can end before the handler reads the pin.** The handler then receives only the last state.

U-Boot has no interrupts in its GPIO class.

The core that calls `OnChange` runs the handler, as in `machine`.

## PWM

```go
type Output interface {
	Set(period, active time.Duration) error
}

var Speaker = tone.Driver{Output: pwm.NewPin(16, gpio.ActiveHigh).Output()}
```

`set_config` in the PWM class of U-Boot has the same two values. `machine` gives a program the counter, its channels and its `Top`, and each driver must then calculate the level.

- **A `pwm.Output` is one pin,** with a polarity as in `gpio`. The pin selects the counter, so the program does not name it. As in `gpio`, `NewPin` writes no registers and `Output` configures the pin.
- **`Output` sets the pin to inactive,** so an amplifier or a motor stays off until the first `Set`.
- **An active time of zero stops the signal, and the period has no effect.** An active time that is not less than the period makes the signal constantly active.
- **An impossible period returns an error, and the signal does not change.** At 200 MHz, the maximum is 83 ms.
- **Two pins can share a counter.** On the RP2040, an even pin and the next pin do, and also the pins with a number that is 16 higher. The last period applies to all of them, without an error.
- **`Set` does divisions of 64 bits.** This is acceptable for tones, servos and lights, but not for each sample of a sound.

A program on the MacroPad measured its own pin. The periods from 100 us to 20 ms were correct to 0.001 %, for both polarities.

## SPI

### The problem

`machine.SPI` contains four things that belong to different owners:

| Part | Location now | Owner |
|---|---|---|
| Register bank | `SPI.Bus` | The chip |
| Code that operates it | `Configure`, `Tx`, `Transfer` | The controller driver |
| SCK, SDO and SDI pins | `SPIConfig` | The board |
| Clock speed and mode | `SPIConfig` | The device on the bus |

- **The speed and the mode apply to the whole bus.** Two devices with different modes cannot share it, unless the program configures it again for each one.
- **There is no transaction.** Each driver must set its own CS pin. The upstream `st7735` stores its CS pin and never sets it.

### The parts

A bus and its controller are one value, because one controller drives one set of wires. Each device has its own `Conn` to the bus.

```go
var SPI0 spi.Bus = spi.NewPL022(rp.SPI0,
	gpio.NewPin(18, gpio.ActiveHigh).WithFunction(gpio.FunctionSPI).Output(), // SCK
	gpio.NewPin(19, gpio.ActiveHigh).WithFunction(gpio.FunctionSPI).Output(), // SDO
	gpio.NewPin(16, gpio.ActiveHigh).WithFunction(gpio.FunctionSPI).Input(),  // SDI
)

var Display = &st7735.Driver{
	Conn: spi.Conn{
		Bus:       SPI0,
		CS:        gpio.NewPin(17, gpio.ActiveLow).Output(),
		Frequency: 8_000_000,
	},
	DC:    gpio.NewPin(20, gpio.ActiveHigh).Output(),
	Reset: gpio.NewPin(21, gpio.ActiveLow).Output(),
}
```

- **`spi.Bus` is an interface.** The controller driver for each chip implements it. A bit-banged bus and a fake for tests can implement it too.
- **The pins are parameters of a helper,** because they are required. SDO or SDI is `nil` if the board does not have the wire.
- **The program configures the pins, as for a device.** The bus names only what it needs: SCK and SDO have `Set`, and SDI has `Get`. A bus in software can have the same parameters, and its pins can be on an I2C expander.
- **`WithFunction` connects a pin to a controller of the chip.** It writes no registers. `Output` or `Input` selects the function last, because the RP2350 connects the pad at that time.
- **An incorrect pin gives no error.** The bus does not know the number of a pin, so it cannot compare it with the pins of the controller.
- **`spi.Conn` contains what is specific to one device:** its CS pin and maximum clock speed.
- **The mode is a property of the device chip.** The device driver passes it to `Do`. A driver has a `Mode` field only if its modules differ, as for `st7789`.

### Transactions

A device can only transfer data in a transaction.

```go
func Do[T any](c *Conn, mode Mode, arg T, fn func(tx Tx, arg T) error) error
```

`Do` performs these steps:

1. Start the bus if it is not started.
2. Apply the speed and the mode of this device.
3. Make CS active.
4. Call `fn`.
5. Make CS inactive, also when `fn` returns an error.

`Do` returns the first error. If step 1 or 2 fails, it does not make CS active or call `fn`.

```go
d.data = pixels
err := spi.Do(&d.Conn, spi.Mode0, d, func(tx spi.Tx, d *Driver) error {
	d.DC.Set(false)
	if err := tx.Write(d.cmd[:]); err != nil {
		return err
	}
	d.DC.Set(true)
	return tx.Write(d.data)
})
```

- **`Do` is a helper of the bus class,** as U-Boot has helpers in each uclass. A bus only implements `Bus`, and the transaction rules are in one place.
- **`fn` receives its data as an argument, and captures nothing.** `Do` is a function and not a method, because a Go method cannot have a type parameter.
- **`Conn` has no transfer method of its own.** Only `fn` receives a `Tx`, so a driver cannot transfer data without a transaction.
- **A transfer returns after the last bit is sent.** If it returned earlier, `Do` would make CS inactive too soon.
- **There is no lock.** If a program needs one, its place is in `Do`.

I measured three forms on the RP2040 at `-opt=z`. The program sends a display command and reads a sensor register.

| Form | Allocations, display and sensor | Flash |
|---|---|---|
| `conn.Do(mode, fn)`, where `fn` captures variables | 4 and 3 | 7112 |
| `spi.Do(&conn, mode, arg, fn)` | 0 and 0 | 6952 |
| `conn.Begin(mode)` and `conn.End()` | 0 and 0 | 7000 |

With `Begin` and `End`, a driver can forget to make CS inactive.

### Start

`spi.Bus` has no `Start` method, and the program does not start the bus. The first device that uses a shared bus starts it, so the order of the devices is not important.

This is possible because a transaction is long, and one more check has a small cost.

A CS pin that is a package variable is inactive before `main` runs. So a device on a shared bus cannot respond to a transfer for another device.

`st7735` retains `Start`. Its setup sleeps for more than one second, and the program must select when that occurs.

### Not solved

- **SD cards.** They need clock pulses with CS inactive when they start, and `Do` does not permit that.

### ST7735

`st7735.Driver` is the first driver that uses `Conn`. All its configuration is in exported fields, and a zero size means the default of the model.

- **Each drawing operation is one transaction.** It contains the window commands and all pixels.
- **Drawing does not allocate memory.** `Start` allocates a buffer for one line.
- **All methods return the errors of the bus,** except `SetPixel`, because `drivers.Displayer` has no result for it.
- **The cost is small.** The test pattern uses 8676 bytes of flash at `-opt=z`, against 8112 with the upstream driver and `machine.SPI`.
- **The scroll methods are not in this version.** The upstream code has a note that they are broken.

### ST7789

The driver is in `tinygo.org/x/machine/st7789`. It has the same structure as `st7735.Driver`, and fields for the frame rate, the vertical sync and the gamma.

- **It has only the 16-bit format,** and does not use the `pixel` package. `DrawBitmap` names the two methods that it needs from an image, so it accepts a `pixel.Image` in the format `RGB565BE`.
- **`Rotation` is a `uint8`,** and the constants are in the package of the driver. Each controller supports different rotations.
- **Without a CS pin, the mode is not clear.** With CS, a Display HAT Mini operates in mode 0 and in mode 3. With CS always active, one test program showed a picture in mode 3, and `lorenz` did not.
- **It sends the same bytes as the upstream driver.** I compared 16 combinations of rotation, size and offset. The one difference is a window command without effect, which the new driver does not send.
- **`Sync` returns an error if the display does not report its scan line.** The upstream driver does not return in that case, for example if the bus has no SDI wire.
- **`SetColorFormat` is not in this version.** It prevents correct drawing.
- **`ColumnOffset` and `RowOffset` have no effect with `Rotation0`,** as in the upstream driver. A panel that is not at the start of the memory in that rotation does not display correctly.

`st7735` and `st7789` contain the same code for windows and drawing. A helper for this class of display can replace both copies, after both drivers operate on hardware.

## I2C

`machine.I2C` has the same problem as `machine.SPI`: it contains the registers, the driver, the pins and the speed.

```go
var I2C0 i2c.Bus = i2c.NewDesignWare(rp.I2C0,
	gpio.NewPin(4, gpio.ActiveLow).WithFunction(gpio.FunctionI2C).OpenDrain(), // SDA
	gpio.NewPin(5, gpio.ActiveLow).WithFunction(gpio.FunctionI2C).OpenDrain(), // SCL
	400_000) // maximum speed

var Temp = &tmp102.Driver{Conn: i2c.Conn{Bus: I2C0, Address: tmp102.Address}}

type Bus interface {
	Transfer(address uint8, prefix, w, r []byte) error
}
```

- **The speed belongs to the bus.** Each device sees all clock pulses, so the slowest device sets the limit. In SPI, the speed belongs to the device.
- **The address belongs to the device,** and is in its `Conn`.
- **There is no `Do`.** One `Transfer` is a complete transaction, from the start condition to the stop condition.
- **`prefix` is a register number or a command.** `Transfer` writes `prefix` and `w` as one message. Without `prefix`, a driver must copy both into one buffer.
- **`ReadRegister` and `WriteRegister` are helpers of the class.** They do not allocate memory.
- **There is no `Start`.** The first transfer starts the bus, as for SPI. An impossible speed returns an error from that transfer. As for SPI, an incorrect pin gives no error.
- **A reserved address returns an error.** This includes zero, so a `Conn` without an address does not send a general call.
- **A transfer without data sends only the address of a write.** The result is nil or `ErrNoDevice`, and the device receives no data. This finds a device that does not accept reads, and a read of one byte does not.
- **Each transfer has a timeout.** After a timeout, the DesignWare driver resets the controller before the next transfer.

There are four buses:

| Constructor | Pins |
|---|---|
| `NewDesignWare` | Open-drain pins with `FunctionI2C`. The RP2040 and the RP2350 have this controller |
| `NewAM335x` | The fixed pins of bus 0, 1 or 2 |
| `NewESP32C3` | Open-drain pins with `FunctionI2CSDA` and `FunctionI2CSCL`. Any two pins, except those of the flash and the USB port |
| `NewBitBang` | Any two pins that can pull a wire low, release it and read it |

The DesignWare controller and the controller of the AM335x cannot send an address without data. For such a transfer, these drivers use the bus in software on the same wires.

- **On the RP2040 and the RP2350, the pins stay connected to the controller.** `Pull` of an open-drain pin overrides the output enable of the pin with one register write. So `NewDesignWare` and `NewBitBang` need the same from a pin, and the controller needs no reset.
- **The ABORT bit of the controller is not an alternative.** At 20 kHz and 100 kHz, the controller always sent a data byte after an acknowledged address.
- **On the AM335x, the pins change to GPIO.** The driver starts the controller again before the next transfer.

On an Adafruit MacroPad RP2040, a scan finds devices at `21` and `26`. The device at `21` does not accept reads. A test with 24000 transfers, with and without data, had no errors at 100 kHz and at 400 kHz. This was before the pins stayed connected to the controller.

On a Waveshare RP2350-PiZero, the present driver finds two devices at the same addresses, `21` and `26`. In a mix of scans and reads for 5 seconds at each speed, 100 kHz and 400 kHz, only the reads of the device at `21` failed. A logic analyser shows that a scan sends the address, a stop and no data.

On a BeagleBone Black, `NewAM335x(0, 400_000)` finds the same devices as U-Boot, and reads the same data from the EEPROM.

On a XIAO ESP32-C3, `NewESP32C3` with D4 and D5 finds an SSD1306 display at address 3c. A test with 3000 transfers of random lengths up to 100 bytes had no errors, at 100 kHz and at 400 kHz. The test also wrote to an address without a device. **The FIFO protection bit, `FIFO_PRT_EN`, must stay on.** Without it, the controller reads more bytes than it sends, and the next transfer sends an incorrect address.

`tmp102.Driver` has no `Start`, because the sensor measures from power-on. The example uses 13368 bytes of flash at `-opt=z`, against 10876 with the upstream driver and `machine.I2C`. Most of the difference is the timeout, the error texts and type data.

### SSD1306

This display controller connects to I2C or SPI. `Driver` has one `Conn` field, and its type selects the bus.

```go
var Display = &ssd1306.Driver{
	Conn:   &ssd1306.I2C{Bus: I2C0, Address: ssd1306.Address_128_32},
	Buffer: make([]byte, 128*64/8),
}

var Display = &ssd1306.Driver{
	Conn: &ssd1306.SPI{
		Conn: spi.Conn{Bus: SPI0, CS: CS, Frequency: 10_000_000},
		DC:   DC,
	},
	Width: 72, Height: 40, ColumnOffset: 28,
	Buffer: make([]byte, 72*40/8),
}
```

- **`ssd1306.Conn` has one method,** which sends commands and then data. I2C uses a control byte to separate them, and SPI uses the DC pin.
- **The DC pin is part of `ssd1306.SPI`,** because I2C does not have it.
- **A program contains only the bus that it uses.**
- **The program supplies the frame buffer, and `Display` sends it.** In a package variable, `make` becomes static memory. The driver never allocates, so it builds with `-gc=none`.
- **`Start` clears the display before it turns on the panel,** because the memory has random contents after power-on.
- **The setup commands are the same as in the upstream driver.** For a size without a table entry, the driver also sends the reset values of the COM pins and the contrast.
- **`Rotation90` and `Rotation270` return an error.** The upstream driver uses `Rotation0` for them.
- **`SH1106` selects the commands of that controller.** It has 132 columns and receives each page separately. A 128-pixel panel usually has `ColumnOffset: 2`.
- **`Display` always sets the window.** The upstream driver does not do this for a 128x64 SPI display, because of a note about corruption after 128 frames. This needs a check on hardware.

### SSD1306 on the MicroView

This version of `examples/lorenz` is now in `tinygo.org/x/machine`. The measurements in this section are from before the move. With TinyGo `dev` of 2026-12-31, the program has a trail of 300 points and needs 1907 bytes of RAM.

The program is the same as on the fork's `dev` branch, with the new drivers. The SparkFun MicroView has an ATmega328P with 2048 bytes of RAM, and a 64x48 display on SPI.

Both programs ran in simavr with a simulated display, and drew the same 400 frames. The new drivers needed 0.2% fewer cycles.

| `-gc=none -serial=none` | Flash | RAM |
|---|---:|---:|
| Old drivers | 14587 | 1875 |
| New drivers | 15831 | 2665 |
| Old drivers, without type data | 14159 | 1447 |
| New drivers, without type data | 14809 | 1643 |

- **These are the sizes with a trail of 120 points and 512 bytes of stack.** The new program did not fit. TinyGo puts a description of each type that enters an interface in RAM, also when nothing reads it. The new drivers have more interfaces. The last two rows are from a TinyGo prototype that removes the descriptions.
- **Now the program fits, and runs on the MicroView.** It does not print the error of `Start`, which kept 200 bytes of types and text. The trail has 80 points. `examples/lorenz/microview.json` reserves 224 bytes of stack, and the program used 160 in simavr. It needs 2047 bytes of RAM with TinyGo 0.45.0, and 2017 with 0.46.0-dev.
- **`spi` has the same speed as `machine.SPI`.** The table below compares them.
- **An AVR pin is also one integer.** `Set` on a static pin is one `sbi` or `cbi` instruction.
- **The clock is not faster than the maximum.** `machine.SPI` rounds a divisor of 3 to 2, so a 5 MHz device receives 8 MHz.

This comparison uses the same compiler (0.46.0-dev), Lorenz loop, trail of 80 points, 224 bytes of stack and 8 MHz clock for each program. In simavr, all three sent the same data for 411 frames.

| Display driver | Bus | Flash | RAM | Stack used | Cycles for each frame | Frames/s |
|---|---|---:|---:|---:|---:|---:|
| Old | `machine.SPI0` | 14587 | 1427 | 154 | 1476967 | 10.83 |
| New | `machine.SPI0`, as a `spi.Bus` | 15491 | 1968 | 159 | 1473899 | 10.86 |
| New | `spi.ATmega328P` | 15551 | 2017 | 160 | 1474021 | 10.85 |

- **The bus driver costs 60 bytes of flash and 49 bytes of RAM more than `machine.SPI0`.**
- **All the new drivers together cost 590 bytes of RAM more than the old ones.** 474 of them are type descriptions.
- **To send the 384 bytes of a frame takes 24521 cycles, and 40791 with the old driver.** This is less than 3% of the frame, because the calculations use most of the time.

`st7735` and `st7789` have no frame buffer, so their `Display` does nothing. The `lcd` command calls it after each change, and operates all three drivers.

### Not solved

- **A device that holds SDA low,** for example after a reset during a read. The bus returns an error. Clock pulses can release the device.
- **Controller mode only.** The RP2040 cannot be a target on the bus.

## SDIO

The first SDIO device is the Wi-Fi chip of the Zero W and the 3B. The three steps of this design are written, and need the hardware checks.

### The class is the controller

**`sdhcd` is the class of controllers for the SD bus.** The bus has a clock, a command wire and data wires. Memory cards, eMMC and SDIO devices connect to it.

U-Boot and Linux use the name `mmc`, which is an old type of memory card. A Wi-Fi chip is not a memory card.

U-Boot has no SDIO support, so Linux is the reference.

### The hardware

| | Card slot | Wi-Fi |
|---|---|---|
| Controller | SDHOST | SDHCI, from Arasan |
| Pins | GPIO48 to GPIO53 | GPIO34 to GPIO39, function ALT3 |
| Power | Always on | `WL_ON` |

The two controllers are independent, so a program can use Wi-Fi and a memory card together.

| | Zero W | 3B |
|---|---|---|
| Wi-Fi chip | BCM43430 | BCM43430 |
| `WL_ON` | GPIO41 | Line 1 of the firmware |
| `WIFI_CLK`, 32 kHz | GPIO43. Linux sets it to ALT0 | GPIO43. Linux does not set it |

### Controller

```go
type Controller interface {
	Start() error
	SetBus(frequency uint32, width uint8) error
	Send(c *Command) error // the command, its reply and its data
}

type Command struct {
	Index    uint8
	Argument uint32
	NoCRC    bool // the reply has no index and no CRC, for example the reply to CMD5
	Reply    uint32

	Data      []byte // a number of blocks, or nil
	BlockSize uint16 // a multiple of 4
	Write     bool   // the data goes to the device
}
```

- **`Start` resets the controller.** The functions that open a device call it, so a program does not.
- **`SetBus` selects the fastest frequency that is not more than the request.**
- **`Data` is in `Command`,** because the controller must know about the data before it sends the command.
- **A block is a multiple of 4 bytes,** because the data register has 32 bits. The packets of the Wi-Fi chip and the blocks of a memory card obey this.
- **A memory card also needs commands without a reply, and a reply of 136 bits.** `sdcard` adds them.

### SDIO devices

An SDIO device has up to 7 functions. Each function has its own registers, and function 0 describes the device.

```go
type Device struct {
	Controller      Controller
	Functions       uint8
	Vendor, Product uint16
	// the address of the device, and the block size of each function
}

func Open(c Controller) (*Device, error)
func ReadByte(d *Device, function uint8, register uint32) (uint8, error)
func WriteByte(d *Device, function uint8, register uint32, value uint8) error

func Enable(d *Device, function uint8, blockSize uint16) error
func Read(d *Device, function uint8, address uint32, data []byte) error
func Write(d *Device, function uint8, address uint32, data []byte) error
func ReadPort(d *Device, function uint8, address uint32, data []byte) error // one address, for a queue
```

These functions use only `Send` and `SetBus`, so they are the same for all controllers.

`Open` starts at 400 kHz, with one data wire:

| Command | Function |
|---|---|
| CMD5, argument 0 | Asks for the voltages and the number of functions. It repeats until there is a reply, because the device needs time after its power is on |
| CMD5, 3.2 V to 3.4 V | Repeats until the device is ready. The two parts together have up to 1 second |
| CMD3 | The device selects its address |
| CMD7 | Selects the device |
| CMD52 | Reads the pointer at registers `0x09` to `0x0b`, and then the vendor and the product |
| CMD52 | Selects 4 data wires in register `0x07`. Then the controller changes to 4 wires and 25 MHz |

- **25 MHz with 4 wires is 12.5 MB/s.** The fastest rate of this chip on the radio is about 9 MB/s, so 50 MHz is not necessary.
- **`Enable` starts a function,** and waits for up to 3 seconds until it is ready.
- **`Read` and `Write` use CMD53.** All full blocks are in one command, up to 511. The remaining bytes are in a second command.

**The program does not call `Open`.** The driver of the device does, because it must first switch the power on. The Wi-Fi chip is always on the board, so the device is a package variable. It does not have the problem of a memory card that a person can change.

```go
var wifi = &cyw43.Driver{
	Controller: sdhcd.NewSDHCI(),
	Power:      videocore.NewPin(1, gpio.ActiveHigh).Output(),
	Firmware:   firmware,
	Settings:   settings,
	Channels:   channels,
}
```

### The Wi-Fi chip

The BCM43430 has a Cortex-M3 and 512 KB of memory. The memory is empty after the power is on, so the driver must write the firmware each time.

Function 1 of the chip shows 32 KB of its internal bus. Three registers select the address. Function 2 moves network frames, and is ready only when the firmware runs.

`Start` does these steps:

| Step | Reason |
|---|---|
| Switches the power off and on, and calls `sdhcd.Open` | |
| Starts the slow clock | The internal bus needs it |
| Reads the ID of the chip | The addresses and the firmware are only for the BCM43430 |
| Stops the processor, and resets the radio and the memory | The processor must not run while its memory changes |
| Writes the firmware at address 0, and the settings at the end of the memory | |
| Starts the processor, and waits for the fast clock | This clock is ready only after the firmware starts |
| Enables function 2 | The firmware makes it ready |
| Writes `Channels`, reads the address of the chip, selects the events, and turns the radio on | |

The steps are from `brcmfmac` in Linux. Linux finds the addresses of the cores in a table of the chip. `cyw43` has them as constants, and they are the same as in the CYW43439 of the Pico W.

### The network

```go
func (d *Driver) Start() error
func (d *Driver) Join(network, password string) error

func (d *Driver) Link() bool
func (d *Driver) Send(frame []byte) error
func (d *Driver) Receive(frame []byte) (int, error) // 0 if there is no frame
```

- **`Join` waits for up to 10 seconds** and returns the reason if there is no connection. The network has WPA2, or no security if the password is empty. The firmware does the exchange of the keys.
- **The program calls `Join` again** after `Link` changes to false. The firmware does not do this.
- **The driver moves Ethernet frames and has no network stack.** The example connects it to `lneto`. A stack that accepts different network devices defines an interface with `Link`, `Send` and `Receive`.
- **`Start` sets `MAC`** from the chip.
- **Power saving is off.** The chip and its clock are always on.

Function 2 has one queue in each direction. Each frame has a header with a channel, for requests, events or network frames.

- **`Receive` reads a status register, and then the queue until it is empty.** It uses no interrupts. It also processes the events, so the link changes only when the program calls `Receive`, `Send` or `Join`.
- **Each received header says how many frames the chip can accept.** If there is no space, `Send` waits for up to 100 ms. It discards the frames that it receives during that time, and the network stack sends or asks again.
- **A damaged frame does not stop the queue.** The driver removes it, as Linux does, and returns the error.

**The requests are those of `brcmfmac`,** because the Raspberry Pi OS uses the same firmware. The protocol is small, so `cyw43` does not import the code of `soypat/cyw43439`.

### The firmware files

The program supplies three files, and `examples/cyw43` puts them in the ELF file with `go:embed`. They are not in this repository. The firmware has the licence `binary-redist-Cypress`, which is in `debian/copyright` of `RPi-Distro/firmware-nonfree`. Read it before the download.

| Field | File in Linux | Contents |
|---|---|---|
| `Firmware` | `brcmfmac43430-sdio.bin`, 399344 bytes | The program of the chip |
| `Settings` | `brcmfmac43430-sdio.txt`, 1121 bytes | The crystal, the antenna and the power of the board. `Start` removes the comments and converts it |
| `Channels` | `brcmfmac43430-sdio.clm_blob`, 4733 bytes | The channels and the power for each country |

These commands download them:

```sh
url=https://raw.githubusercontent.com/RPi-Distro/firmware-nonfree/bookworm/debian/config/brcm80211
curl -fLo examples/cyw43/firmware.bin $url/cypress/cyfmac43430-sdio.bin
curl -fLo examples/cyw43/settings.txt $url/brcm/brcmfmac43430-sdio.txt
curl -fLo examples/cyw43/channels.bin $url/cypress/cyfmac43430-sdio.clm_blob
```

### SDHCI driver

`sdhcd/sdhci_bcm283x.go` has `NewSDHCI`. It uses no interrupts and no DMA.

- **The registers accept only accesses of 32 bits.**
- **Two writes must be at least two SD clock cycles apart.** If they are closer, the controller can lose the second one. This is 5 us at 400 kHz. The data register does not have this problem.
- **The processor moves the data,** 4 bytes at a time.
- **The driver asks the firmware to turn the controller on,** with tag `0x28001`, and for its clock, with tag `0x30002`. It calculates the divider from this value.
- **`Start` sets the function and the pull of the pins.**

These facts are from `drivers/mmc/bcm2835_sdhci.c` in U-Boot and the device trees of Linux.

### Steps

| Step | Work | It shows |
|---|---|---|
| 1 | `sdhcd` with `Open`, `ReadByte` and `WriteByte`, and `examples/sdio` | The power, the clocks, the pins and the commands |
| 2 | Data with CMD53, 4 data wires, 25 MHz, and `cyw43` with the firmware loader | The chip runs its firmware |
| 3 | `cyw43` with `Send`, `Receive` and `Link` | A web server on Wi-Fi |

### Tests for step 1

- **Host tests** use a simulated SDIO device. It refuses a command in the incorrect order, and it is busy for the first replies to CMD5.
- **QEMU** has the controller and no SDIO device. The driver sent commands to an SD card there, and the replies were correct. `Open` returned an error after 1 second.
- **`examples/sdio`** switches the power off and on, opens the device, and prints its vendor, product and number of functions. The expected ID on both boards is `02d0:a9a6`.

### Tests for step 2

- **Host tests of `sdhcd`** move data to a simulated device. It refuses a command if the block size or the number of blocks is not correct.
- **Host tests of `cyw43`** use a simulated chip with a memory and three cores. Its processor starts only if the resets, the clocks, the firmware and the settings are correct.
- **QEMU** wrote and read 511 blocks of an SD card with 4 data wires, and the data was correct.
- **`examples/cyw43`** starts the firmware and prints the time that this took.

### Tests for step 3

- **The simulated chip has a firmware** with a network. It refuses a frame without a credit, a request before the settings that it needs, and an incorrect password.
- **The tests damage frames and stop the bus** at each command. The driver must continue with the next frame.
- **`Receive` allocates no memory.**

### Not solved

1. **Does the firmware of the Pi start the 32 kHz clock?** Step 1 shows this. If the ID is not correct or there is no reply, the driver must start the clock. The example connects GPIO43 on the Zero W, as Linux does.
2. **Does each board have its own address?** `settings.txt` has the address `00:90:4c:c5:12:38`. If `MAC` is this address, the chip has no address of its own, and Linux then selects one at random.
3. **The country.** The firmware uses its default. Some channels and a higher power need the correct country.

## Storage

This part is a design. It needs more work, and there is no code.

The first goal is a program that lists a directory of an SD card, on the Zero W and in QEMU.

### What a filesystem needs

`github.com/soypat/fat` declares the device that it needs.

```go
type BlockDevice interface {
	ReadBlocks(dst []byte, startBlock int64) (int, error)
	WriteBlocks(data []byte, startBlock int64) (int, error)
	EraseBlocks(startBlock, numBlocks int64) error
}
```

- **All transfers are whole blocks.** Most transfers are one block. A large read or write uses the buffer of the caller, with any alignment.
- **`EraseBlocks` must write zeros.** `fat` uses it to clear a new directory. Some SD cards contain ones after an erase command.
- **`WriteBlocks` returns after the card has the data.** `fat` has no call to flush a device.
- **`fat` reads the MBR itself** and uses the first FAT partition. It does not support GPT.
- **`fat` does not need the size.** Only a program that formats a card does.

### A controller is not a card

| | Controller | Card |
|---|---|---|
| What it is | A part of the chip | The card in the slot |
| When it exists | Always, so it is a package variable | After the program opens it |
| Can it fail | No | Yes, the slot can be empty |

The program opens the card.

```go
var slot = sdhcd.NewSDHost()

func main() {
	card, err := block.OpenSD(slot)
	...
	var fs fat.FS
	err = fs.Mount(card, 512, fat.ModeRW)
}
```

**The value is this card, and not the slot.** `fat` has buffers with the data of one card. If a person changes the card, the old value must return errors. Otherwise `fat` writes the old buffers to the new card. The program must open the new card and mount it.

### Card

`sdhcd` has the controllers. See [SDIO](#sdio). The protocol of a memory card is the same for all controllers, so it is in functions. `Card` contains data and has no methods.

```go
type Card struct {
	Controller sdhcd.Controller
	Blocks     int64
	// the address of the card, and its type
}

func Open(c sdhcd.Controller) (*Card, error)
func Read(c *Card, p []byte, start int64) error
func Write(c *Card, p []byte, start int64) error
```

| File | Contents |
|---|---|
| `sdcard/sdcard.go` | `Card` and the functions, in place of the existing driver for SPI |
| `sdhcd/sdhost.go` | `NewSDHost`, for the card slot of the BCM283x boards |
| `sdhcd/omap.go` | Later, for the BeagleBone Black |

A controller that does not calculate the CRC uses `internal/checksum`.

### Block

`block` is the class of devices with numbered blocks, as `UCLASS_BLK`. `block.Device` has the three methods that `fat` needs, and no others. So `fat` accepts each driver without an adapter.

```go
func OpenSD(c sdhcd.Controller) (*SD, error)
func Zero(d Device, start, count int64) error // for the EraseBlocks method of a driver
```

- **The methods of `block.SD` only call `sdcard.Read`, `sdcard.Write` and `block.Zero`.**
- **A partition is a later addition.** `block.OpenPartition(d Device, number int)` can return a `Device` when a program needs GPT or a second partition.

### USB disks

`usbmsc.Disk` in the USB module attaches to a new disk when a person changes the disk. A mounted filesystem then writes to the wrong disk. The program must open a disk too, for example with `usbmsc.Open(disk)`. The opened value becomes a `block.Device`.

### Not solved

1. **How does an old card value become invalid?** A new card does not answer commands with the old address until a program opens it. After that, both values can have the same address.
2. **Is a read error the end of a card value?** A CRC error can be temporary, but a card that was removed must not return.
3. **Must `Zero` write more than one block at a time?** A cluster can have 128 blocks, and one command for each block is slow.
4. **Can a program use `sdcard.Card` directly?** If so, `block.SD` is only an adapter for `fat`.
5. **What does the REPL use?** Its devices are package variables, but a card exists only after `OpenSD`.

## Framebuffer

The first target is the Pi. The LCDC and the HDMI encoder of the BeagleBone Black are the second. `Buffer` and `Flush` did not change for it, so the design is not only correct for the Pi.

### What the programs need

| Program | What it writes |
|---|---|
| `examples/framebuffer/mandelbrot` | One row at a time, from each CPU core |
| `pico8` | One row at a time, in the format of the display |
| `tiny64` | A frame of 320x240 pixels, in the format of the display |
| `tinyfont`, `tinyterm` | Rectangles and single pixels, through `drivers.Displayer` |

The emulators do not set single pixels through a driver. They need the memory, the distance between rows and the format.

### A framebuffer is not a panel

- **A panel, for example `st7789`, has its own memory.** The program sends pixels to it.
- **A framebuffer is memory that the display reads all the time.** The program writes pixels, and sends nothing.

`framebuffer` is the class of the second kind, as `UCLASS_VIDEO` in U-Boot.

### The buffer

```go
type Buffer[T ~uint16 | ~uint32] struct {
	Pix           []T
	Stride        int // pixels from one row to the next
	Width, Height int
}

func OpenVideoCore[T ~uint16 | ~uint32](width, height int) (*Buffer[T], error)
func Flush[T any](p []T)
```

A program writes the pixels directly.

```go
fb, err := framebuffer.OpenVideoCore[uint32](640, 480)
...
row := fb.Pix[y*fb.Stride:][:fb.Width]
...
framebuffer.Flush(row)
```

- **The program opens the framebuffer.** The firmware allocates the memory and selects the stride, so there is no buffer before this.
- **`T` selects the depth.** `OpenVideoCore` returns an error if the firmware selects a different depth.
- **`Pix` is not a `[]byte`.** One pixel is then one store. With `binary.LittleEndian.PutUint32` it is four stores on the Pi 1B, and three on the 3B.
- **The package has no colours and does not draw.** A program can use `uint32`, or its own type. `T` accepts types that are based on `uint16` or `uint32`.
- **`Width` and `Height` are the values from the firmware.** They can be different from the request.

### There is no driver interface

A driver only opens the buffer.

**`Flush` makes pixels visible.** The display reads the RAM, and new pixels can be only in the data cache. `Flush` writes them from the cache to the RAM. This depends on the CPU and not on the display, so it is not part of a driver. U-Boot has the same division, and `video_sync` is optional for its drivers.

`Flush` accepts any part of `Pix`, so each CPU core can flush the rows that it draws. It uses `dma.Clean`, because `dma.Buffer` operates only on memory that it allocates.

### VideoCore driver

`framebuffer/videocore.go` has the build tags of the BCM283x and the BCM2711. It replaces `bcmfb`, from the branch of that name. It sends property messages with `bcm.Mailbox0`, which TinyGo has.

| Tag | Function |
|---|---|
| `0x48003`, `0x48004` | Set the physical and the virtual size |
| `0x48005`, `0x48006` | Set the depth and the pixel order |
| `0x48001` | Release the buffer of U-Boot |
| `0x40001` | Allocate the buffer, and return its bus address and size |
| `0x40008` | Return the bytes in one row |

- **`framebuffer/videocore_message.go` contains the message without registers.** The host tests check it.
- **All tags are in one message, except the release,** because the firmware uses them together to allocate the buffer.
- **The driver removes the bus alias from the address,** with the mask `0x3fffffff`.
- **A size of 0 selects the current size of the display.** The driver then asks for it with tag `0x40003`.

### LCDC driver

`OpenLCDC` starts the display controller of the AM335x. The HDMI encoder of the BeagleBone Black is a separate device, `tda19988`, because an LCD cape does not use it.

```go
var HDMI = &tda19988.Driver{Bus: i2c.NewAM335x(0, 400_000)}

fb, err := framebuffer.OpenLCDC[uint16](framebuffer.Mode1280x720)
...
err = HDMI.Start(framebuffer.Mode1280x720)
```

- **The program selects a `Mode`.** The controller has no firmware that knows the monitor. `HDMI.EDID` reads the data of the monitor.
- **`T` is only `uint16`,** because the board connects 16 colour wires.
- **The program sets up the encoder only over I2C.** It is asleep after a reset, and does not respond to its address `70` until the driver writes to address `34`.
- **The driver allocates the memory,** as whole cache lines from `dma`.
- **The picture is DVI.** There is no sound.

`examples/framebuffer` shows its bars on a BeagleBone Black at 1280x720.

### Pixels

| `T` | Bits |
|---|---|
| `uint32` | `0x00rrggbb` |
| `uint16` | `rrrrrggg_gggbbbbb` |

**The driver requests order 0, BGR, for 32 bits, and order 1, RGB, for 16 bits.** For 32 bits, the firmware uses the order of the bytes in memory. The Pi 3B and QEMU agree.

**The driver releases the old buffer first.** U-Boot opens the screen before the program starts. If the size and the depth are the same, the firmware ignores a new pixel order.

`tiny64` uses the byte order of an SPI panel. It must swap the bytes, or draw in the new format.

### Later

- **Fill and copy,** when a program needs them. `console` has its own scroll.
- **Two buffers.** A program that draws during a refresh can show parts of two frames. The Pi can show either half of a buffer with twice the height. This needs an operation of the driver, so it needs an interface or a field in `Buffer`.
- **A `drivers.Displayer` for the font packages.** It is a type that contains a `Buffer`.

### Not solved

1. **How is the memory mapped?** U-Boot maps its own framebuffer with a cache. A buffer at a different address can have no cache, and is then slow. This is the first check on a board.
2. **Does the firmware scale a small buffer to the full screen?** If it does, `tiny64` can request 320x240 and needs no scaling code.
3. **What does the REPL use?** The buffer exists only after the program opens it. An SD card has the same problem.

### Tests

- **Host tests** check the message to the firmware, and refuse incorrect replies.
- **QEMU's `raspi1ap` machine** supports the mailbox message. A screenshot shows the result. QEMU has no caches, so it cannot find a missing `Flush`.

## Console

`console` shows text on a framebuffer. It is a device that takes a `Buffer`, as an SPI display takes a `spi.Conn`.

```go
fb, err := framebuffer.OpenLCDC[uint16](mode)
...
screen := console.New(fb, &freemono.Bold9pt7b, white, black)
screen.Write([]byte("hello\n"))
```

- **It is an `io.Writer`.** A REPL or any other program can print to it.
- **It works with each framebuffer driver,** because it uses only `Buffer` and `Flush`.
- **The program selects the font.** It can be any font of `tinyfont` in which all characters have the same width, for example the fonts in `freemono` and `proggy`.
- **`New` draws each character one time, into a table of bits.** `Write` does not use the font, and does not allocate. FreeMono Bold 9pt uses 7 KB.
- **`Write` understands `\n`, `\r`, `\b` and `\t`.** `\n` also returns to the first column. A character that is not in ASCII is a question mark.
- **It scrolls by a copy of all rows.** The controllers can move the start of the picture, but `Buffer` has no operation for that.

`framebuffer.EDIDMode` returns the best mode of a monitor from its EDID. A mode of a different size is not sharp, because the monitor scales it.

`examples/console` shows a REPL on the monitor of a BeagleBone Black and on its serial port. The input comes from the serial port.

### Not solved

1. **ANSI escape sequences.** The console ignores the escape character and shows the characters after it.
2. **Characters that are not in ASCII.** `tinyfont` has fonts that contain them.

## REPL

A REPL lets a person operate the devices of a program from a serial terminal. U-Boot has the same type of commands: `gpio`, `i2c`, `spi` and `sf`. When we add a device to `ndm`, we can add a command to experiment with it.

```
> gpio
0: GP25, active high
1: GP22, active high
> gpio 0 on
> spi 0 9f 0 0 0
ff ef 40 18
> i2c 0 scan
48 50
> i2c 0 read 48 0 2
19 00
> lcd 0 fill ff0000
```

The REPL is a package variable, and its commands are a static list. There is no registry.

```go
type Command struct {
	Name, Usage string
	Run         func(out Port, args []string) error
}

var Console = &repl.REPL{
	Port: machine.Serial,
	Commands: []repl.Command{
		repl.Output(LED, Backlight),
		repl.SPI(&Flash.Conn),
		repl.Display(Display),
	},
}
```

- **The name of a command is the class of its devices, and the index selects one.** The index is the position in the list that the program gives to the command. It is not the hardware number.
- **A command without arguments prints the list,** with the pins of each device.
- **The index is always necessary,** also with one device. Without this rule, `spi 0 2a` has two meanings.
- **For `spi`, the index selects a device and not a bus,** because a transfer needs a CS pin and a speed. `spi 0 m3 9f` uses mode 3.
- **For `i2c`, the index selects a bus,** and the person types the address. The scan needs this. It sends each address without data, to find also the devices that do not accept reads. `i2c 0 probe 50` does the same for one address.
- **A register number with 4 digits has 2 bytes.** `i2c 0 read 50 0000 16` reads an EEPROM that needs 2 bytes.
- **A command is for devices that the program declares.** `repl.Output` operates only the pins in its list.
- **`repl.GPIO` operates all the pins of a bank.** The index selects the bank, and the next number is the pin. There is no protection: `gpio 0 14 output` stops the serial console of a Raspberry Pi.
- **A command uses the same interface as a program.** `repl.Output` accepts any `bank.Output`. A new chip needs no new command.
- **A new class of device adds one function that returns a `Command`.** A program that does not use it does not contain it.
- **`Poll` processes the bytes that are available, and does not wait.** The program calls it from its main loop. This also works on BCM2835, which has no goroutines.
- **`Port` is a small interface,** with `Buffered`, `ReadByte` and `Write`. `machine.Serial` implements it, and so can a fake for tests.
- **An unknown command prints the list of commands.**

This is `repl.GPIO` on a Raspberry Pi 3B:

```
> gpio
0: BCM283x, 54 pins
1: firmware, 8 pins
> gpio 0 17 output active-low
> gpio 0 17 on
> gpio 0 17
17: output 0
```

### Prototype

I measured the first version, with line editing, usage messages and the `Output` command.

| `pico`, `-opt=z`, two pins, UART | Flash | RAM |
|---|---|---|
| Echo bytes, no REPL | 6476 | 2308 |
| REPL with two pin commands | 12864 | 2512 |

- **The REPL does not change the cost of the pins.** `LED.Set(true)` is one store in both programs, also when a command uses the same pin.
- **The REPL adds 6388 bytes of flash.** This is acceptable for experiments, and a program without a REPL has no cost.

## Where the code lives

All of it is in a long-lived fork of `tinygo.org/x/drivers`, on a branch named `ndm`, for new driver model. The fork retains the module path, so its packages can use the other drivers.

**Any existing code on `ndm` can be changed or deleted.** The fork does not have to be compatible with upstream. When we need an existing driver, we change it to follow these rules.

| Package | Contents | Targets |
|---|---|---|
| `repl` | `REPL`, `Command`, and one function for each class of device | all |
| `repl/bank` | `Bank`, and one file for each chip family | RP2040, RP2350, BCM283x, AM335x, ESP32-C3 |
| `pwm` | `Output`, and one file for each chip family | RP2040 |
| `st7735`, `tmp102` | The existing drivers, changed to use a `Conn` | all |
| `tone` | The existing driver, changed to use a `pwm.Output` | all |
| `dma` | `Buffer`, and one file for each chip family | BCM2835, BCM2836, BCM2837 |
| `framebuffer` | `Buffer`, `Flush`, and one file for each controller | BCM2835, BCM2836, BCM2837, BCM2711 |
| `console` | Text on a `Buffer`, with a font from `tinyfont` | all |
| `sdhcd` | `Controller`, `Open`, and the registers and data of a device | all |
| `sdhcd`, `sdhci_bcm283x.go` | The controller driver | BCM2835, BCM2836, BCM2837 |
| `cyw43` | The BCM43430 | all, with an `sdhcd.Controller` |
| `examples/console` | A REPL on a monitor | `beaglebone-black` |
| `examples/gpio` | Blink | `pico` |
| `examples/lorenz` | The Lorenz attractor | `xiao-esp32c3` with an SSD1306 on I2C. The versions for the other boards are in `tinygo.org/x/machine` |
| `examples/macropad-rp2040` | Shows the keys, the encoder and an I2C scan on the display | `macropad-rp2040` |
| `examples/macropad-rp2040-synth` | A small synthesizer | `macropad-rp2040` |
| `examples/tone` | A siren with two tones | `macropad-rp2040` |
| `examples/sdio` | Prints the ID of the Wi-Fi chip | the Zero W and the 3B |
| `examples/cyw43` | A web server that gets its address with DHCP | the Zero W and the 3B |
| `examples/framebuffer` | Colour bars, and a zoom into the Mandelbrot set | the four boards and the Pi 4B |

- **`go.mod` replaces `tinygo.org/x/machine` with `github.com/tinygo-org/machine`,** because the repository is private. Set `GOPRIVATE=github.com/tinygo-org/machine` to download it.
- **The MacroPad examples also use drivers of the old model,** for the NeoPixels. `ndm` has no PIO.
- **`spi` and `i2c` call `machine.CPUFrequency`.** They need no change to TinyGo.
- **`spi` and `repl` must not import `fmt`.** `encoding/hex` imports it, and added 42 KB to the SPI example. `strconv.ParseUint` adds 6 KB, because its errors quote the text. Use `internal/ascii` to parse and print numbers.
- **The Raspberry Pi examples need a TinyGo build with the Pi targets.** TinyGo 0.45.0 does not have them.

## Plan

1. `gpio` with the RP2040 output pin. This is complete.
2. `repl` with the `Output` command. This is complete.
3. `spi` with the RP2040 controller, a fake bus for unit tests, and a REPL command that sends bytes in one transaction.
4. `st7735` and `st7789`, changed to use `spi.Conn` and output pins. These are written and need the hardware checks.
5. `i2c` with the RP2040 controller and a bus in software, `tmp102`, and a REPL command. These are written and the controller needs the hardware checks.
6. `ssd1306`, which connects to I2C or SPI. This is written and needs the hardware checks.
7. `framebuffer` with the VideoCore driver. This is written and needs the hardware checks.
8. Storage. The design is not agreed, and is on hold.
9. `sdhcd` and Wi-Fi, in the steps of [SDIO](#sdio). They are written and need the hardware checks.

## Hardware checks

The host tests use fakes. Each check below builds one example, runs it on a board, and compares the result. Ask the operator to connect the parts, and ask them what the display shows. Write each result in the [results table](#results).

### Setup

```sh
git clone -b ndm https://github.com/davecheney/drivers ndm
cd ndm
```

Use TinyGo from the `dev` branch. TinyGo 0.45.0 does not have the Raspberry Pi targets. If `tinygo targets` does not list `raspberrypi-4b`, it is too old. Run all commands in the root of this repository.

### How to run a program on a `pico`

```sh
tinygo flash -target=pico -monitor ./examples/gpio
```

For the first program, hold BOOTSEL while you connect the USB cable. `-monitor` opens the serial terminal. Type the REPL commands there.

| Example | Command |
|---|---|
| `gpio`, `repl`, `spi`, `i2c`, `tmp102`, `st7735`, `st7789`, `ssd1306`, `amg88xx` | `tinygo flash -target=pico -monitor ./examples/<name>` |
| `ssd1306` on a Thumby | `tinygo flash -target=thumby -monitor ./examples/ssd1306` |
| `st7789/waveshare-1in3-lcd-hat` | `tinygo flash -target=waveshare-rp2040-pizero ./examples/st7789/waveshare-1in3-lcd-hat` |
| `repl` in QEMU, no board | `tinygo run -target=cortex-m-qemu ./examples/repl` |

If the USB serial port does not appear, build with `-serial=uart` and use GP0 (TX) and GP1 (RX).

### How to run a program on a Raspberry Pi

The programs start from a 32-bit U-Boot, on the boot partition of the SD card. The console is a 3.3 V serial adapter at 115200 baud, on GPIO14 (TX, pin 8), GPIO15 (RX, pin 10) and ground (pin 6).

| Board | TinyGo target | U-Boot configuration | `config.txt`, after `kernel=u-boot.bin` |
|---|---|---|---|
| Zero W | `raspberrypi-zero-w` | `rpi_0_w_defconfig` | `enable_uart=1` |
| 1B | `raspberrypi-1b` | `rpi_defconfig` | `enable_uart=1` |
| 2B | `raspberrypi-2b` | `rpi_2_defconfig` | `enable_uart=1` |
| 3B | `raspberrypi-3b` | `rpi_3_32b_defconfig` | `enable_uart=1`, `core_freq=250`, `arm_64bit=0` |
| 4B | `raspberrypi-4b` | `rpi_4_32b_defconfig` | `enable_uart=1`, `arm_64bit=0` |

| Example | Boards | Command, for a 3B |
|---|---|---|
| `framebuffer` | all | `tinygo build -target=raspberrypi-3b -o fb.elf ./examples/framebuffer` |
| `framebuffer/mandelbrot`, one core | all | `tinygo build -target=raspberrypi-3b -opt=2 -o mandel.elf ./examples/framebuffer/mandelbrot` |
| `framebuffer/mandelbrot`, four cores | 2B, 3B, 4B | `tinygo build -target=raspberrypi-3b -scheduler=cores -gc=leaking -opt=2 -o mandel4.elf ./examples/framebuffer/mandelbrot` |
| `sdio` | Zero W, 3B | `tinygo build -target=raspberrypi-3b -o sdio.elf ./examples/sdio`. See [Wi-Fi](#wi-fi) |
| `cyw43` | Zero W, 3B | `tinygo build -target=raspberrypi-3b -ldflags="-X 'main.network=NAME' -X 'main.password=PASSWORD'" -o cyw43.elf ./examples/cyw43`. See [Wi-Fi](#wi-fi) |

Copy the ELF file to the boot partition. Then stop the automatic boot and start the program from the U-Boot prompt:

```
fatload mmc 0 ${loadaddr} fb.elf
bootelf ${loadaddr}
```

To load the program on the serial line in place of the SD card, build with `-no-debug`, type `loady ${loadaddr}`, and send the file with YMODEM. The examples do not return to U-Boot. Reset the board before the next program.

### Results

| Date | Board | Example | `ndm` commit | Result |
|---|---|---|---|---|
| 2026-12-27 | 3B | `framebuffer/mandelbrot`, one core and four cores | `64cf15b` | Pass, 656x512. No noise with `Flush`. Without it, the screen shows vertical lines of old pixels. The memory has a cache, and is as fast as other RAM |
| 2026-12-27 | 3B | Red and blue areas, `uint32` and `uint16` | with the correct pixel order | Pass. Before, `uint32` exchanged red and blue |
| 2026-12-29 | Waveshare RP2350-PiZero | `lorenz`, on a Pimoroni Display HAT Mini | with the RP2350 SPI driver | Pass. The picture is the same as with `machine.SPI` and the `x/drivers` driver. 20000 steps take 1300 ms, against 1334 ms, at `-opt=z`. Flash is 14904 bytes, against 14244 |

### Pico examples

| Example | Connect | Expected result |
|---|---|---|
| `examples/gpio` | nothing | The LED is on for 500 ms and off for 500 ms |
| `examples/repl` | serial terminal | `gpio 0 25 output`, then `gpio 0 25 on` and `gpio 0 25 off` control the LED. `help` prints the command list |
| `examples/spi` | GP19 to GP16 | `spi 0 2a 0 ff` prints `2a 00 ff` |
| `examples/spi` | nothing on GP16, logic analyser on GP17, GP18, GP19 | One transaction: CS (GP17) is low for all three bytes, and the clock (GP18) is not above 1 MHz |
| `examples/i2c` | TMP102 or other device on GP4 (SDA) and GP5 (SCL) | `i2c 0 scan` prints its address |
| `examples/i2c` | the same device on GP6 (SDA) and GP7 (SCL) | `i2c 1 scan` prints its address |
| `examples/i2c` | nothing | Both scans print an empty line |
| `examples/tmp102` | TMP102 on GP4 (SDA) and GP5 (SCL) | A temperature each second. Without the sensor, an error each second |
| `examples/amg88xx` | AMG88xx on GP4 (SDA) and GP5 (SCL), and the [ST7735](#st7735) panel | A heat picture of 8x8 squares. A hand in front of the sensor changes it |

The rotary encoder check is for the MacroPad RP2040. Its target is `macropad-rp2040`.

| Check of `examples/encoder` in `tinygo.org/x/machine` | Expected result |
|---|---|
| Turn the encoder clockwise by one position | One `position` line, one higher or one lower than the last |
| Turn it back by one position | The last number again |
| Turn it fast by a full turn, and then back | The number from the start |

- **CS must be high from startup until the first command,** and must not go high before the last clock edge.
- **`Write` with more than 8 bytes needs a check on hardware.** The receive FIFO overflows by design, and QEMU does not model that. `examples/st7735` does this.

The other PL022 transfer code ran on QEMU's `lm3s6965evb` machine in loopback mode, and passed.

The bus in software and `tmp102` ran on QEMU's `mps2-an385` machine with a simulated TMP105, and passed. QEMU has no model of the RP2040 I2C controller. A read of more than 16 bytes, for example `i2c 0 read 48 0 40`, checks its FIFO limit.

### Framebuffer

`examples/framebuffer` needs a screen on the HDMI connector. Connect it before the board starts.

| Check | Expected result |
|---|---|
| Colours | The bars are red, green and blue, from left to right |
| Edges | A white line on all four edges |
| Noise | No lines or dots of a different colour. They show that `Flush` is not correct |
| Speed | The picture appears immediately. If it appears slowly, the memory has no cache |
| `examples/framebuffer/mandelbrot` | A picture that zooms, without horizontal lines of noise |
| Change 640, 480 to 320, 240 in `examples/framebuffer/main.go` | Record whether the picture fills the screen |

### ST7735

`examples/st7735` uses these pins. CS, SCK and SDA are for SPI0.

| Pin | CS | SCK | SDA | DC | RESET | Backlight |
|---|---|---|---|---|---|---|
| GP | 17 | 18 | 19 | 20 | 21 | 22 |

| Check | Expected result |
|---|---|
| Start | The backlight is off until the end of the setup, for about 1.3 seconds |
| Pattern | A black screen. The corners are red (top left), green (top right), blue (bottom left) and white (bottom right) |
| Edges | No noise, and each corner square touches two edges |
| `lcd 0 fill ff0000` | A red screen |

If the colors or the edges are not correct, the panel needs other settings. `st7735/README.md` has a table. Record the settings of the panel here.

### ST7789

`examples/st7789` uses the same pins and the same checks as `examples/st7735`, for a 240x240 panel. For a module without a CS pin, remove `CS` and set `Mode` to `spi.Mode3`.

`examples/st7789/waveshare-1in3-lcd-hat` needs a Waveshare RP2040-PiZero with the 1.3 inch LCD HAT. The joystick moves a dot, and each key fills its box while it is pressed.

### SSD1306

| Target | Connect |
|---|---|
| `pico` | A 128x64 I2C module on GP4 (SDA) and GP5 (SCL), address 0x3C |
| `thumby` | Nothing, the display is on the board |

| Check | Expected result |
|---|---|
| Start | No random pixels before the first frame |
| `examples/ssd1306` | A ball draws a line that touches all four edges. The picture does not move or change after some minutes |
| `lcd 0 fill ffffff` | All pixels are on, and the ball removes them |
| Remove the I2C display and connect it again | An error each second, and then the picture starts again |

A 128x64 SPI module on a `pico` needs one more check, because of the note in the upstream driver. The picture must be correct after 128 frames.

### Wi-Fi

This check needs these items:

- A Raspberry Pi Zero W or 3B that starts U-Boot, with a serial console. See [How to run a program on a Raspberry Pi](#how-to-run-a-program-on-a-raspberry-pi). A 3B+ or a Zero 2 W has a different Wi-Fi chip.
- A 2.4 GHz network with WPA2 or no security, and a DHCP server. The chip does not support 5 GHz. The driver does not support WPA3.
- A computer on the same network, for `ping` and a browser. A guest network often blocks traffic between its devices, so do not use one.

Run all commands in the root of the repository. They are for the 3B. For the Zero W, use `-target=raspberrypi-zero-w`.

Ask the operator for the name and the password of the network. The ELF file contains them, so do not share it. Do not write them in the results.

#### 1. Find the chip

Build the program:

```sh
tinygo build -target=raspberrypi-3b -o sdio.elf ./examples/sdio
```

Copy `sdio.elf` to the boot partition. At the U-Boot prompt, type:

```
fatload mmc 0 ${loadaddr} sdio.elf
bootelf ${loadaddr}
```

If `fatload` does not find the card, `mmc list` prints the other numbers.

The correct result is this line. The number of functions can be different:

```
02d0:a9a6, functions: 2
```

| Other line | Meaning |
|---|---|
| `sd: no reply` | The chip has no power or no 32 kHz clock, or a pin is not correct |
| `sd: reply or data is not correct` | The clock or the pull of a pin is not correct |
| `sd: device is not ready` | The chip has power, but the 32 kHz clock is possibly off |
| `sd: controller does not respond` | The controller has no power or no clock |

Reset the board and start the program again, 10 times in total. The line must be the same each time. If it is not correct, stop here and report it. Step 2 cannot pass.

#### 2. Join the network

Download the three files with the commands in [The firmware files](#the-firmware-files). Then check them. A different size shows that the download is not correct:

```sh
wc -c examples/cyw43/firmware.bin examples/cyw43/settings.txt examples/cyw43/channels.bin
```

```
399344 examples/cyw43/firmware.bin
  1121 examples/cyw43/settings.txt
  4733 examples/cyw43/channels.bin
```

Build the program with the name and the password. The single quotes are necessary if one of them has a space. For a network without security, do not set `main.password`.

```sh
tinygo build -target=raspberrypi-3b -ldflags="-X 'main.network=NAME' -X 'main.password=PASSWORD'" -o cyw43.elf ./examples/cyw43
```

Copy `cyw43.elf` to the boot partition and start it as in step 1. The correct result has these lines, with different numbers:

```
the Wi-Fi started in 900 ms
joining NAME
link true
asking for an address
open http://192.168.1.50
```

The time is an example. Record the time of the board.

| Other line | Meaning |
|---|---|
| `sd: reply or data is not correct` | The data wires or 25 MHz are not correct, because `examples/sdio` uses only the command wire |
| `sd: device is not ready` | The processor of the chip runs, but the firmware did not make function 2 ready |
| `cyw43: not a BCM43430` | The board has a different Wi-Fi chip |
| `cyw43: clock does not start` | The crystal of the chip does not run |
| `cyw43: core does not respond` | An address of a core is not correct |
| `cyw43: firmware does not start` | The processor does not run, or a file is not correct |
| `cyw43: chip does not reply` | Function 2 or its queue is not correct |
| `cyw43: chip refuses`, a name and a status | This firmware does not have the request |
| `cyw43: firmware stopped` | The firmware had an error |
| `cyw43: password must have 8 to 63 characters` | The program has an incorrect password |
| `cyw43: no such network` | The name is not correct, or the network is only on 5 GHz |
| `cyw43: network refuses the connection` | The network does not accept WPA2, or does not accept this board |
| `cyw43: password is not correct` | The keys were not accepted |
| `cyw43: no connection in 10 seconds` | The network did not complete the connection |
| `asking for an address`, again each 5 seconds | The DHCP server does not answer, or frames do not arrive |

An error before `joining` stops the program. After an error from `joining`, the program tries again each 5 seconds.

#### 3. Use the network

Do these checks when the program prints the address. `ADDRESS` is that address.

| Check | Expected result |
|---|---|
| `ping -c 20 ADDRESS` | 20 replies. Record the average time |
| `ping -c 20 -s 1472 ADDRESS` | 20 replies. This is the longest frame |
| Open `http://ADDRESS` in a browser, and reload it 20 times | The page `Hello from TinyGo`, with a higher request number each time |
| Do not use the board for 10 minutes, and then use `ping` again | Replies |
| Turn the access point off, and on again after a minute | `link false`. Then errors, and then `link true` and an address |
| Reset the board and start the program, 10 times in total | An address each time. The start time is almost the same |
| Build with an incorrect password of 8 or more characters | `cyw43: password is not correct` |
| Start a second board on the same network, if there is one | Its address is different, and the two boards reply at the same time |

#### 4. Report

Record these items for each board:

1. The board, and its revision from the text on the board.
2. The output of `git log -1 --format=%h` in `ndm`, and of `tinygo version`.
3. The complete console output of steps 1 and 2, without the name of the network.
4. The result of each check in step 3.

If a check fails, start the program again before you change something. Record if the result is the same.

### PICO-8

`p8pi` uses `framebuffer` and the USB host code together. It is in the [pico8](https://github.com/davecheney/pico8) repository, on the `rpi-framebuffer` branch, and it is for the 3B.

```sh
git clone -b rpi-framebuffer https://github.com/davecheney/pico8
cd pico8/cmd/p8pi
tinygo build -target=raspberrypi-3b -opt=2 -tags=localcart -o p8pi.elf .
```

Without `-tags=localcart`, it runs a small demo in place of Celeste. `go.mod` selects a commit of `ndm` that contains the USB host code.

| Check | Expected result |
|---|---|
| Console | `screen`, with the size and the scale |
| Picture | Celeste in the middle of the screen. The ice in the first room is blue. If it is orange, red and blue are exchanged |
| Keyboard | Z or C jumps, X or V dashes, and the arrow keys move |
| Speed | A `tick` line every 10 seconds. `late` remains 0 |

## Open questions

1. Is `Start` the right name? 39 `Device` types in `x/drivers` have a `Configure` method with no parameters, which does the same job.
