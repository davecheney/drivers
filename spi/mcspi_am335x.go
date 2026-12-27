//go:build am335x

package spi

import (
	"runtime/volatile"
	"unsafe"

	"tinygo.org/x/drivers/internal/am335x"
	"tinygo.org/x/drivers/internal/ascii"
)

// McSPI is one of the two SPI controllers of the AM335x. The chip select is a GPIO.
type McSPI struct {
	regs          *mcspiRegisters
	clock         uintptr
	sck, sdo, sdi uint8 // 32 pins for each bank
	function      uint8

	started   bool
	mode      Mode
	frequency uint32
}

// NewMcSPI0 returns the bus on GPIO0_2 (SCK), GPIO0_4 (SDO) and GPIO0_3 (SDI).
// On a BeagleBone Black, these are P9_22, P9_18 and P9_21.
func NewMcSPI0() *McSPI {
	return &McSPI{regs: (*mcspiRegisters)(unsafe.Pointer(uintptr(0x48030000))), clock: am335x.ClockSPI0,
		sck: 2, sdo: 4, sdi: 3, function: 0}
}

// NewMcSPI1 returns the bus on GPIO3_14 (SCK), GPIO3_16 (SDO) and GPIO3_15 (SDI).
// On a BeagleBone Black, these are P9_31, P9_30 and P9_29.
func NewMcSPI1() *McSPI {
	return &McSPI{regs: (*mcspiRegisters)(unsafe.Pointer(uintptr(0x481a0000))), clock: am335x.ClockSPI1,
		sck: 3*32 + 14, sdo: 3*32 + 16, sdi: 3*32 + 15, function: 3}
}

// drivers/spi/omap3_spi.h in U-Boot. The driver uses channel 0.
type mcspiRegisters struct {
	_         [0x110]byte
	SYSCONFIG volatile.Register32 // 0x110
	SYSSTATUS volatile.Register32 // 0x114
	_         [0x10]byte
	MODULCTRL volatile.Register32 // 0x128
	CHCONF    volatile.Register32 // 0x12c
	CHSTAT    volatile.Register32 // 0x130
	CHCTRL    volatile.Register32 // 0x134
	TX        volatile.Register32 // 0x138
	RX        volatile.Register32 // 0x13c
}

const (
	mcspiSoftReset = 1 << 1  // SYSCONFIG
	mcspiResetDone = 1 << 0  // SYSSTATUS
	mcspiSingle    = 1 << 0  // MODULCTRL
	mcspiEnable    = 1 << 0  // CHCTRL
	mcspi8Bits     = 7 << 7  // CHCONF
	mcspiInputD0   = 1 << 16 // CHCONF
	mcspiForce     = 1 << 20 // CHCONF
	mcspiClockStep = 1 << 29 // CHCONF, the divisor can be any number
	mcspiReceived  = 1 << 0  // CHSTAT
	mcspiSendEmpty = 1 << 1  // CHSTAT

	mcspiClock = 48_000_000
)

// Begin implements Bus.
func (b *McSPI) Begin(frequency uint32, mode Mode) error {
	if b.started && b.frequency == frequency && b.mode == mode {
		return nil
	}
	divisor, err := mcspiDivisor(mcspiClock, frequency)
	if err != nil {
		return err
	}
	if !b.started {
		b.start()
	}
	// CPHA is bit 0 and CPOL is bit 1. The low 4 bits of the divisor are in CHCONF.
	divisor--
	b.regs.CHCTRL.Set(0)
	b.regs.CHCONF.Set(uint32(mode) | divisor&15<<2 | mcspi8Bits | mcspiInputD0 | mcspiForce | mcspiClockStep)
	b.regs.CHCTRL.Set(divisor>>4<<8 | mcspiEnable)
	b.frequency, b.mode, b.started = frequency, mode, true
	return nil
}

func (b *McSPI) start() {
	am335x.EnableModule(b.clock)
	b.regs.SYSCONFIG.Set(mcspiSoftReset)
	for !b.regs.SYSSTATUS.HasBits(mcspiResetDone) {
	}
	b.regs.MODULCTRL.Set(mcspiSingle)
	for _, pin := range [...]uint8{b.sck, b.sdo, b.sdi} {
		am335x.DisablePull(pin)
		am335x.SetFunction(pin, uint32(b.function))
	}
}

// Write implements Tx.
func (b *McSPI) Write(w []byte) error {
	b.transfer(w, nil, len(w))
	return nil
}

// Read implements Tx.
func (b *McSPI) Read(r []byte) error {
	b.transfer(nil, r, len(r))
	return nil
}

// Transfer implements Tx.
func (b *McSPI) Transfer(w, r []byte) error {
	if len(w) != len(r) {
		return errLength
	}
	b.transfer(w, r, len(r))
	return nil
}

// transfer sends zeros if w is nil, and ignores the received bytes if r is nil.
func (b *McSPI) transfer(w, r []byte, n int) {
	sent, received := 0, 0
	for received < n {
		status := b.regs.CHSTAT.Get()
		if status&mcspiReceived != 0 {
			c := byte(b.regs.RX.Get())
			if r != nil {
				r[received] = c
			}
			received++
		}
		// The receiver overflows if more than 2 bytes are in progress.
		if status&mcspiSendEmpty != 0 && sent < n && sent-received < 2 {
			var c byte
			if w != nil {
				c = w[sent]
			}
			b.regs.TX.Set(uint32(c))
			sent++
		}
	}
}

// String returns the pins of the bus.
func (b *McSPI) String() string {
	name := func(pin uint8) string {
		return "GPIO" + ascii.Itoa(int(pin/32)) + "_" + ascii.Itoa(int(pin%32))
	}
	return "SCK " + name(b.sck) + ", SDO " + name(b.sdo) + ", SDI " + name(b.sdi)
}
