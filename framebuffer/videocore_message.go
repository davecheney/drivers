package framebuffer

import "errors"

// https://github.com/raspberrypi/firmware/wiki/Mailbox-property-interface
const (
	tagGetPhysicalSize = 0x00040003
	tagSetPhysicalSize = 0x00048003
	tagSetVirtualSize  = 0x00048004
	tagSetDepth        = 0x00048005
	tagSetPixelOrder   = 0x00048006
	tagAllocate        = 0x00040001
	tagRelease         = 0x00048001
	tagGetPitch        = 0x00040008

	busAddressMask = 0x3fffffff // removes the bus alias, BCM2835 ARM Peripherals 1.2.3
)

var (
	errNoDisplay = errors.New("framebuffer: the display has no size")
	errRefused   = errors.New("framebuffer: the firmware did not accept the request")
)

// openMessage is a property message that allocates a framebuffer. The firmware
// replaces the values with its reply.
type openMessage [30]uint32

// pixelOrder returns the order with red in the high bits. The firmware uses the order
// of the bytes for 32 bits, so this is BGR. A Pi 3B shows the correct colours.
func pixelOrder(depth uint32) uint32 {
	const bgr, rgb = 0, 1
	if depth == 32 {
		return bgr
	}
	return rgb
}

func newOpenMessage(width, height, depth uint32) openMessage {
	return openMessage{0, 0,
		tagSetPhysicalSize, 8, 0, width, height,
		tagSetVirtualSize, 8, 0, width, height,
		tagSetDepth, 4, 0, depth,
		tagSetPixelOrder, 4, 0, pixelOrder(depth),
		tagAllocate, 8, 0, 4096, 0, // aligned to a page
		tagGetPitch, 4, 0, 0,
		0,
	}
}

// layout is the result of an openMessage. The size and the pitch are in bytes.
type layout struct {
	address, size, width, height, pitch uint32
}

// layout returns the framebuffer in the reply, which must have this depth and red in the high bits.
func (m *openMessage) layout(depth uint32) (layout, error) {
	l := layout{
		address: m[23] & busAddressMask,
		size:    m[24],
		width:   m[10],
		height:  m[11],
		pitch:   m[28],
	}
	pixel := depth / 8
	if m[15] != depth || m[19] != pixelOrder(depth) || l.address == 0 || l.width == 0 || l.height == 0 ||
		l.pitch%pixel != 0 || uint64(l.width)*uint64(pixel) > uint64(l.pitch) ||
		uint64(l.pitch)*uint64(l.height) > uint64(l.size) {
		return layout{}, errRefused
	}
	return l, nil
}
