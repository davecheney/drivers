package cyw43

import (
	"encoding/binary"
	"time"

	"tinygo.org/x/drivers/sdhcd"
)

// backplane is the bus in the chip. It connects the cores and the memory.
// After an error, its methods do nothing, and err has the first error.
type backplane struct {
	device *sdhcd.Device
	window uint32 // the 32 KB that function 1 shows
	err    error
	word   [4]byte
}

// result returns the first error and removes it.
func (b *backplane) result() error {
	err := b.err
	b.err = nil
	return err
}

const (
	windowSize = 0x8000
	windowWord = 0x8000 // selects accesses of 32 bits
)

func (b *backplane) readByte(register uint32) (value uint8) {
	if b.err == nil {
		value, b.err = sdhcd.ReadByte(b.device, registers, register)
	}
	return value
}

func (b *backplane) writeByte(register uint32, value uint8) {
	if b.err == nil {
		b.err = sdhcd.WriteByte(b.device, registers, register, value)
	}
}

// selectWindow makes an address available and returns its position in function 1.
func (b *backplane) selectWindow(address uint32) uint32 {
	if window := address &^ (windowSize - 1); window != b.window {
		for i := range uint32(3) {
			b.writeByte(windowAddress+i, uint8(window>>(8+8*i)))
		}
		b.window = window
	}
	return address&(windowSize-1) | windowWord
}

func (b *backplane) read32(address uint32) uint32 {
	at := b.selectWindow(address)
	if b.err == nil {
		b.err = sdhcd.Read(b.device, registers, at, b.word[:])
	}
	return binary.LittleEndian.Uint32(b.word[:])
}

func (b *backplane) write32(address, value uint32) {
	binary.LittleEndian.PutUint32(b.word[:], value)
	b.write(address, b.word[:])
}

// write writes data to the memory. It adds zeros up to a multiple of 4 bytes.
func (b *backplane) write(address uint32, data []byte) {
	for len(data) > 0 && b.err == nil {
		n := min(len(data), int(windowSize-address&(windowSize-1)))
		if n > 4 {
			n &^= 3
		}
		part := data[:n]
		if n < 4 {
			part = append(make([]byte, 0, 4), part...)[:4]
		}
		at := b.selectWindow(address)
		if b.err == nil {
			b.err = sdhcd.Write(b.device, registers, at, part)
		}
		data, address = data[n:], address+uint32(n)
	}
}

// waitClock waits for up to 1 second.
func (b *backplane) waitClock(ready uint8, timeout error) error {
	for end := time.Now().Add(time.Second); b.readByte(clockControl)&ready == 0; {
		if b.err != nil {
			return b.err
		}
		if time.Now().After(end) {
			return timeout
		}
		time.Sleep(time.Millisecond)
	}
	return b.err
}

// Each core has a wrapper, which controls its clock and its reset, include/linux/bcma/bcma_regs.h in Linux.
const (
	coreControl = 0x408
	coreReset   = 0x800

	coreClock      = 1 << 0
	coreForceClock = 1 << 1
	coreInReset    = 1 << 0
)

// stopCore puts a core in reset. The other arguments are bits of coreControl, before and after that.
func (b *backplane) stopCore(wrapper, before, during uint32) {
	if b.read32(wrapper+coreReset)&coreInReset == 0 {
		b.write32(wrapper+coreControl, before|coreForceClock|coreClock)
		b.read32(wrapper + coreControl)
		b.setReset(wrapper, coreInReset)
	}
	b.write32(wrapper+coreControl, during|coreForceClock|coreClock)
	b.read32(wrapper + coreControl)
}

// resetCore resets a core and starts it.
func (b *backplane) resetCore(wrapper, before, during, after uint32) {
	b.stopCore(wrapper, before, during)
	b.setReset(wrapper, 0)
	b.write32(wrapper+coreControl, after|coreClock)
	b.read32(wrapper + coreControl)
}

func (b *backplane) setReset(wrapper, value uint32) {
	for range 50 {
		if b.read32(wrapper+coreReset)&coreInReset == value || b.err != nil {
			return
		}
		b.write32(wrapper+coreReset, value)
		time.Sleep(50 * time.Microsecond)
	}
	b.err = errCore
}
