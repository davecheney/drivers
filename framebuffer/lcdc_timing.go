package framebuffer

import "errors"

var (
	errMode    = errors.New("framebuffer: mode is not possible")
	errTimeout = errors.New("framebuffer: display controller does not respond")
)

// lcdcPLL returns the multiplier and the divisor that give the frequency nearest to
// a multiple of a 24 MHz clock. The frequency is 24 MHz * m / n.
func lcdcPLL(frequency uint32) (m, n uint32) {
	const reference = 24_000_000
	best := ^uint32(0)
	for i := uint32(1); i <= 24; i++ {
		j := uint32((uint64(frequency)*uint64(i) + reference/2) / reference)
		got := uint32(reference * uint64(j) / uint64(i))
		if diff := max(got, frequency) - min(got, frequency); diff < best && j >= 2 && j <= 2047 {
			m, n, best = j, i, diff
		}
	}
	return m, n
}

// lcdcTiming returns the RASTER_TIMING registers, AM335x TRM 13.5.1.
func lcdcTiming(m Mode) (t [3]uint32, err error) {
	for _, v := range [...]struct{ value, first, last int }{
		{m.Width, 16, 2048}, {m.FrontX, 1, 1024}, {m.SyncX, 1, 1024}, {m.BackX, 1, 1024},
		{m.Height, 1, 2048}, {m.FrontY, 0, 255}, {m.SyncY, 1, 64}, {m.BackY, 0, 255},
	} {
		if v.value < v.first || v.value > v.last {
			return t, errMode
		}
	}
	if m.Width%16 != 0 || m.Clock == 0 || m.Clock > 100_000_000 {
		return t, errMode
	}
	width, height := uint32(m.Width/16-1), uint32(m.Height-1)
	front, sync, back := uint32(m.FrontX-1), uint32(m.SyncX-1), uint32(m.BackX-1)
	t[0] = width&0x3f<<4 | width>>6<<3 | sync&0x3f<<10 | front&0xff<<16 | back&0xff<<24
	t[1] = height&0x3ff | uint32(m.SyncY-1)<<10 | uint32(m.FrontY)<<16 | uint32(m.BackY)<<24
	const (
		biasFrequency = 255 << 8
		invertVSync   = 1 << 20
		invertHSync   = 1 << 21
		invertClock   = 1 << 22
		syncEdge      = 1<<24 | 1<<25
	)
	t[2] = front>>8 | back>>8<<4 | sync>>6<<27 | height>>10<<26 | biasFrequency | invertClock | syncEdge
	// The controller moves VSYNC at the end of HSYNC. An HDMI encoder needs VSYNC at a
	// rising edge of HSYNC, so HSYNC has the opposite polarity. See tilcdc_crtc_mode_fixup in Linux.
	if m.SyncLow {
		t[2] |= invertVSync
	} else {
		t[2] |= invertHSync
	}
	return t, nil
}
