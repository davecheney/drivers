package usbhost

import "time"

// This file has the transfer logic of the DWC2 driver. It does not use registers, so its tests run on all systems.

// HCCHAR, HCSPLT, HCINT and HCTSIZ bits, from drivers/usb/common/dwc2_core.h in U-Boot.
const (
	channelIn       = 1 << 15
	channelLowSpeed = 1 << 17
	channelTypePos  = 18
	channelCountPos = 20 // transactions for each microframe
	channelOddFrame = 1 << 29
	channelDisable  = 1 << 30
	channelEnable   = 1 << 31

	splitWhole    = 3 << 14 // the transaction contains all data of the packet
	splitComplete = 1 << 16
	splitEnable   = 1 << 31

	intComplete  = 1 << 0
	intHalted    = 1 << 1
	intStall     = 1 << 3
	intNAK       = 1 << 4
	intACK       = 1 << 5
	intNYET      = 1 << 6
	intFrameOver = 1 << 9
	intAll       = 0x3fff
	intTimeout   = 1 << 31 // not in the register

	sizePacketsPos = 19
	sizePIDPos     = 29

	frameMask = 0x3fff

	pidData0 = 0
	pidData1 = 2
	pidSetup = 3
)

const (
	dwc2Buffer      = 4096
	transferTimeout = 10 * time.Second
	// The interrupt transfer has one packet, and starts in this frame or the next one.
	interruptTimeout = 20 * time.Millisecond
)

// operation is one use of a channel.
type operation struct {
	channel uint32 // HCCHAR
	split   uint32 // HCSPLT
	pid     uint32
	packets int
	size    int
	data    []byte // to the device
}

// executor is the hardware of a channel.
type executor interface {
	// execute waits until the channel stops, and returns HCINT and HCTSIZ. After end, it sets intTimeout.
	execute(o operation, end time.Time) (flags, left uint32)

	// read copies the data from the device.
	read(p []byte)

	// frame returns the number of the current microframe, or of the frame if the port is not high-speed.
	frame() uint32
}

// transfer sends or receives data in as many operations as necessary.
// If hub is not nil, it translates between high speed and the speed of the device.
func transfer(x executor, ep *Endpoint, pid *uint32, data []byte, hub *Device, port uint8) (int, error) {
	packet := int(ep.MaxPacket)
	limit, timeout := dwc2Buffer/packet*packet, transferTimeout
	if ep.Type == Interrupt {
		timeout = interruptTimeout
		data = data[:min(len(data), packet)]
	}
	o := operation{channel: uint32(packet) | uint32(ep.Number)<<11 | uint32(ep.Type)<<channelTypePos |
		1<<channelCountPos | uint32(ep.Device.Address)<<22}
	if ep.In {
		o.channel |= channelIn
	}
	if ep.Device.Speed == Low {
		o.channel |= channelLowSpeed
	}
	if hub != nil {
		limit = packet
		o.split = splitEnable | splitWhole | uint32(hub.Address)<<7 | uint32(port)
		if ep.Type == Interrupt {
			o.channel |= 3 << channelCountPos // for immediate retries, as in Linux
		}
	}

	end := time.Now().Add(timeout)
	done, failures := 0, 0
	for {
		chunk := data[done:][:min(len(data)-done, limit)]
		var n int
		var err error
		if hub != nil {
			n, err = splitPacket(x, ep, o, pid, chunk, end)
		} else {
			n, err = packets(x, ep, o, pid, chunk, end)
		}
		done += n
		if n > 0 || err == ErrNAK {
			failures = 0
		}
		switch err {
		case nil:
			if n < len(chunk) || done == len(data) {
				return done, nil
			}
		case ErrNAK:
			if ep.Type == Interrupt {
				return done, err
			}
			if time.Now().After(end) {
				return done, ErrTimeout
			}
		case ErrBus:
			// USB 2.0 8.5.2 permits three attempts.
			if failures++; failures == 3 {
				return done, err
			}
		default:
			return done, err
		}
	}
}

