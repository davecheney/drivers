//go:build am335x

package usbhost

import (
	"errors"
	"runtime/volatile"
	"time"
	"unsafe"

	"tinygo.org/x/drivers/internal/am335x"
)

// MUSB is the Mentor Graphics USB 2.0 controller. It uses no DMA and no interrupts.
// Each endpoint of a device has its own channel. The hardware does the split transactions.
type MUSB struct {
	wrapper  uintptr
	phy      uintptr
	enabled  bool
	speed    Speed
	channels [16]*Endpoint // channel 0 is for control transfers
}

// NewMUSB1 returns the controller of USB1, which is the type A connector of the BeagleBone Black.
func NewMUSB1() *MUSB {
	return &MUSB{wrapper: 0x47401800, phy: 0x44e10628}
}

// Registers and bits of the wrapper, from drivers/usb/musb-new/musb_dsps.c in U-Boot.
const (
	wrapControl     = 0x14
	wrapEvents      = 0x34
	wrapEventEnable = 0x3c
	wrapUTMI        = 0xe0
	wrapMode        = 0xe8

	controlReset   = 1 << 0
	eventsNoSOF    = 0x1f7
	modeIDSoftware = 1 << 7 // the driver selects the role, and not the ID pin
	modeIDDevice   = 1 << 8

	phyPowerDown = 3 << 0
	phyDetect    = 3 << 19 // VBUS and session end
)

// Registers and bits of the controller, from drivers/usb/musb-new/musb_regs.h in U-Boot.
const (
	musbCore = 0x400

	musbPower       = 0x01 // 8 bits
	musbEventEnable = 0x0b // 8 bits
	musbIndex       = 0x0e // 8 bits
	musbTestMode    = 0x0f // 8 bits
	musbFIFO        = 0x20 // 32 bits for each channel
	musbControl     = 0x60 // 8 bits
	musbTxFIFOSize  = 0x62 // 8 bits, of the channel in musbIndex
	musbRxFIFOSize  = 0x63 // 8 bits
	musbTxFIFOStart = 0x64 // 16 bits
	musbRxFIFOStart = 0x66 // 16 bits

	// 8 bytes for each channel.
	musbTxAddress = 0x80 // 8 bits
	musbTxHub     = 0x82 // 8 bits
	musbTxHubPort = 0x83 // 8 bits
	musbRxOffset  = 4    // from the Tx registers to the Rx registers

	// 16 bytes for each channel.
	musbTxPacket   = 0x100 // 16 bits
	musbTxStatus   = 0x102 // 16 bits
	musbRxPacket   = 0x104 // 16 bits
	musbRxStatus   = 0x106 // 16 bits
	musbRxCount    = 0x108 // 16 bits
	musbTxType     = 0x10a // 8 bits
	musbTxInterval = 0x10b // 8 bits
	musbRxType     = 0x10c // 8 bits
	musbRxInterval = 0x10d // 8 bits

	powerReset     = 1 << 3
	powerHighSpeed = 1 << 4
	powerPermitHS  = 1 << 5

	controlSession = 1 << 0
	controlHost    = 1 << 2
	controlLow     = 1 << 5
	controlFull    = 1 << 6

	eventDisconnect = 1 << 5

	// Channel 0.
	controlRxReady   = 1 << 0
	controlTxReady   = 1 << 1
	controlStall     = 1 << 2
	controlSetup     = 1 << 3
	controlError     = 1 << 4
	controlRequest   = 1 << 5
	controlStatus    = 1 << 6
	controlNAKLimit  = 1 << 7
	controlFlushFIFO = 1 << 8
	controlNoPing    = 1 << 11

	txReady       = 1 << 0
	txNotEmpty    = 1 << 1
	txError       = 1 << 2
	txFlushFIFO   = 1 << 3
	txStall       = 1 << 5
	txToggle      = 1 << 8
	txWriteToggle = 1 << 9
	txMode        = 1 << 13

	rxReady       = 1 << 0
	rxError       = 1 << 2
	rxDataError   = 1 << 3
	rxFlushFIFO   = 1 << 4
	rxRequest     = 1 << 5
	rxStall       = 1 << 6
	rxToggle      = 1 << 9
	rxWriteToggle = 1 << 10
)

// The FIFO memory has 16 KB. Channel 0 uses the first 64 bytes.
const (
	musbFIFOSize     = 512
	musbFIFOSizeCode = 6 // 8 << 6
	musbTimeout      = 10 * time.Second
)

