package framebuffer

// EDIDMode returns the best mode of a monitor, from the first 128 bytes of its EDID.
// It is the first detailed timing, VESA E-EDID release A, 3.10.2.
func EDIDMode(edid *[128]byte) (Mode, error) {
	t := edid[54:72]
	value := func(low, high byte) int { return int(low) | int(high&15)<<8 }
	m := Mode{
		Clock:  (uint32(t[0]) | uint32(t[1])<<8) * 10_000,
		Width:  value(t[2], t[4]>>4),
		Height: value(t[5], t[7]>>4),
		FrontX: int(t[8]) | int(t[11]>>6&3)<<8,
		SyncX:  int(t[9]) | int(t[11]>>4&3)<<8,
		FrontY: int(t[10]>>4) | int(t[11]>>2&3)<<4,
		SyncY:  int(t[10]&15) | int(t[11]&3)<<4,
	}
	m.BackX = value(t[3], t[4]) - m.FrontX - m.SyncX
	m.BackY = value(t[6], t[7]) - m.FrontY - m.SyncY
	const interlaced, separateSync, positiveHSync = 1 << 7, 3 << 3, 1 << 1
	m.SyncLow = t[17]&separateSync == separateSync && t[17]&positiveHSync == 0
	if m.Clock == 0 || m.Width == 0 || m.Height == 0 || m.BackX < 0 || m.BackY < 0 || t[17]&interlaced != 0 {
		return Mode{}, errMode
	}
	return m, nil
}
