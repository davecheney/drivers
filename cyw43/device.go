// Package cyw43 operates the BCM43430 Wi-Fi chip, which is an SDIO device.
package cyw43

import (
	"errors"
	"time"

	"tinygo.org/x/drivers/sdhcd"
)

var (
	errChip     = errors.New("cyw43: not a BCM43430")
	errClock    = errors.New("cyw43: clock does not start")
	errCore     = errors.New("cyw43: core does not respond")
	errSize     = errors.New("cyw43: firmware is too large")
	errFirmware = errors.New("cyw43: firmware does not start")
)

// output is a configured pin. Set makes its signal active or inactive.
type output = interface {
	Set(active bool)
}

// Driver operates a BCM43430.
type Driver struct {
	Controller sdhcd.Controller
	Power      output // WL_ON

	Firmware []byte // brcmfmac43430-sdio.bin of Linux
	Settings []byte // brcmfmac43430-sdio.txt of Linux, which describes the board
	Channels []byte // brcmfmac43430-sdio.clm_blob of Linux, the channels and the power for each country

	MAC [6]byte // the address of the chip, from Start

	bus     backplane
	pending bool // a frame is possibly ready

	sequence, credit uint8 // of the frames to the chip. It has no space if they are the same
	flow             uint8 // the priorities that must wait
	request          uint16

	joined, keyed bool
	failed        error // of Join

	rx, tx [bufferSize]byte
}

// Registers of function 1, brcmfmac/sdio.h and brcmfmac/sdio.c in Linux.
const (
	watermark     = 0x10008 // of the frames, in words
	windowAddress = 0x1000a // bits 8 to 31 of the address, in 3 registers
	frameControl  = 0x1000d
	clockControl  = 0x1000e
	pullControl   = 0x1000f
	framesWritten = 0x10019 // the bytes in the queue, in 2 registers
	framesRead    = 0x1001b
	sleepControl  = 0x1001f

	frameEndRead  = 1 << 0
	frameEndWrite = 1 << 1

	clockForceSlow   = 1 << 0
	clockForceFast   = 1 << 1
	clockRequestSlow = 1 << 3
	clockRequestFast = 1 << 4
	clockManual      = 1 << 5
	clockSlowReady   = 1 << 6
	clockFastReady   = 1 << 7

	keepAwake = 1 << 0
)

// The chip, brcmfmac/chip.c in Linux. The addresses are the same as in the CYW43439.
const (
	chipID       = 0x18000000
	chipBCM43430 = 43430

	radioWrapper  = 0x18101000 // the 802.11 core
	hostStatus    = 0x18002020 // the SDIO core
	hostMask      = 0x18002024
	hostReply     = 0x18002040
	hostMailbox   = 0x18002048
	chipMailbox   = 0x1800204c
	cpuWrapper    = 0x18103000 // a Cortex-M3
	memory        = 0x18004000
	memoryWrapper = 0x18104000
	memoryBank    = memory + 0x10
	memoryRemap   = memory + 0x44

	memorySize = 512 << 10

	radioClock = 1 << 2
	radioReset = 1 << 3

	statusMessage = 1 << 7 // in chipMailbox
	statusAll     = 0xf << 4

	mailboxVersion = 4 << 16
	mailboxHalted  = 1 << 4
	replyReceived  = 1 << 1
)

const (
	registers         = 1 // the function with the registers and the memory
	registerBlockSize = 64
	frames            = 2 // the function with the network frames
	frameBlockSize    = 512
)

// Start switches the power off and on, starts the firmware and turns the radio on. Then Join connects to a network.
func (d *Driver) Start() error {
	d.Power.Set(false)
	time.Sleep(10 * time.Millisecond)
	d.Power.Set(true)

	device, err := sdhcd.Open(d.Controller)
	if err != nil {
		return err
	}
	if err := sdhcd.Enable(device, registers, registerBlockSize); err != nil {
		return err
	}
	b := &d.bus
	*b = backplane{device: device}
	if err := b.prepare(); err != nil {
		return err
	}
	if err := b.load(d.Firmware, d.Settings); err != nil {
		return err
	}

	// The fast clock is ready only after the firmware starts.
	b.writeByte(clockControl, 0)
	b.writeByte(clockControl, clockRequestFast)
	if err := b.waitClock(clockFastReady, errFirmware); err != nil {
		return err
	}
	b.writeByte(clockControl, clockRequestFast|clockForceFast)
	b.write32(hostMailbox, mailboxVersion)
	if b.err != nil {
		return b.err
	}
	// The firmware makes this function ready.
	if err := sdhcd.Enable(device, frames, frameBlockSize); err != nil {
		return err
	}
	b.writeByte(clockControl, clockRequestFast)
	b.write32(hostMask, statusAll)
	b.writeByte(watermark, 8)
	if err := b.result(); err != nil {
		return err
	}
	return d.setup()
}

// prepare starts the slow clock and makes sure that this is the correct chip.
func (b *backplane) prepare() error {
	b.writeByte(clockControl, clockManual|clockRequestSlow)
	if err := b.waitClock(clockSlowReady, errClock); err != nil {
		return err
	}
	b.writeByte(clockControl, clockManual|clockForceSlow)
	time.Sleep(65 * time.Microsecond)
	b.writeByte(pullControl, 0) // the controller has its own pull resistors

	id := b.read32(chipID) & 0xffff
	if b.err == nil && id != chipBCM43430 {
		return errChip
	}
	b.writeByte(sleepControl, b.readByte(sleepControl)|keepAwake)
	return b.err
}

// load stops the processor, writes the firmware and the settings, and starts the processor.
func (b *backplane) load(firmware, text []byte) error {
	settings := packSettings(text)
	if (len(firmware)+3)&^3+len(settings) > memorySize {
		return errSize
	}
	b.stopCore(cpuWrapper, 0, 0)
	b.resetCore(radioWrapper, radioReset|radioClock, radioClock, radioClock)
	b.resetCore(memoryWrapper, 0, 0, 0)
	b.write32(memoryBank, 3)
	b.write32(memoryRemap, 0)

	b.write(0, firmware)
	b.write(memorySize-uint32(len(settings)), settings)

	b.write32(hostStatus, 0xffffffff)
	b.resetCore(cpuWrapper, 0, 0, 0)
	return b.err
}