var (
	errChannels = errors.New("usb: too many endpoints")
	errPacket   = errors.New("usb: packet size is not supported")
)

func (c *MUSB) r8(offset int) *volatile.Register8 {
	return (*volatile.Register8)(unsafe.Pointer(c.wrapper + musbCore + uintptr(offset)))
}

func (c *MUSB) r16(offset int) *volatile.Register16 {
	return (*volatile.Register16)(unsafe.Pointer(c.wrapper + musbCore + uintptr(offset)))
}

func (c *MUSB) wrap(offset uintptr) *volatile.Register32 { return am335x.Register(c.wrapper + offset) }

// Start implements Controller.
func (c *MUSB) Start() error {
	am335x.EnableModule(am335x.ClockUSB)
	control := c.wrap(wrapControl)
	control.Set(controlReset)
	for start := time.Now(); control.HasBits(controlReset); {
		if time.Since(start) > 100*time.Millisecond {
			return errController
		}
	}
	am335x.Register(c.phy).ReplaceBits(phyDetect, phyDetect|phyPowerDown, 0)
	time.Sleep(2 * time.Millisecond)
	c.wrap(wrapMode).ReplaceBits(modeIDSoftware, modeIDSoftware|modeIDDevice, 0)
	c.wrap(wrapUTMI).Set(2) // turns on the OTG functions of the PHY, which a host needs

	start := 64
	for channel := 1; channel < len(c.channels); channel++ {
		c.r8(musbIndex).Set(uint8(channel))
		c.r8(musbTxFIFOSize).Set(musbFIFOSizeCode)
		c.r16(musbTxFIFOStart).Set(uint16(start / 8))
		c.r8(musbRxFIFOSize).Set(musbFIFOSizeCode)
		c.r16(musbRxFIFOStart).Set(uint16((start + musbFIFOSize) / 8))
		start += 2 * musbFIFOSize
	}
	c.wrap(wrapEventEnable).Set(eventsNoSOF)
	c.r8(musbEventEnable).Set(eventsNoSOF & 0xff)
	c.r8(musbTestMode).Set(0)
	c.r8(musbPower).Set(powerPermitHS)
	c.r8(musbControl).Set(controlSession) // turns on the power of the connector
	return nil
}

// Port implements Controller.
func (c *MUSB) Port() PortStatus {
	events := c.wrap(wrapEvents).Get()
	c.wrap(wrapEvents).Set(events)
	control := c.r8(musbControl).Get()
	if control&controlSession == 0 {
		// The current of a new device can stop the session.
		c.r8(musbControl).Set(controlSession)
	}
	connected := control&controlHost != 0 && control&(controlLow|controlFull) != 0
	if !connected || events&eventDisconnect != 0 {
		c.enabled = false
	}
	return PortStatus{Connected: connected, Enabled: c.enabled, Speed: c.speed}
}

// ResetPort implements Controller.
func (c *MUSB) ResetPort() error {
	for channel := 1; channel < len(c.channels); channel++ {
		c.release(channel)
	}
	power := c.r8(musbPower)
	power.Set(powerPermitHS | powerReset)
	time.Sleep(50 * time.Millisecond) // USB 2.0 7.1.7.5
	power.Set(powerPermitHS)
	time.Sleep(time.Millisecond)

	control := c.r8(musbControl).Get()
	switch {
	case control&controlHost == 0:
		return errPort
	case power.HasBits(powerHighSpeed):
		c.speed = High
	case control&controlLow != 0:
		c.speed = Low
	default:
		c.speed = Full
	}
	c.enabled = true
	return nil
}

// release stops a channel, so that a different endpoint can use it.
func (c *MUSB) release(channel int) {
	c.channels[channel] = nil
	tx, rx := c.r16(musbTxStatus+channel*16), c.r16(musbRxStatus+channel*16)
	// A channel with two packets needs two operations.
	for range 2 {
		if tx.HasBits(txReady | txNotEmpty) {
			tx.Set(txMode | txFlushFIFO | txReady)
		}
		if rx.HasBits(rxReady) {
			rx.Set(rxFlushFIFO | rxReady)
		}
	}
	tx.Set(0)
	rx.Set(0)
}

