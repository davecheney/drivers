//go:build bcm2835 || bcm2836 || bcm2837

package sdhcd

import (
	"device/bcm"
	"runtime/volatile"
	"time"
	"unsafe"

	"tinygo.org/x/drivers/internal/bcm283x"
)

// SDHCI is the Arasan controller, on GPIO34 to GPIO39. On the Raspberry Pi Zero W and 3B, this is the Wi-Fi chip.
type SDHCI struct {
	regs  *sdhciRegisters
	clock uint32 // the frequency of the controller
	last  time.Time
}

// NewSDHCI returns the SDHCI controller of the chip.
func NewSDHCI() *SDHCI {
	return &SDHCI{regs: (*sdhciRegisters)(unsafe.Pointer(uintptr(bcm.PeripheralBase + 0x300000)))}
}

// Registers and their bits, from include/sdhci.h in U-Boot. The controller accepts only accesses of 32 bits.
type sdhciRegisters struct {
	_               [2]uint32
	argument        volatile.Register32 // 0x08
	command         volatile.Register32 // 0x0c, and the transfer mode
	reply           [4]volatile.Register32
	_               uint32
	state           volatile.Register32 // 0x24
	bus             volatile.Register32 // 0x28, host and power control
	control         volatile.Register32 // 0x2c, clock, timeout and reset
	interrupts      volatile.Register32 // 0x30
	interruptEnable volatile.Register32 // 0x34
	signalEnable    volatile.Register32 // 0x38
}

const (
	commandShort      = 2 << 16
	commandCheckCRC   = 1 << 19
	commandCheckIndex = 1 << 20
	commandIndex      = 24

	stateBusy = 1<<0 | 1<<1 // command and data

	bus4Wires = 1 << 1
	busPower  = 0xf << 8 // 3.3 V, on

	clockEnable   = 1 << 0
	clockStable   = 1 << 1
	clockToDevice = 1 << 2
	resetAll      = 1 << 24
	resetCommand  = 1 << 25
	resetData     = 1 << 26

	interruptReply   = 1 << 0
	interruptError   = 1 << 15
	interruptTimeout = 1 << 16
	interruptCommand = interruptReply | 0xf<<16
)

// Two writes that are less than two SD clocks apart can cause the loss of the second one,
// drivers/mmc/bcm2835_sdhci.c in U-Boot. This is for 400 kHz.
const writeInterval = 6 * time.Microsecond

func (c *SDHCI) write(r *volatile.Register32, value uint32) {
	for time.Since(c.last) < writeInterval {
	}
	r.Set(value)
	c.last = time.Now()
}

// Start implements Controller.
func (c *SDHCI) Start() error {
	if err := c.readClock(); err != nil {
		return err
	}
	for pin := uint8(34); pin <= 39; pin++ {
		pull := uint32(bcm283x.PullUp)
		if pin == 34 { // the clock
			pull = bcm283x.PullNone
		}
		bcm283x.SetPull(pin, pull)
		bcm283x.SetFunction(pin, bcm283x.FunctionAlt3)
	}
	r := c.regs
	if err := c.reset(resetAll); err != nil {
		return err
	}
	c.write(&r.bus, busPower)
	c.write(&r.signalEnable, 0)
	c.write(&r.interruptEnable, interruptCommand)
	return nil
}

// readClock turns the controller on and reads its frequency.
func (c *SDHCI) readClock() error {
	// arch/arm/mach-bcm283x/include/mach/mbox.h in U-Boot
	const (
		setPowerState   = 0x00028001
		getClockRate    = 0x00030002
		getMaxClockRate = 0x00030004

		powerSDHCI  = 0
		powerOnWait = 3
		clockSDHCI  = 1
	)
	// If the first value is 0, U-Boot uses the second one.
	for _, tag := range []uint32{getClockRate, getMaxClockRate} {
		message := [13]uint32{2: setPowerState, 3: 8, 5: powerSDHCI, 6: powerOnWait, 7: tag, 8: 8, 10: clockSDHCI}
		if err := bcm.Mailbox0.Property(message[:]); err != nil {
			return err
		}
		if c.clock = message[11]; c.clock != 0 {
			return nil
		}
	}
	return errController
}

func (c *SDHCI) reset(what uint32) error {
	r := &c.regs.control
	c.write(r, r.Get()|what)
	return c.wait(r, what, 0)
}

// wait waits up to 100 ms for a value of the bits in mask.
func (c *SDHCI) wait(r *volatile.Register32, mask, value uint32) error {
	for start := time.Now(); r.Get()&mask != value; {
		if time.Since(start) > 100*time.Millisecond {
			return errController
		}
	}
	return nil
}

// SetBus implements Controller.
func (c *SDHCI) SetBus(frequency uint32, width uint8) error {
	half, err := sdhciDivider(c.clock, frequency)
	if err != nil {
		return err
	}
	bus := uint32(busPower)
	switch width {
	case 1:
	case 4:
		bus |= bus4Wires
	default:
		return errBus
	}
	r := c.regs
	if err := c.wait(&r.state, stateBusy, 0); err != nil {
		return err
	}
	c.write(&r.control, 0) // the clock must be off for a change
	c.write(&r.bus, bus)
	// The high two bits of the divider are below its low 8 bits.
	control := half&0xff<<8 | half>>8<<6 | clockEnable
	c.write(&r.control, control)
	if err := c.wait(&r.control, clockStable, clockStable); err != nil {
		return err
	}
	c.write(&r.control, control|clockToDevice)
	return nil
}

// Send implements Controller.
func (c *SDHCI) Send(command *Command) error {
	r := c.regs
	if err := c.wait(&r.state, stateBusy, 0); err != nil {
		return err
	}
	value := uint32(command.Index)<<commandIndex | commandShort
	if !command.NoCRC {
		value |= commandCheckCRC | commandCheckIndex
	}
	c.write(&r.interrupts, r.interrupts.Get())
	c.write(&r.argument, command.Argument)
	c.write(&r.command, value)

	var status uint32
	for start := time.Now(); ; {
		status = r.interrupts.Get()
		if status&(interruptReply|interruptError) != 0 {
			break
		}
		if time.Since(start) > 100*time.Millisecond {
			c.reset(resetCommand | resetData)
			return errController
		}
	}
	if status&interruptError == 0 {
		command.Reply = r.reply[0].Get()
		return nil
	}
	if err := c.reset(resetCommand | resetData); err != nil {
		return err
	}
	if status&interruptTimeout != 0 {
		return ErrTimeout
	}
	return ErrCRC
}
