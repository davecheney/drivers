//go:build rp2040 || rp2350

package spi

import (
	"device/rp"
	"machine"

	"tinygo.org/x/drivers/internal/ascii"
	"tinygo.org/x/drivers/internal/rp2040"
)

// PL022 is one of the SPI controllers of the RP2040 or the RP2350.
type PL022 struct {
	regs          *rp.SPI0_Type
	sck, sdo, sdi uint8

	started   bool
	mode      Mode
	frequency uint32
}

// NewPL022 returns a bus on rp.SPI0 or rp.SPI1. SDO or SDI can be NoPin.
func NewPL022(regs *rp.SPI0_Type, sck, sdo, sdi uint8) *PL022 {
	return &PL022{regs: regs, sck: sck, sdo: sdo, sdi: sdi}
}

// Begin implements Bus.
func (b *PL022) Begin(frequency uint32, mode Mode) error {
	if b.started && b.frequency == frequency && b.mode == mode {
		return nil
	}
	prescale, rate, err := pl022Divisors(machine.CPUFrequency(), frequency)
	if err != nil {
		return err
	}
	if !b.started {
		if err := b.start(); err != nil {
			return err
		}
	}
	// The controller must be disabled when the format changes.
	b.regs.SSPCR1.Set(0)
	b.regs.SSPCPSR.Set(prescale)
	b.regs.SSPCR0.Set((rate-1)<<rp.SPI0_SSPCR0_SCR_Pos |
		uint32(mode&1)<<rp.SPI0_SSPCR0_SPH_Pos |
		uint32(mode>>1&1)<<rp.SPI0_SSPCR0_SPO_Pos |
		7<<rp.SPI0_SSPCR0_DSS_Pos) // 8 bits
	b.regs.SSPCR1.Set(rp.SPI0_SSPCR1_SSE)
	b.frequency, b.mode, b.started = frequency, mode, true
	return nil
}

func (b *PL022) start() error {
	bus, reset := uint8(0), uint32(rp.RESETS_RESET_SPI0)
	if b.regs == rp.SPI1 {
		bus, reset = 1, rp.RESETS_RESET_SPI1
	}
	// Each group of 4 pins is RX, CSn, SCK and TX, RP2040 datasheet 2.19.2 and RP2350 datasheet 9.4.
	for _, p := range [...]struct{ pin, position uint8 }{{b.sck, 2}, {b.sdo, 3}, {b.sdi, 0}} {
		if p.pin == NoPin && p.position != 2 {
			continue
		}
		if p.pin >= rp2040.Pins || p.pin%4 != p.position || p.pin/8%2 != bus {
			return errPins
		}
	}
	rp.RESETS.RESET.SetBits(reset)
	rp.RESETS.RESET.ClearBits(reset)
	for !rp.RESETS.RESET_DONE.HasBits(reset) {
	}
	for _, pin := range [...]uint8{b.sck, b.sdo, b.sdi} {
		if pin != NoPin {
			rp2040.SetFunction(pin, rp2040.FunctionSPI)
		}
	}
	return nil
}

// Write implements Tx.
func (b *PL022) Write(w []byte) error {
	for _, c := range w {
		for !b.regs.SSPSR.HasBits(rp.SPI0_SSPSR_TNF) {
		}
		b.regs.SSPDR.Set(uint32(c))
	}
	for b.regs.SSPSR.HasBits(rp.SPI0_SSPSR_BSY) {
	}
	for b.regs.SSPSR.HasBits(rp.SPI0_SSPSR_RNE) {
		b.regs.SSPDR.Get()
	}
	b.regs.SSPICR.Set(rp.SPI0_SSPICR_RORIC)
	return nil
}

// Read implements Tx.
func (b *PL022) Read(r []byte) error {
	b.transfer(nil, r)
	return nil
}

// Transfer implements Tx.
func (b *PL022) Transfer(w, r []byte) error {
	if len(w) != len(r) {
		return errLength
	}
	b.transfer(w, r)
	return nil
}

// transfer sends zeros if w is nil.
func (b *PL022) transfer(w, r []byte) {
	const fifo = 8
	sent, received := 0, 0
	for received < len(r) {
		// The receive FIFO overflows if more than 8 bytes are in progress.
		if sent < len(r) && sent-received < fifo && b.regs.SSPSR.HasBits(rp.SPI0_SSPSR_TNF) {
			var c byte
			if w != nil {
				c = w[sent]
			}
			b.regs.SSPDR.Set(uint32(c))
			sent++
		}
		if b.regs.SSPSR.HasBits(rp.SPI0_SSPSR_RNE) {
			r[received] = byte(b.regs.SSPDR.Get())
			received++
		}
	}
	// The last clock edge can occur after the last byte is received.
	for b.regs.SSPSR.HasBits(rp.SPI0_SSPSR_BSY) {
	}
}

// String returns the pins of the bus.
func (b *PL022) String() string {
	s := "SCK GP" + ascii.Itoa(int(b.sck))
	if b.sdo != NoPin {
		s += ", SDO GP" + ascii.Itoa(int(b.sdo))
	}
	if b.sdi != NoPin {
		s += ", SDI GP" + ascii.Itoa(int(b.sdi))
	}
	return s
}