// connect tells a channel which device it is for. The side is 0 for Tx and musbRxOffset for Rx.
func (c *MUSB) connect(channel, side int, d *Device) {
	var hub, port uint8
	if c.speed == High {
		if h, p := d.translator(); h != nil {
			hub, port = h.Address, p
		}
	}
	base := channel*8 + side
	c.r8(musbTxAddress + base).Set(d.Address)
	c.r8(musbTxHub + base).Set(hub)
	c.r8(musbTxHubPort + base).Set(port)
}

// speedCode is the speed in the type registers.
func speedCode(s Speed) uint8 { return (uint8(s) + 1) << 6 }

// Control implements Controller.
func (c *MUSB) Control(d *Device, s Setup, data []byte) (int, error) {
	if s.RequestType == 0 && s.Request == setAddress {
		// The device that had this address is not on the bus.
		for channel, ep := range c.channels {
			if ep != nil && ep.Device.Address == uint8(s.Value) {
				c.release(channel)
			}
		}
	}
	c.connect(0, 0, d)
	c.r8(musbTxType).Set(speedCode(d.Speed))
	c.r8(musbTxInterval).Set(0) // no limit for NAK, because the driver has a timeout

	end := time.Now().Add(musbTimeout)
	n := len(data)
	setup := [8]byte{s.RequestType, s.Request, byte(s.Value), byte(s.Value >> 8), byte(s.Index), byte(s.Index >> 8), byte(n), byte(n >> 8)}
	c.write(0, setup[:])
	if err := c.control(controlSetup|controlTxReady, end); err != nil {
		return 0, err
	}
	in, packet, done := s.RequestType&0x80 != 0, int(d.MaxPacket0), 0
	for done < len(data) {
		if !in {
			chunk := data[done:min(len(data), done+packet)]
			c.write(0, chunk)
			if err := c.control(controlTxReady, end); err != nil {
				return done, err
			}
			done += len(chunk)
			continue
		}
		if err := c.control(controlRequest, end); err != nil {
			return done, err
		}
		size := int(c.r16(musbRxCount).Get() & 0x7f)
		done += c.read(0, data[done:], size)
		c.r16(musbTxStatus).Set(0)
		if size < packet {
			break
		}
	}
	// The status has the opposite direction of the data.
	if in && len(data) > 0 {
		return done, c.control(controlNoPing|controlStatus|controlTxReady, end)
	}
	err := c.control(controlNoPing|controlStatus|controlRequest, end)
	c.r16(musbTxStatus).Set(0)
	return done, err
}

// control starts one packet on channel 0 and waits for its end.
func (c *MUSB) control(start uint16, end time.Time) error {
	r := c.r16(musbTxStatus)
	r.Set(start)
	for {
		v := r.Get()
		var err error
		switch {
		case v&controlStall != 0:
			err = ErrStall
		case v&(controlError|controlNAKLimit) != 0:
			err = ErrBus
		case start&controlRequest != 0 && v&controlRxReady != 0, start&controlRequest == 0 && v&controlTxReady == 0:
			return nil
		case time.Now().After(end):
			err = ErrTimeout
		default:
			continue
		}
		r.Set(0)
		if r.HasBits(controlTxReady | controlRxReady) {
			r.Set(controlFlushFIFO)
		}
		r.Set(0)
		return err
	}
}

// channel returns the channel of an endpoint. The first call selects one.
func (c *MUSB) channel(ep *Endpoint) (int, error) {
	free := 0
	for channel := len(c.channels) - 1; channel > 0; channel-- {
		switch c.channels[channel] {
		case ep:
			return channel, nil
		case nil:
			free = channel
		}
	}
	if free == 0 {
		return 0, errChannels
	}
	if ep.MaxPacket > musbFIFOSize {
		return 0, errPacket
	}
	c.release(free)
	c.channels[free] = ep
	kind, interval := speedCode(ep.Device.Speed)|uint8(ep.Type)<<4|ep.Number, uint8(0)
	if ep.Type == Interrupt {
		interval = max(ep.Interval, 1)
	}
	registers := free * 16
	if ep.In {
		c.connect(free, musbRxOffset, ep.Device)
		c.r16(musbRxPacket + registers).Set(ep.MaxPacket)
		c.r8(musbRxType + registers).Set(kind)
		c.r8(musbRxInterval + registers).Set(interval)
	} else {
		c.connect(free, 0, ep.Device)
		c.r16(musbTxPacket + registers).Set(ep.MaxPacket)
		c.r8(musbTxType + registers).Set(kind)
		c.r8(musbTxInterval + registers).Set(interval)
	}
	return free, nil
}

