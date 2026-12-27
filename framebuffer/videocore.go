//go:build bcm2711 || bcm2835 || bcm2836 || bcm2837

package framebuffer

import (
	"device/bcm"
	"unsafe"
)

// OpenVideoCore opens the framebuffer of a Raspberry Pi. The size can be
// different from the request. A width of 0 selects the size of the display.
//
// A uint32 pixel is 0x00rrggbb, and a uint16 pixel is rrrrrggg_gggbbbbb.
func OpenVideoCore[T ~uint16 | ~uint32](width, height int) (*Buffer[T], error) {
	w, h := uint32(width), uint32(height)
	if width == 0 {
		size := [8]uint32{2: tagGetPhysicalSize, 3: 8}
		if err := bcm.Mailbox0.Property(size[:]); err != nil {
			return nil, err
		}
		w, h = size[5], size[6]
	}
	if w == 0 || h == 0 {
		return nil, errNoDisplay
	}
	var pixel T
	bytes := uint32(unsafe.Sizeof(pixel))
	depth := bytes * 8
	// The firmware does not change the pixel order of a buffer that U-Boot opened.
	if err := bcm.Mailbox0.Property([]uint32{0, 0, tagRelease, 0, 0, 0}); err != nil {
		return nil, err
	}
	m := newOpenMessage(w, h, depth)
	if err := bcm.Mailbox0.Property(m[:]); err != nil {
		return nil, err
	}
	l, err := m.layout(depth)
	if err != nil {
		return nil, err
	}
	return &Buffer[T]{
		Pix:    unsafe.Slice((*T)(unsafe.Pointer(uintptr(l.address))), l.pitch/bytes*l.height),
		Stride: int(l.pitch / bytes),
		Width:  int(l.width),
		Height: int(l.height),
	}, nil
}
