//go:build am335x

package framebuffer

import (
	"runtime/volatile"
	"time"
	"unsafe"

	"tinygo.org/x/drivers/dma"
	"tinygo.org/x/drivers/internal/am335x"
)

// drivers/video/ti/tilcdc.c in U-Boot.
type lcdcRegisters struct {
	_           uint32
	CTRL        volatile.Register32 // 0x04
	_           [0x20]byte
	RASTER_CTRL volatile.Register32    // 0x28
	TIMING      [3]volatile.Register32 // 0x2c
	_           [2]uint32
	DMA_CTRL    volatile.Register32 // 0x40
	FB0_BASE    volatile.Register32 // 0x44
	FB0_CEILING volatile.Register32 // 0x48
	FB1_BASE    volatile.Register32 // 0x4c
	FB1_CEILING volatile.Register32 // 0x50
	_           uint32
	RAW_STATUS  volatile.Register32 // 0x58
	STATUS      volatile.Register32 // 0x5c, write 1 to clear
	_           [3]uint32
	CLOCK       volatile.Register32 // 0x6c
	RESET       volatile.Register32 // 0x70
}

var lcdc = (*lcdcRegisters)(unsafe.Pointer(uintptr(0x4830e000)))

// lcdcMemory keeps the memory that the controller reads.
var lcdcMemory *dma.Buffer

// OpenLCDC starts the display controller of the AM335x with 16 data wires.
// The first pixels are black. A display chip on the wires needs its own driver.
func OpenLCDC[T ~uint16](m Mode) (*Buffer[T], error) {
	memory, err := startLCDC(m)
	if err != nil {
		return nil, err
	}
	pix := unsafe.Slice((*T)(unsafe.Pointer(unsafe.SliceData(memory))), m.Width*m.Height)
	return &Buffer[T]{Pix: pix, Stride: m.Width, Width: m.Width, Height: m.Height}, nil
}

func startLCDC(m Mode) ([]byte, error) {
	timing, err := lcdcTiming(m)
	if err != nil {
		return nil, err
	}
	if err := lcdcClock(2 * m.Clock); err != nil {
		return nil, err
	}
	am335x.EnableModule(am335x.ClockLCDC)

	const allClocks, mainReset = 7, 1 << 3
	lcdc.CLOCK.Set(allClocks)
	lcdc.RASTER_CTRL.Set(0)
	lcdc.RESET.Set(mainReset)
	time.Sleep(time.Millisecond)
	lcdc.RESET.Set(0)

	size := m.Width * m.Height * 2
	lcdcMemory = dma.NewBuffer(size)
	clear(lcdcMemory.Bytes())
	lcdcMemory.Flush(size)

	const divideBy2, rasterMode, burst16 = 2 << 8, 1, 4 << 4
	lcdc.CTRL.Set(divideBy2 | rasterMode)
	lcdc.DMA_CTRL.Set(burst16)
	for i := range timing {
		lcdc.TIMING[i].Set(timing[i])
	}
	first := lcdcMemory.Address()
	lcdc.FB0_BASE.Set(first)
	lcdc.FB0_CEILING.Set(first + uint32(size) - 1)
	lcdc.FB1_BASE.Set(first)
	lcdc.FB1_CEILING.Set(first + uint32(size) - 1)

	// GPIO2_6 to GPIO2_17 and GPIO0_8 to GPIO0_11 are the data. GPIO2_22 to GPIO2_25 are the clocks.
	for _, pins := range [...]struct{ first, last uint8 }{{64 + 6, 64 + 17}, {8, 11}, {64 + 22, 64 + 25}} {
		for pin := pins.first; pin <= pins.last; pin++ {
			am335x.DisablePull(pin)
			am335x.SetFunction(pin, 0)
		}
	}
	const enable, activeMatrix, delay, dataOnly = 1, 1 << 7, 128 << 12, 2 << 20
	lcdc.STATUS.Set(^uint32(0))
	lcdc.RASTER_CTRL.Set(activeMatrix | delay | dataOnly)
	lcdc.RASTER_CTRL.Set(activeMatrix | delay | dataOnly | enable)
	return lcdcMemory.Bytes(), nil
}

// lcdcClock sets the display PLL. arch/arm/mach-omap2/am33xx/clock.c in U-Boot.
func lcdcClock(frequency uint32) error {
	var (
		idle   = am335x.Register(0x44e00448)
		sel    = am335x.Register(0x44e00454)
		mode   = am335x.Register(0x44e00498)
		post   = am335x.Register(0x44e004a4)
		source = am335x.Register(0x44e00534)
	)
	const bypass, lock = 4, 7
	const locked, bypassed = 1 << 0, 1 << 8
	m, n := lcdcPLL(frequency)
	mode.ReplaceBits(bypass, 7, 0)
	if !waitFor(idle, bypassed) {
		return errTimeout
	}
	sel.Set(m<<8 | (n - 1))
	post.ReplaceBits(1, 0x1f, 0)
	mode.ReplaceBits(lock, 7, 0)
	if !waitFor(idle, locked) {
		return errTimeout
	}
	source.Set(0) // the display PLL
	return nil
}

func waitFor(r *volatile.Register32, bits uint32) bool {
	for start := time.Now(); !r.HasBits(bits); {
		if time.Since(start) > 10*time.Millisecond {
			return false
		}
	}
	return true
}