// Transfer implements Controller.
func (c *MUSB) Transfer(ep *Endpoint, data []byte) (int, error) {
	channel, err := c.channel(ep)
	if err != nil {
		return 0, err
	}
	if ep.In && ep.Type == Interrupt {
		return c.poll(channel, ep, data)
	}
	end := time.Now().Add(musbTimeout)
	for done := 0; ; {
		chunk := data[done:min(len(data), done+int(ep.MaxPacket))]
		var n int
		if ep.In {
			n, err = c.receive(channel, ep, chunk, end)
		} else {
			n, err = len(chunk), c.send(channel, ep, chunk, end)
		}
		if err != nil {
			return done, err
		}
		done += n
		if done == len(data) || n < len(chunk) {
			return done, nil
		}
	}
}

// poll returns the next report. The hardware asks the device for it between the calls.
func (c *MUSB) poll(channel int, ep *Endpoint, data []byte) (int, error) {
	n, err := c.received(channel, ep, data)
	if err == nil || err == ErrNAK && !c.r16(musbRxStatus+channel*16).HasBits(rxRequest) {
		c.request(channel, ep)
	}
	return n, err
}

func (c *MUSB) receive(channel int, ep *Endpoint, data []byte, end time.Time) (int, error) {
	c.request(channel, ep)
	for {
		n, err := c.received(channel, ep, data)
		if err != ErrNAK {
			return n, err
		}
		if time.Now().After(end) {
			c.release(channel)
			return 0, ErrTimeout
		}
	}
}

// request asks the device for one packet.
func (c *MUSB) request(channel int, ep *Endpoint) {
	r := c.r16(musbRxStatus + channel*16)
	r.Set(rxWriteToggle | uint16(ep.Toggle)*rxToggle)
	r.Set(rxRequest)
}

// received returns the packet that the device sent, or ErrNAK if there is none yet.
func (c *MUSB) received(channel int, ep *Endpoint, data []byte) (int, error) {
	r := c.r16(musbRxStatus + channel*16)
	v := r.Get()
	switch {
	case v&rxStall != 0:
		r.Set(0)
		return 0, ErrStall
	case v&(rxError|rxDataError) != 0:
		r.Set(0)
		return 0, ErrBus
	case v&rxReady == 0:
		return 0, ErrNAK
	}
	n := c.read(channel, data, int(c.r16(musbRxCount+channel*16).Get()&0x1fff))
	r.Set(0)
	ep.Toggle = uint8(r.Get() / rxToggle & 1)
	return n, nil
}

func (c *MUSB) send(channel int, ep *Endpoint, data []byte, end time.Time) error {
	r := c.r16(musbTxStatus + channel*16)
	r.Set(txMode | txWriteToggle | uint16(ep.Toggle)*txToggle)
	c.write(channel, data)
	r.Set(txMode | txReady)
	for {
		v := r.Get()
		var err error
		switch {
		case v&txStall != 0:
			err = ErrStall
		case v&txError != 0:
			err = ErrBus
		case v&(txReady|txNotEmpty) == 0:
			ep.Toggle = uint8(v / txToggle & 1)
			return nil
		case time.Now().After(end):
			err = ErrTimeout
		default:
			continue
		}
		c.release(channel)
		return err
	}
}

// write copies a packet to the FIFO of a channel.
func (c *MUSB) write(channel int, data []byte) {
	for ; len(data) >= 4; data = data[4:] {
		c.fifo(channel).Set(uint32(data[0]) | uint32(data[1])<<8 | uint32(data[2])<<16 | uint32(data[3])<<24)
	}
	for _, b := range data {
		c.r8(musbFIFO + channel*4).Set(b)
	}
}

// read copies a packet from the FIFO of a channel. It ignores data that does not fit.
// The FIFO supports only reads of 32 bits, dsps_read_fifo32 in Linux.
func (c *MUSB) read(channel int, data []byte, size int) int {
	var word uint32
	for i := range size {
		if i%4 == 0 {
			word = c.fifo(channel).Get()
		}
		if i < len(data) {
			data[i] = byte(word)
		}
		word >>= 8
	}
	return min(size, len(data))
}

func (c *MUSB) fifo(channel int) *volatile.Register32 {
	return am335x.Register(c.wrapper + musbCore + musbFIFO + uintptr(channel)*4)
}