// packets transfers data directly. It returns the length of the data that it transferred, also with an error.
func packets(x executor, ep *Endpoint, o operation, pid *uint32, data []byte, end time.Time) (int, error) {
	packet := int(ep.MaxPacket)
	o.pid, o.size = *pid, len(data)
	o.packets = max(1, (len(data)+packet-1)/packet)
	if ep.In {
		o.size = o.packets * packet // the device can send a full packet
	} else {
		o.data = data
	}
	if ep.Type == Interrupt {
		o.channel |= nextFrame(x.frame())
	}
	flags, left := x.execute(o, end)
	if *pid != pidSetup {
		*pid = left >> sizePIDPos & 3
	}

	// The byte count is correct only after a complete transfer.
	n := (o.packets - int(left>>sizePacketsPos&0x3ff)) * packet
	if flags&intComplete != 0 {
		n = o.size
		if ep.In {
			n -= int(left & 0x7ffff)
		}
	}
	n = min(n, len(data))
	if ep.In {
		x.read(data[:n])
	}
	return n, result(ep, flags)
}

// splitPacket transfers one packet through the translator of a hub, USB 2.0 11.14. The start split sends
// the request to the hub. The hub does the transaction, and a complete split asks for the result.
func splitPacket(x executor, ep *Endpoint, o operation, pid *uint32, data []byte, end time.Time) (int, error) {
	o.pid, o.packets, o.size = *pid, 1, len(data)
	if ep.In {
		o.size = int(ep.MaxPacket)
	} else {
		o.data = data
	}
	periodic := ep.Type == Interrupt
	channel := o.channel
	if periodic {
		// The start is in one of the first 4 microframes. Then all complete splits are in the same frame.
		now := x.frame()
		for ; now&7 > 2 && now&7 != 7; now = x.frame() {
			if time.Now().After(end) {
				return 0, ErrTimeout
			}
		}
		o.channel = channel | nextFrame(now)
	}
	flags, _ := x.execute(o, end)
	if flags&intTimeout != 0 || flags&intACK == 0 {
		// A NAK means that the hub has no free buffer.
		if err := result(ep, flags); err != nil {
			return 0, err
		}
		return 0, ErrBus
	}
	start := x.frame()

	o.split |= splitComplete
	if !ep.In {
		o.size, o.data = 0, nil // the hub has the data
	}
	for {
		if periodic {
			// The result is available from the second to the fourth microframe after the start.
			now := x.frame()
			for ; now == start; now = x.frame() {
				if time.Now().After(end) {
					return 0, ErrTimeout // the port is off
				}
			}
			if (now-start)&frameMask > 3 {
				return 0, ErrNAK // the report is lost
			}
			o.channel = channel | nextFrame(now)
		}
		flags, left := x.execute(o, end)
		switch {
		case flags&intComplete != 0:
			*pid = left >> sizePIDPos & 3
			if !ep.In {
				return len(data), nil
			}
			n := min(o.size-int(left&0x7ffff), len(data))
			x.read(data[:n])
			return n, nil
		case flags&intTimeout == 0 && flags&intNYET != 0, periodic && flags&intFrameOver != 0:
			// The hub has no result yet.
			if time.Now().After(end) {
				return 0, ErrTimeout
			}
		default:
			return 0, result(ep, flags)
		}
	}
}

// nextFrame returns the HCCHAR bit for a periodic transaction in the microframe after now.
func nextFrame(now uint32) uint32 {
	if now&1 == 0 {
		return channelOddFrame
	}
	return 0
}

func result(ep *Endpoint, flags uint32) error {
	switch {
	case flags&intComplete != 0:
		return nil
	case flags&intStall != 0:
		return ErrStall
	case flags&intTimeout != 0 && ep.Type != Interrupt:
		return ErrTimeout
	case flags&(intTimeout|intNAK|intFrameOver) != 0:
		return ErrNAK
	default:
		return ErrBus
	}
}
