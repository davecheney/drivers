# New driver model: GPIO, SPI, I2C, REPL and DWC2 USB host

Status: draft 35, 2026-12-27. This is the design for the `ndm` branch.

| Package | State |
|---|---|
| `gpio` | RP2040 output pins, open-drain pins, and inputs with interrupts. ATmega328P output pins. Raspberry Pi banks, with output and input pins |
| `i2c` | RP2040 controller and a bus in software |
| `repl` | `Output`, `SPI`, `I2C` and `Display` commands |
| `spi` | RP2040 and ATmega328P controllers, and `Do` |
| `st7735`, `st7789` | Use `spi.Conn` and `gpio.Output` |
| `tmp102` | Uses `i2c.Conn` |
| `ssd1306` | Uses `i2c.Conn` or `spi.Conn` |
| `dma` | Buffers for the BCM283x |
| `usbhcd` | Hubs, and the DWC2 controller |
| `usbhid`, `usbmsc` | Keyboard, mouse and disk |
| `encoders` | A rotary encoder on two `gpio.Interrupt` pins |
| `eth` | The LAN9512 and LAN9514 of the Raspberry Pi |
| `sdhcd` | The SDHCI controller of the BCM283x, and the registers and data of SDIO devices. See [SDIO](#sdio) |
| `cyw43` | Starts the firmware of the BCM43430 Wi-Fi chip. No network yet. See [SDIO](#sdio) |
| `sdcard`, `block` | Design only, not agreed, on hold. See [Storage](#storage) |
| `framebuffer` | The BCM283x and the BCM2711 |

## Goal

This design has eight parts. The driver parts use the same rules for construction and `Start`.

- **A GPIO output pin** is the small proof. It shows that a driver behind an interface can cost the same as `machine.Pin`.
- **An SPI bus with an ST7735 display** shows how a device uses a bus.
- **An I2C bus with a TMP102 temperature sensor** shows a bus where each transfer is a complete transaction.
- **A REPL** operates the devices from a serial terminal, for experiments.
- **USB host** is the main work.
- **An SD card** shows a device that a program opens at run time.
- **A framebuffer** shows a device that is only memory.
- **Ethernet** shows a USB device that moves frames for a network stack.

A TinyGo program can use a keyboard, a mouse and a disk on the USB port of these boards:

| Board | Chip | Path to the USB ports |
|---|---|---|
| Zero W | BCM2835 | DWC2 directly |
| Pi 1B | BCM2835 | DWC2, then a LAN9512 hub |
| Pi 2B | BCM2836 | DWC2, then a LAN9514 hub |
| Pi 3B | BCM2837 | DWC2, then a LAN9514 hub |

All four use the same DWC2 controller, so they need one controller driver.

The GPIO, SPI and I2C parts use the RP2040.

Everything else is out of scope: other USB controllers and other boards.

## Package rule

**A package is a class of device, as a uclass in U-Boot.** For example, `gpio`, `spi`, `i2c` and `usbhcd`.

- **The package has the interface of the class and its helpers.** These are available for all targets.
- **Each other file is a driver for that class.** For example, `usbhcd/dwc2.go` contains `usbhcd.NewDWC2`, and `spi/pl022.go` contains `spi.NewPL022`.
- **Build tags select the drivers.** `usbhcd.NewDWC2` is available only for a chip that has this controller.
- **The names of the USB packages start with `usb`.** So `usbmsc.Disk` is clear without its import path.

## Methods and functions

**An interface contains only the methods that each driver must write.** Everything that uses only those methods is a function in the package of the class.

- `i2c.Bus` has `Transfer`. `i2c.ReadRegister` and `i2c.WriteRegister` are functions.
- `spi.Bus` has the transfer methods. `spi.Do` is a function.
- U-Boot has the same division. A driver supplies `struct blk_ops`, and callers use `blk_read`.

A new helper then operates with all drivers, and no driver changes.

## Constraints

These apply to the USB host targets.

- **There are no interrupt handlers on these targets.** The driver must poll.
- **BCM2835 has no goroutines.** The API must work from one loop.
- **The program inherits its cache and MMU settings from U-Boot.** DMA buffers need cache maintenance.

## USB host design

There are three layers. Each one uses the layer below it through an interface.

| Layer | Contents | Package |
|---|---|---|
| Class drivers | Keyboard, mouse, disk | `usbhid`, `usbmsc` |
| `Host` | Enumeration, addresses, descriptors, hubs | `usbhcd` |
| `Controller` | DWC2, MUSB | `usbhcd`, `dwc2.go`, `musb.go` |

The program declares them as package variables. There is no registry and no lookup by name.

```go
var (
	keyboard = &usbhid.Keyboard{}
	disk     = &usbmsc.Disk{}

	usb = &usbhcd.Host{
		Controller: usbhcd.NewDWC2(),
		Drivers:    []usbhcd.Driver{keyboard, disk},
	}
)
```

### Construction

**A reference to a device is a reference to a fully configured device.** The configuration is part of the value, and there is no `Configure` method.

A program constructs a device with a struct literal, or with a helper that returns the value.

- **Construction does not wait or transfer data.** A helper has no error result.
- **Construction does not write registers.** A file for a board can then declare all the devices of the board, and a device that a program does not use has no effect. A GPIO pin follows this rule too. See [GPIO pin](#gpio-pin).
- **An incorrect pin number is an error in the source,** and the helper panics.
- **A required value is a parameter of a helper.** Go accepts a literal with missing fields, so a literal alone cannot enforce a required value.
- **An optional value is an exported field.** Its zero value is a documented default.
- **State is in fields that are not exported.** Their zero value is correct.

`NewDWC2` has no parameters. Each supported chip has one controller, at an address that the build tags select.

### Start

A device has a `Start` method only if its setup waits, transfers data or can fail at run time.

`Start() error` operates the hardware for the first time. It has no parameters, because the value already contains the configuration.

```go
func main() {
	if err := usb.Start(); err != nil {
		println(err.Error())
		return
	}
	for {
		if err := usb.Poll(); err != nil {
			println(err.Error())
		}
		// use keyboard and disk
	}
}
```

- **`Start` is in the `Controller` interface,** because it is the same for each driver. `Host.Start` starts its controller, so the program cannot start them in the wrong order.
- **`Host.Start` does not enumerate.** `Poll` checks the ports, and enumerates a device when it finds one. This takes more than 100 ms.
- **The program does not start a USB device,** because a person can plug it in at any time. `Host` calls `Attach` and `Detach` instead. `keyboard` is fully configured without a keyboard. It has no device until `Attach`.
- **`Poll` returns the error of a device that does not attach.** It tries each device two times, and then again only after a person connects it again.

### Controller

```go
type Controller interface {
	Start() error
	Port() PortStatus
	ResetPort() error
	Control(d *Device, s Setup, data []byte) (int, error)
	Transfer(ep *Endpoint, data []byte) (int, error)
}
```

- `Transfer` on a bulk endpoint waits for completion, with a timeout.
- `Transfer` on an interrupt endpoint has one packet, and returns `ErrNAK` immediately if the device has no data.
- `Device` contains its parent hub and port, because split transactions need them.

### There is no root hub

**A controller has a port. A hub is a device that has more ports.** `Host` does not show the controller as a hub, and `usb 0 tree` starts at the first device. That device has address 1 and no parent.

Linux and U-Boot show each controller as a root hub. This is a convention of their software, and USB does not require it. No packet goes to a root hub, because the root port is a register of the controller. The driver answers the hub requests itself, with descriptors that it supplies.

- **The convention has value for Linux.** One hub driver operates all ports, and programs see all ports in the same way.
- **It has little value here.** `Port` and `ResetPort` are two small methods, and the root port and the hubs use the same code to attach a device.
- **The DWC2 and the MUSB have one root port.** For a controller with more, for example xHCI, the interface needs the number of ports, and a port number in both methods.

### USB test package

`internal/usbtest` has a simulated controller, hubs and devices. The tests of `usbhcd`, `usbhid` and `usbmsc` use it.

### Class drivers

```go
type Driver interface {
	Match(i *Interface) bool
	Attach(h *Host, i *Interface) error
	Detach()
	Poll(h *Host)
}
```

A person plugs in devices, so some matching happens at run time. `Host` offers each interface of a new device to the drivers in its list. The first free driver that matches it owns it.

`Match` and `Attach` are separate, so "not my device" is different from "my device, but it failed". When a device is unplugged, `Host` calls `Detach`. For a hub, it detaches the devices below the hub first. A driver with no device returns an error from its methods.

Each driver value handles one device. A program that supports two keyboards lists two `Keyboard` values. `Host` records which driver has a device, so a driver does not check this.

**`Host` operates the hubs itself.** A program does not list them, so it does not need to know how many hubs there are.

| Driver | Protocol | API for programs |
|---|---|---|
| `usbhid.Keyboard` | HID boot | `Read` returns the next key event |
| `usbhid.Mouse` | HID boot | `Read` returns the motion and the buttons |
| `usbmsc.Disk` | Bulk-only, SCSI | `Size`, `ReadBlocks` and `WriteBlocks` |

### DMA buffers

The DWC2 has its own DMA engine, so it does not use a DMA channel of the chip. It needs memory that it can share with the program.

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

### DWC2 driver

The driver uses one host channel, one `dma.Buffer` and no interrupts. U-Boot has the same design in `drivers/usb/host/dwc2.c`. It copies the data, so a program can use any slice.

`GAHBCFG` has the value of the Linux driver for this chip. Its bit 4 makes the controller wait until its data is in memory. U-Boot does not set this bit.

**Split transactions are the difficult part.** The hub on the Pi 1B, 2B and 3B is high-speed, and most keyboards and mice are low-speed or full-speed. The hub translates between them. High-speed disks do not need this, and the Zero W does not need it for a device directly in its port.

A split transfer has two parts for each packet. The start split sends the request to the hub, and complete splits ask for the result.

- **For control and bulk transfers, the time is not important.** The driver repeats the complete split until the hub has a result.
- **For interrupt transfers, the hub retains the result for a short time.** The driver starts in one of the first 4 microframes of a frame. It then asks in the second, third and fourth microframe after the start. So a poll of a keyboard can wait for up to 1 ms.
- **After an error, the driver clears the buffer of the hub.** Otherwise the hub can refuse the transfers of other devices.
- **`usbhcd/dwc2_transfer.go` contains this logic without registers.** Its tests simulate the hub and its microframes, because QEMU has no split transactions.

### MUSB driver

The AM335x has two controllers from Mentor Graphics. `NewMUSB1` returns the one of the type A connector of the BeagleBone Black. The host, the hubs and the class drivers did not change for it.

- **Each endpoint of a device has its own channel.** The controller has 15 channels, and also one for control transfers. A channel is free again when a different device receives the address.
- **An interrupt request stays active between polls.** The controller asks the keyboard again by itself, so a poll without a report reads only a few registers. The DWC2 driver can wait for up to 1 ms.
- **The controller does the split transactions.** The driver writes only the address and the port of the hub.
- **It uses no DMA.** The program copies each packet to or from the FIFO.

A Lenovo keyboard (17ef:6047) works directly in the connector. Hubs, disks and a disconnection are not checked.

## GPIO pin

**This section is a design. The code still has `NewOutput`, which sets up the pin during construction.**

A `Pin` contains the number and the polarity of a pin. The board selects these two values. The driver that uses the pin selects its direction.

```go
// In a file for the board. This writes no registers.
var LED = gpio.NewPin(25, gpio.ActiveHigh)

// In a program.
led := LED.Output()
led.Set(true)
```

- **`NewPin` writes no registers.** It panics if the chip does not have that pin number.
- **`Pin` has no `Set` and no `Get`.** They are methods of the result of `Output` or `Input`. A program that does not set up its pin does not compile.
- **`Output` sets the pin to inactive, then enables the output.**
- **`Set(true)` makes the signal active.** For an active-low pin, that is a low level. The code that uses the pin does not need to know the polarity. `machine.Pin.Set(true)` means a high level, so an existing driver must change when it receives a `gpio.Pin`.
- **A method for a feature exists only on a chip that has the feature.** An example is `InputPullUp`. On a chip without pull-ups, a program that calls it does not compile.
- **The zero value is no pin.** `Valid` reports whether there is a pin. A device uses it for an optional pin.
- **There is no ownership check.** U-Boot records the owner of each pin, because its device tree and its shell select pins at run time. A TinyGo program names its pins in its source. `machine.Pin` has no check either.

### Pins in a device

A device has a `Pin` field for each pin, and sets up the pins in its `Start`. The results are in fields that are not exported.

```go
type Device struct {
	DC    gpio.Pin // active for data, inactive for commands
	Reset gpio.Pin // optional

	dc, reset gpio.OutputPin
}

func (d *Device) Start() error {
	d.dc = d.DC.Output()
	if d.Reset.Valid() {
		d.reset = d.Reset.Output()
	}
	...
}
```

`spi.Do` sets up the CS pin of a connection before its first transfer.

### Change of direction

A program can use one pin as an output and then as an input. It retains the `Pin`, and calls `Output` or `Input` for each change. A keypad without diodes needs this.

```go
row.Output().Set(true)
...
in := row.Input()
```

After `Input`, the program must not use an earlier result of `Output`. The compiler does not detect this.

### The pin is opaque

```go
type Pin struct{ pin bits }
```

Each chip has its own type for `bits`. A program cannot depend on it.

| Chip | `bits` | Contents |
|---|---|---|
| ATmega328P | `uint8` | 5 bits for the number, 1 for valid, 1 for the polarity |
| RP2040 | `uint32` | The same, with space for more |
| AM335x | `uint32` | 7 bits for the number, from 0 to 127. GPIO1_21 is 53 |
| BCM283x | `uint32` | The number, and 1 bit for a pin of the firmware |

The result of `Output` can have a different form. On the ATmega328P it contains the address of the port and the mask, so `Set` does not calculate them.

A test on the host needs pins that record their changes. On the host, `bits` contains a reference to such a pin.

### Result

I compared a prototype with the present code. The sizes are flash in bytes.

| Program | Target | Present | `Pin` |
|---|---|---|---|
| One LED | `pico` | 9848 | 9848 |
| One LED, from a file with an LED, 16 more pins and a display | `pico` | 10184 | 9848 |
| The display from that file | `pico` | 13400 | 13544 |
| One LED | `arduino` | 928 | 928 |
| Six pins | `arduino` | 816 | 816 |
| One pin, and one pin in a device | `arduino` | 800 | 848 |

- **`Set` compiles to one store if the compiler knows the pin.** On the ATmega328P this is one `sbi` or `cbi` instruction. It applies to a result of `Output` in a local variable.
- **In a device, `Set` reads the pin from RAM.** `Start` stores the result of `Output` at run time, so the compiler does not know the pin. On the present code a static pin in one device compiles to one store.
- **On the ATmega328P, `Set` in a device is not atomic.** It reads the port, changes one bit and writes the port. An interrupt handler must not change a pin of the same port. `machine.Pin` has the same limit when the pin is not a constant.
- **On the ATmega328P, `Set` and `Output` must not call other functions that take the pin.** If they do, `-opt=z` does not evaluate the pin at compile time.

`TestOutputOneStore` must check a local result of `Output`, and no longer a static pin in a device.

### Not solved

- **Two devices on one SPI bus.** The CS pin of a device is not an output before its first transfer. If the level of the pin is low, that device can answer a transfer to the other one. A program must set up both pins before the first transfer. A function in `spi` can do this.
- **Pins of an I2C expander.** `Pin` has no space for a reference to the expander. No driver on this branch needs one.

### Banks

`gpio.Bank` remains for the REPL, which selects pins at run time. `Output` and `Input` of a bank use the same setup as a `Pin`.

- **`State` reads the function and the level of a pin,** and does not change the pin. The REPL uses it to show all the pins.
- **The AM335x has four banks of 32 pins.** `New(1)` returns bank 1, and its pin 21 is GPIO1_21 in the documents of the chip.
- **The ESP32-C3 has one bank of 22 pins.** `State` shows the pins of the flash and the USB port as pins of another device.
- **The Raspberry Pi 3B has two banks.** `NewFirmware` returns the second one. Its 8 lines are on a chip that only the firmware can use, so each operation is a mailbox message. The two LEDs are on lines 2 and 7.
- **The ATmega328P does not have a bank yet.**

A logic analyser showed the correct pulses from the REPL, with the last pin as active low: GPIO17, 27, 22 and 23 of a Raspberry Pi 3B, and GP2 to GP5 of a Pico.

### Open-drain pins

```go
type OpenDrain interface {
	Set(low bool)
	Get() (low bool)
}
```

The I2C bus in software needs pins that it can pull low, release and read. `Pin.OpenDrain` releases the pin and enables its pull-up. It does not use the polarity, because only a low level is active on such a wire.

On the RP2040, `Pin.InputPullUp` returns an input pin for a switch to ground. The ATmega328P has no inputs. There are no other pulls.

### Pin interrupts

The RP2040 is the first chip, and the rotary encoder in `encoders` is the first device.

```go
// Interrupt is an input that calls a function when its signal changes.
type Interrupt interface {
	Input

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
	A: gpio.NewPin(17, gpio.ActiveLow),
	B: gpio.NewPin(18, gpio.ActiveLow),
}
```

Its `Start` calls `InputPullUp` on the two pins, because the switches of an encoder connect them to ground.

- **The handler is not a parameter of the constructor.** It is a method of the device that contains the pin, and Go reports an initialization cycle. A change could also occur before the device is ready.
- **`OnChange` returns an error,** because a chip can have fewer interrupt channels than pins. The nRF52 has 8.
- **A handler must not wait, allocate memory or use a bus.** It records the change, and the main code does the work.

The limits are:

- **The Raspberry Pi and the BeagleBone Black do not have it.** TinyGo has no interrupt handlers for them, so their drivers poll.
- **A program cannot use `OnChange` and `machine.Pin.SetInterrupt` on the same chip.** TinyGo accepts only one handler for each interrupt.
- **A short pulse can end before the handler reads the pin.** The handler then receives only the last state.

U-Boot has no interrupts in its GPIO class.

The core that calls `OnChange` runs the handler, as in `machine`.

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
var SPI0 spi.Bus = spi.NewPL022(rp.SPI0, 18, 19, 16) // SCK, SDO, SDI

var Display = &st7735.Device{
	Conn: spi.Conn{
		Bus:       SPI0,
		CS:        gpio.NewPin(17, gpio.ActiveLow),
		Frequency: 8_000_000,
	},
	DC:    gpio.NewPin(20, gpio.ActiveHigh),
	Reset: gpio.NewPin(21, gpio.ActiveLow),
}
```

- **`spi.Bus` is an interface.** The controller driver for each chip implements it. A bit-banged bus and a fake for tests can implement it too.
- **The pins are parameters of a helper,** because they are required. In a literal, a missing SDI would silently be pin 0.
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
err := spi.Do(&d.Conn, spi.Mode0, d, func(tx spi.Tx, d *Device) error {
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

`st7735.Device` is the first driver that uses `Conn`. All its configuration is in exported fields, and a zero size means the default of the model.

- **Each drawing operation is one transaction.** It contains the window commands and all pixels.
- **Drawing does not allocate memory.** `Start` allocates a buffer for one line.
- **All methods return the errors of the bus,** except `SetPixel`, because `drivers.Displayer` has no result for it.
- **The cost is small.** The test pattern uses 8676 bytes of flash at `-opt=z`, against 8112 with the upstream driver and `machine.SPI`.
- **The scroll methods are not in this version.** The upstream code has a note that they are broken.

### ST7789

`st7789.Device` has the same structure as `st7735.Device`. It also has fields for the frame rate, the vertical sync and the gamma.

- **It sends the same bytes as the upstream driver.** I compared 16 combinations of rotation, size and offset. The one difference is a window command without effect, which the new driver does not send.
- **`Sync` returns an error if the display does not report its scan line.** The upstream driver does not return in that case, for example if the bus has no SDI wire.
- **`SetColorFormat` is not in this version.** It prevents correct drawing, and `DeviceOf` selects the format.
- **`ColumnOffset` and `RowOffset` have no effect with `Rotation0`,** as in the upstream driver. A panel that is not at the start of the memory in that rotation does not display correctly.

`st7735` and `st7789` contain the same code for windows and drawing. A helper for this class of display can replace both copies, after both drivers operate on hardware.

## I2C

`machine.I2C` has the same problem as `machine.SPI`: it contains the registers, the driver, the pins and the speed.

```go
var I2C0 i2c.Bus = i2c.NewRP2040(rp.I2C0, 4, 5, 400_000) // SDA, SCL, maximum speed

var Temp = &tmp102.Device{Conn: i2c.Conn{Bus: I2C0, Address: tmp102.Address}}

type Bus interface {
	Transfer(address uint8, prefix, w, r []byte) error
}
```

- **The speed belongs to the bus.** Each device sees all clock pulses, so the slowest device sets the limit. In SPI, the speed belongs to the device.
- **The address belongs to the device,** and is in its `Conn`.
- **There is no `Do`.** One `Transfer` is a complete transaction, from the start condition to the stop condition.
- **`prefix` is a register number or a command.** `Transfer` writes `prefix` and `w` as one message. Without `prefix`, a driver must copy both into one buffer.
- **`ReadRegister` and `WriteRegister` are helpers of the class.** They do not allocate memory.
- **There is no `Start`.** The first transfer starts the bus, as for SPI. Incorrect pins or an impossible speed return an error from that transfer.
- **A reserved address returns an error.** This includes zero, so a `Conn` without an address does not send a general call.
- **A transfer without data sends only the address of a write.** The result is nil or `ErrNoDevice`, and the device receives no data. This finds a device that does not accept reads, and a read of one byte does not.
- **Each transfer has a timeout.** After a timeout, the RP2040 driver resets the controller before the next transfer.

There are four buses:

| Constructor | Pins |
|---|---|
| `NewRP2040` | The pins that the controller can use |
| `NewAM335x` | The fixed pins of bus 0, 1 or 2 |
| `NewESP32C3` | Any two pins, except those of the flash and the USB port |
| `NewBitBang` | Any two `gpio.OpenDrain` pins, on any chip |

The controllers of the RP2040 and the AM335x cannot send an address without data. For such a transfer, these drivers use the bus in software on the same pins, and then reset the controller. Without the reset, the RP2040 controller sees a busy bus and the next transfer has a timeout.

On an Adafruit MacroPad RP2040, a scan finds devices at `21` and `26`. The device at `21` does not accept reads. A test with 24000 transfers, with and without data, had no errors at 100 kHz and at 400 kHz.

On a BeagleBone Black, `NewAM335x(0, 400_000)` finds the same devices as U-Boot, and reads the same data from the EEPROM.

On a XIAO ESP32-C3, `NewESP32C3(6, 7, 100_000)` finds an SSD1306 display at address 3c. A test with 3000 transfers of random lengths up to 100 bytes had no errors, at 100 kHz and at 400 kHz. The test also wrote to an address without a device. **The FIFO protection bit, `FIFO_PRT_EN`, must stay on.** Without it, the controller reads more bytes than it sends, and the next transfer sends an incorrect address.

`tmp102.Device` has no `Start`, because the sensor measures from power-on. The example uses 13368 bytes of flash at `-opt=z`, against 10876 with the upstream driver and `machine.I2C`. Most of the difference is the timeout, the error texts and type data.

### SSD1306

This display controller connects to I2C or SPI. `Device` has one `Conn` field, and its type selects the bus.

```go
var Display = &ssd1306.Device{
	Conn:   &ssd1306.I2C{Bus: I2C0, Address: ssd1306.Address_128_32},
	Buffer: make([]byte, 128*64/8),
}

var Display = &ssd1306.Device{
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

`examples/lorenz` is the same program as on the fork's `dev` branch, with the new drivers. The SparkFun MicroView has an ATmega328P with 2048 bytes of RAM, and a 64x48 display on SPI.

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

The first SDIO device is the Wi-Fi chip of the Zero W and the 3B. Steps 1 and 2 of this design are written, and need the hardware checks.

### The class is the controller

**`sdhcd` is the class of controllers for the SD bus,** as `usbhcd` is for USB. The bus has a clock, a command wire and data wires. Memory cards, eMMC and SDIO devices connect to it.

U-Boot and Linux use the name `mmc`, which is an old type of memory card. A Wi-Fi chip is not a memory card.

| USB | SD | Contents |
|---|---|---|
| `usbhcd` | `sdhcd` | The controllers, and the commands that all devices use |
| `usbmsc` | `sdcard` | A memory card |
| `eth.LAN95xx` | `cyw43` | A network device on the bus |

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

**The program does not call `Open`.** The driver of the device does, because it must first switch the power on. The Wi-Fi chip is always on the board, so its driver is a package variable. It does not have the problem of a memory card that a person can change.

```go
var wifi = &cyw43.Device{
	Controller: sdhcd.NewSDHCI(),
	Power:      gpio.NewFirmware().Output(1, gpio.ActiveHigh),
	Firmware:   firmware,
	Settings:   settings,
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

The steps are from `brcmfmac` in Linux. Linux finds the addresses of the cores in a table of the chip. `cyw43` has them as constants, and they are the same as in the CYW43439 of the Pico W.

**`cyw43` starts in step 2, not in step 3.** The firmware loader is a part of the driver, and it has host tests there.

### The firmware files

The program supplies two files, and `examples/cyw43` puts them in the ELF file with `go:embed`. They are not in this repository. The firmware has the licence `binary-redist-Cypress`, which is in `debian/copyright` of `RPi-Distro/firmware-nonfree`. Read it before the download.

| Field | File in Linux | Contents |
|---|---|---|
| `Firmware` | `brcmfmac43430-sdio.bin`, 399344 bytes | The program of the chip |
| `Settings` | `brcmfmac43430-sdio.txt`, 1121 bytes | The crystal, the antenna and the power of the board. `Start` removes the comments and converts it |

These commands download them:

```sh
url=https://raw.githubusercontent.com/RPi-Distro/firmware-nonfree/bookworm/debian/config/brcm80211
curl -fLo examples/cyw43/firmware.bin $url/cypress/cyfmac43430-sdio.bin
curl -fLo examples/cyw43/settings.txt $url/brcm/brcmfmac43430-sdio.txt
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
| 3 | `cyw43` with `Send`, `Receive` and `Link` as in `eth.LAN95xx` | `examples/eth` on Wi-Fi |

### Tests for step 1

- **Host tests** use a simulated SDIO device. It refuses a command in the incorrect order, and it is busy for the first replies to CMD5.
- **QEMU** has the controller and no SDIO device. The driver sent commands to an SD card there, and the replies were correct. `Open` returned an error after 1 second.
- **`examples/sdio`** switches the power off and on, opens the device, and prints its vendor, product and number of functions. The expected ID on both boards is `02d0:a9a6`.

### Tests for step 2

- **Host tests of `sdhcd`** move data to a simulated device. It refuses a command if the block size or the number of blocks is not correct.
- **Host tests of `cyw43`** use a simulated chip with a memory and three cores. Its processor starts only if the resets, the clocks, the firmware and the settings are correct.
- **QEMU** wrote and read 511 blocks of an SD card with 4 data wires, and the data was correct.
- **`examples/cyw43`** starts the firmware and prints the time that this took.

### Not solved

1. **Does the firmware of the Pi start the 32 kHz clock?** Step 1 shows this. If the ID is not correct or there is no reply, the driver must start the clock. The example connects GPIO43 on the Zero W, as Linux does.
2. **Can `cyw43` use the protocol code of `soypat/cyw43439`?** That driver is for the chip of the Pico W, on SPI.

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

### Changes to `usbmsc`

`usbmsc.Disk` attaches to a new disk when a person changes the disk. A mounted filesystem then writes to the wrong disk. The program must open a disk too, for example with `usbmsc.Open(disk)`. The opened value becomes a `block.Device`.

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
var HDMI = &tda19988.Device{Bus: i2c.NewAM335x(0, 400_000)}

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

## Ethernet

The LAN9512 and the LAN9514 of the Pi 1B, 2B and 3B are a USB hub with an Ethernet device behind it. The device has the USB ID `0424:ec00`.

```go
nic = &eth.LAN95xx{MAC: eth.VideoCoreMAC}

usb = &usbhcd.Host{
	Controller: usbhcd.NewDWC2(),
	Drivers:    []usbhcd.Driver{nic},
}
```

```go
func (d *LAN95xx) Link() bool
func (d *LAN95xx) Send(frame []byte) error
func (d *LAN95xx) Receive(frame []byte) (int, error) // 0 if there is no frame
```

- **The driver moves frames and has no network stack.** The example connects it to `lneto`. Another stack can use the same three methods.
- **`eth` has no interface.** It has only one driver, and no function that accepts two.
- **`MAC` is a function,** because the board has no EEPROM for the address. `VideoCoreMAC` asks the firmware for it with tag `0x10003`. The driver calls it when the device attaches.
- **It is a `usbhcd.Driver`.** It does not know which controller it uses.

### Frames

- **`Receive` does not wait.** The device sends an empty packet when it has no frame. Linux selects NAK instead, but `usbhcd` repeats a bulk transfer after a NAK until its timeout.
- **One transfer has one frame.** The device can put more frames in one transfer, which is faster and needs a larger buffer. `Receive` accepts more than one frame, but the driver does not request it.
- **`Send` adds an empty packet if the transfer fills its last USB packet,** as Linux does.
- **The buffers are part of `LAN95xx`.** `Send` and `Receive` do not allocate memory.

### Link

**`Attach` does not wait for a cable.** `Poll` reads the PHY one time each second. When there is a link, it sets the device to full or half duplex, as the PHY agreed with the other end.

### Example

`examples/eth` operates USB, the driver and the stack from one loop, because the BCM2835 has no goroutines in TinyGo. It has one connection at a time. It does not renew its address.

### Tests

- **Host tests** use a simulated LAN95xx on the bus of `internal/usbtest`. It refuses registers and frames that the device does not accept.
- **QEMU has no LAN95xx.** It checks only the start of the example and the request for the MAC address.

### Later

- **Other devices,** for example CDC Ethernet, or the CPSW of the BeagleBone Black. The second one shows whether `eth` needs an interface.
- **More frames in one transfer,** if the speed is important.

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

`examples/console` shows a REPL on the monitor of a BeagleBone Black and on its serial port. The input comes from a USB keyboard and from the serial port. A key that a person holds down does not repeat, because the keyboard leaves this to the host.

### Not solved

1. **ANSI escape sequences.** The console ignores the escape character and shows the characters after it.
2. **Characters that are not in ASCII.** `tinyfont` has fonts that contain them.

## REPL

A REPL lets a person operate the devices of a program from a serial terminal. U-Boot has the same type of commands: `gpio`, `i2c`, `spi`, `sf` and `usb`. When we add a device to `ndm`, we can add a command to experiment with it.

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
- **For `usb`, the index selects a host.** `usb 0 tree` prints its devices.
- **For `i2c`, the index selects a bus,** and the person types the address. The scan needs this. It sends each address without data, to find also the devices that do not accept reads. `i2c 0 probe 50` does the same for one address.
- **A register number with 4 digits has 2 bytes.** `i2c 0 read 50 0000 16` reads an EEPROM that needs 2 bytes.
- **A command is for devices that the program declares.** `repl.Output` operates only the pins in its list.
- **`repl.GPIO` operates all the pins of a bank.** The index selects the bank, and the next number is the pin. There is no protection: `gpio 0 14 output` stops the serial console of a Raspberry Pi.
- **A command uses the same interface as a program.** `repl.Output` accepts any `gpio.Output`. A new chip needs no new command.
- **A new class of device adds one function that returns a `Command`.** A program that does not use it does not contain it.
- **`Poll` processes the bytes that are available, and does not wait.** The program calls it from its main loop, as it calls `Host.Poll`. This also works on BCM2835, which has no goroutines.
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

## USB tests in QEMU

`examples/usbhcd` and a disk test ran on QEMU's `raspi1ap` machine.

| Test | Result |
|---|---|
| Keyboard, mouse or disk directly in the port | Works |
| Hub with a keyboard, a mouse and a disk | All attach |
| Disk behind two hubs | Works |
| Remove a keyboard, and connect one to another port | The free driver receives it |
| Remove the hub | All drivers detach |
| Read 299 blocks, write 300 blocks | The checksums match the image |

QEMU does not do the setup that U-Boot does, so its TinyGo source has a small patch for the stack pointer and the UART. QEMU has no caches and no high-speed hub.

## Where the code lives

All of it is in a long-lived fork of `tinygo.org/x/drivers`, on a branch named `ndm`, for new driver model. The fork retains the module path, so its packages can use the other drivers.

**Any existing code on `ndm` can be changed or deleted.** The fork does not have to be compatible with upstream. When we need an existing driver, we change it to follow these rules.

| Package | Contents | Targets |
|---|---|---|
| `gpio` | `Output`, `Bank`, and one file for each chip family | RP2040, ATmega328P, BCM283x, AM335x, ESP32-C3 |
| `spi` | `Bus`, `Conn`, `Tx`, and one file for each controller | RP2040, ATmega328P |
| `repl` | `REPL`, `Command`, and one function for each class of device | all |
| `i2c` | `Bus`, `Conn`, the bus in software, and one file for each controller | RP2040, AM335x, ESP32-C3 |
| `st7735`, `st7789`, `tmp102`, `ssd1306` | The existing drivers, changed to use a `Conn` | all |
| `dma` | `Buffer`, and one file for each chip family | BCM2835, BCM2836, BCM2837 |
| `usbhcd` | Interfaces and `Host` | all |
| `usbhcd`, `dwc2.go` | The controller driver | BCM2835, BCM2836, BCM2837 |
| `usbhcd`, `musb.go` | The controller driver | AM335x |
| `usbhid`, `usbmsc` | The class drivers | all |
| `eth` | `LAN95xx`, a USB driver | all |
| `eth`, `videocore.go` | The MAC address of the board | BCM2835, BCM2836, BCM2837, BCM2711 |
| `framebuffer` | `Buffer`, `Flush`, and one file for each controller | BCM2835, BCM2836, BCM2837, BCM2711 |
| `console` | Text on a `Buffer`, with a font from `tinyfont` | all |
| `sdhcd` | `Controller`, `Open`, and the registers and data of a device | all |
| `sdhcd`, `sdhci_bcm283x.go` | The controller driver | BCM2835, BCM2836, BCM2837 |
| `cyw43` | The BCM43430 | all, with an `sdhcd.Controller` |
| `encoders` | `Quadrature`, a rotary encoder | all, with pins that implement `gpio.Interrupt` |
| `examples/console` | A REPL on a monitor | `beaglebone-black` |
| `examples/gpio` | Blink | `pico` |
| `examples/lorenz` | The Lorenz attractor | `examples/lorenz/microview.json`, on the MicroView, and `xiao-esp32c3` with an SSD1306 on I2C |
| `examples/macropad-rp2040` | Shows the keys, the encoder and an I2C scan on the display | `macropad-rp2040` |
| `examples/macropad-rp2040-synth` | A small synthesizer | `macropad-rp2040` |
| `examples/usbhcd` | Prints keys, mouse motion and the start of a disk | the four boards |
| `examples/eth` | A web server that gets its address with DHCP | the 1B, 2B and 3B |
| `examples/sdio` | Prints the ID of the Wi-Fi chip | the Zero W and the 3B |
| `examples/cyw43` | Starts the firmware of the Wi-Fi chip | the Zero W and the 3B |
| `examples/framebuffer` | Colour bars, and a zoom into the Mandelbrot set | the four boards and the Pi 4B |

- **`gpio` is the first package.** It receives a new chip family or a new feature only when another driver in the fork needs it.
- **The MacroPad examples also use drivers of the old model,** for the NeoPixels and the speaker. `ndm` has no PIO or PWM.
- **`gpio` uses only `device/...`.** `spi` and `i2c` also call `machine.CPUFrequency`. None of them needs a change to TinyGo.
- **`spi` and `repl` must not import `fmt`.** `encoding/hex` imports it, and added 42 KB to the SPI example. `strconv.ParseUint` adds 6 KB, because its errors quote the text. Use `internal/ascii` to parse and print numbers.
- **The USB example needs a TinyGo build with the Pi targets.** TinyGo 0.45.0 does not have them.

## Plan

1. `gpio` with the RP2040 output pin. This is complete.
2. `repl` with the `Output` command. This is complete.
3. `spi` with the RP2040 controller, a fake bus for unit tests, and a REPL command that sends bytes in one transaction.
4. `st7735` and `st7789`, changed to use `spi.Conn` and `gpio.Output`. These are written and need the hardware checks.
5. `i2c` with the RP2040 controller and a bus in software, `tmp102`, and a REPL command. These are written and the controller needs the hardware checks.
6. `ssd1306`, which connects to I2C or SPI. This is written and needs the hardware checks.
7. `framebuffer` with the VideoCore driver. This is written and needs the hardware checks.
8. Storage. The design is not agreed, and is on hold.
9. USB host, in these steps:

| Step | Work | Result |
|---|---|---|
| 1 | `usbhcd`, with attach and removal in `Poll`, the fake controller and unit tests | Complete |
| 2 | `dwc2.go`, with cache maintenance. It needs the hardware checks | Keyboard, mouse and disk on the Zero W. High-speed disks on the Pi 1B, 2B and 3B |
| 3 | Split transactions. They need the hardware checks | Keyboard and mouse on the Pi 1B, 2B and 3B |

10. `eth` with the LAN95xx driver. This is written and needs the hardware checks.
11. `sdhcd` and Wi-Fi, in the steps of [SDIO](#sdio). Steps 1 and 2 are written and need the hardware checks.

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
| `usbhcd` | Zero W, 1B, 2B, 3B | `tinygo build -target=raspberrypi-3b -o usb.elf ./examples/usbhcd` |
| `eth` | 1B, 2B, 3B | `tinygo build -target=raspberrypi-3b -o eth.elf ./examples/eth` |
| `sdio` | Zero W, 3B | `tinygo build -target=raspberrypi-3b -o sdio.elf ./examples/sdio` |
| `cyw43` | Zero W, 3B | `tinygo build -target=raspberrypi-3b -o cyw43.elf ./examples/cyw43`, after the download in [The firmware files](#the-firmware-files) |

Copy the ELF file to the boot partition. Then stop the automatic boot and start the program from the U-Boot prompt:

```
fatload mmc 0 ${loadaddr} usb.elf
bootelf ${loadaddr}
```

To load the program on the serial line in place of the SD card, build with `-no-debug`, type `loady ${loadaddr}`, and send the file with YMODEM. The examples do not return to U-Boot. Reset the board before the next program.

### Results

| Date | Board | Example | `ndm` commit | Result |
|---|---|---|---|---|
| 2026-12-27 | 3B | `framebuffer/mandelbrot`, one core and four cores | `64cf15b` | Pass, 656x512. No noise with `Flush`. Without it, the screen shows vertical lines of old pixels. The memory has a cache, and is as fast as other RAM |
| 2026-12-27 | 3B | Red and blue areas, `uint32` and `uint16` | with the correct pixel order | Pass. Before, `uint32` exchanged red and blue |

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

| Check of `examples/encoders/quadrature-interrupt` | Expected result |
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
| `lcd 0 rotate 1`, then `lcd 0 rect 0 0 20 20 00ff00` | A green square in the top left corner, with the display turned 90 degrees |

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
| `lcd 0 rotate 2` | The picture turns 180 degrees and touches the same edges |
| Remove the I2C display and connect it again | An error each second, and then the picture starts again |

A 128x64 SPI module on a `pico` needs one more check, because of the note in the upstream driver. The picture must be correct after 128 frames.

### USB host

`examples/usbhcd` prints `connect a device` when it is ready. The devices need USB, not Bluetooth.

| Board | Connect | Expected result |
|---|---|---|
| Zero W | A keyboard | Each key prints two lines, for pressed and released |
| Zero W | A mouse | Lines with the motion and the buttons |
| all | A USB 2.0 disk | The number of blocks, and the first 16 bytes. |
| all | Remove the disk and connect it again | The same lines again |
| 1B, 2B, 3B | Nothing | `usb 0 tree` prints the hub and the Ethernet device |
| 1B, 2B, 3B | A keyboard | The same lines as on the Zero W. Type fast for a minute, and look for missing keys |
| 1B, 2B, 3B | A keyboard, a mouse and a disk together | All three work |
| 1B, 2B, 3B | Remove the keyboard while a key is pressed | The key is released, and the other devices continue to work |

**The disk test is also the check of the cache maintenance.** If the bytes are different after each start, it is not correct.

### Ethernet

`examples/eth` prints `connect the Ethernet cable` when it is ready. The network needs a DHCP server.

| Check | Expected result |
|---|---|
| Connect the cable | `link true`, `asking for an address`, and then `open http://` with the address |
| `ping` the address for a minute | No packets are lost |
| `ping -s 1472` | The same. These are the longest frames |
| `ping -s 462` | The same. The reply and its header fill one USB packet of 512 bytes |
| Open the address in a browser, and load the page 20 times | The number of the request increases |
| Remove the cable for five seconds, and connect it again | `link false`, and then the same lines as at the start |
| Connect to a port that has only 10 Mb/s or half duplex | `ping` loses no packets |

### SDIO

`examples/sdio` needs no connections. Start it from the SD card, and write down the line that it prints.

| Line | Meaning |
|---|---|
| `02d0:a9a6, functions: 2` | Correct. The number of functions can be different |
| `sd: no reply` | The chip has no power or no 32 kHz clock, or a pin is not correct |
| `sd: reply or data is not correct` | The clock or the pull of a pin is not correct |
| `sd: device is not ready` | The chip has power, but the 32 kHz clock is possibly off |
| `sd: controller does not respond` | The controller has no power or no clock |

Start it 10 times. The result must be the same each time.

Then start `examples/cyw43`. It also needs no connections.

| Line | Meaning |
|---|---|
| `the Wi-Fi firmware started in`, and a time | Correct |
| `sd: reply or data is not correct` | The data wires or 25 MHz are not correct, because `examples/sdio` uses only the command wire |
| `cyw43: clock does not start` | The crystal of the chip does not run |
| `cyw43: not a BCM43430` | The board has a different Wi-Fi chip |
| `cyw43: core does not respond` | An address of a core is not correct |
| `cyw43: firmware does not start` | The processor does not run, or a file is not correct |
| `sd: device is not ready` | The processor runs, but the firmware did not make function 2 ready |

Start it 10 times too. The time must be almost the same.

### PICO-8

`p8pi` uses `framebuffer` and `usbhcd` together. It is in the [pico8](https://github.com/davecheney/pico8) repository, on the `rpi-framebuffer` branch, and it is for the 3B.

```sh
git clone -b rpi-framebuffer https://github.com/davecheney/pico8
cd pico8/cmd/p8pi
tinygo build -target=raspberrypi-3b -opt=2 -tags=localcart -o p8pi.elf .
```

Without `-tags=localcart`, it runs a small demo in place of Celeste. `go.mod` selects a commit of `ndm`. To test a local change, set its `replace` line to the path of this repository.

| Check | Expected result |
|---|---|
| Console | `screen`, with the size and the scale |
| Picture | Celeste in the middle of the screen. The ice in the first room is blue. If it is orange, red and blue are exchanged |
| Keyboard | Z or C jumps, X or V dashes, and the arrow keys move |
| Speed | A `tick` line every 10 seconds. `late` remains 0 |

## Related work

- **#4038** requests USB host support in TinyGo.

## Open questions

1. Is one device for each driver value acceptable?
2. Is `Start` the right name? 39 `Device` types in `x/drivers` have a `Configure` method with no parameters, which does the same job.
