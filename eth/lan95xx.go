// Package eth operates Ethernet devices. A frame starts with its destination address and ends before its CRC.
package eth

import (
	"encoding/binary"
	"errors"
	"time"

	"tinygo.org/x/drivers/usbhost"
)

// MaxFrame is the length of the longest frame.
const MaxFrame = 1514

var (
	errNoDevice = errors.New("eth: no device")
	errNoLink   = errors.New("eth: no link")
	errEndpoint = errors.New("eth: device has no bulk endpoints")
	errLength   = errors.New("eth: incorrect frame length")
	errBuffer   = errors.New("eth: frame is longer than the buffer")
	errHeader   = errors.New("eth: incorrect header from the device")
	errTimeout  = errors.New("eth: device does not respond")
)

// LAN95xx is a driver for the LAN9512 and the LAN9514 on the Raspberry Pi 1B, 2B and 3B.
type LAN95xx struct {
	// MAC returns the address of the device, which has none after a reset.
	MAC func() ([6]byte, error)

	device     *usbhost.Device // nil without a device
	host       *usbhost.Host
	in, out    *usbhost.Endpoint
	link       bool
	check      time.Time // of the link
	macControl uint32

	value    [4]byte // of a register
	received []byte  // the part of rx that Receive did not return
	rx       [2048]byte
	tx       [txHeader + MaxFrame]byte
}

// Registers and their bits, from drivers/usb/eth/smsc95xx.c in U-Boot and drivers/net/usb/smsc95xx.h in Linux.
const (
	regIntStatus   = 0x08
	regTxConfig    = 0x10
	regConfig      = 0x14
	regPower       = 0x20
	regLED         = 0x24
	regFlowConfig  = 0x2c
	regBurst       = 0x38
	regBulkInDelay = 0x6c
	regMACControl  = 0x100
	regAddressHigh = 0x104
	regAddressLow  = 0x108
	regMIIAddress  = 0x114
	regMIIData     = 0x118
	regFlow        = 0x11c
	regChecksum    = 0x130

	txConfigOn = 1 << 2

	configBurst      = 1 << 1
	configReset      = 1 << 3
	configFrames     = 1 << 5 // more than one frame in a transfer
	configOffset     = 3 << 9 // of the received data
	configEmptyIsNAK = 1 << 12

	powerResetPHY = 1 << 4

	macRxEnable     = 1 << 2
	macTxEnable     = 1 << 3
	macHashFilter   = 1<<13 | 1<<15
	macPromiscuous  = 1 << 18
	macAllMulticast = 1 << 19
	macFullDuplex   = 1 << 20
	macIgnoreOwn    = 1 << 23

	miiBusy  = 1 << 0
	miiWrite = 1 << 1
	miiPHY   = 1 << 11 // the address of the internal PHY

	txHeader     = 8
	txFirst      = 1 << 13
	txLast       = 1 << 12
	rxHeader     = 4
	rxError      = 1 << 15
	rxLengthPos  = 16
	rxLengthMask = 0x3fff
)

const (
	shortestFrame  = 14 // the addresses and the type
	frameCRC       = 4
	requestTimeout = time.Second
	linkInterval   = time.Second
)

// PHY registers and their bits, IEEE 802.3 22.2.4 and 28.2.4.
const (
	phyControl   = 0
	phyStatus    = 1
	phyAdvertise = 4
	phyPartner   = 5

	controlRestart   = 1 << 9
	controlNegotiate = 1 << 12

	statusLink = 1 << 2

	ability10Full   = 1 << 6
	ability100Half  = 1 << 7
	ability100Full  = 1 << 8
	abilityAll      = 1 | 1<<5 | ability10Full | ability100Half | ability100Full
	abilityOver10Mb = ability100Half | ability100Full
)

// Match implements usbhost.Driver.
func (d *LAN95xx) Match(i *usbhost.Interface) bool {
	return i.Device.Vendor == 0x0424 && i.Device.Product == 0xec00
}

// Attach implements usbhost.Driver. It does not wait for a link.
func (d *LAN95xx) Attach(h *usbhost.Host, i *usbhost.Interface) error {
	d.in, d.out = i.Endpoint(usbhost.Bulk, true), i.Endpoint(usbhost.Bulk, false)
	if d.in == nil || d.out == nil {
		return errEndpoint
	}
	d.host, d.device = h, i.Device
	if err := d.setup(); err != nil {
		d.Detach()
		return err
	}
	return nil
}

// Detach implements usbhost.Driver.
func (d *LAN95xx) Detach() {
	d.device, d.link, d.received = nil, false, nil
	d.check = time.Time{}
}

// Poll implements usbhost.Driver. It checks the link one time each second.
func (d *LAN95xx) Poll(h *usbhost.Host) {
	if now := time.Now(); !now.Before(d.check) {
		d.check = now.Add(linkInterval)
		if err := d.checkLink(); err != nil {
			d.link = false
		}
	}
}

// Link reports whether the device has a link to the network.
func (d *LAN95xx) Link() bool { return d.link }

// Send sends a frame. It returns an error if there is no link.
// The device adds bytes to a frame that is too short for the network.
func (d *LAN95xx) Send(frame []byte) error {
	if !d.link {
		return errNoLink
	}
	if len(frame) < shortestFrame || len(frame) > MaxFrame {
		return errLength
	}
	binary.LittleEndian.PutUint32(d.tx[0:], uint32(len(frame))|txFirst|txLast)
	binary.LittleEndian.PutUint32(d.tx[4:], uint32(len(frame)))
	data := d.tx[:txHeader+copy(d.tx[txHeader:], frame)]
	if _, err := d.transfer(d.out, data); err != nil {
		return err
	}
	if len(data)%int(d.out.MaxPacket) == 0 {
		// A short packet ends the transfer, as in Linux.
		_, err := d.transfer(d.out, nil)
		return err
	}
	return nil
}

// Receive copies a frame and returns its length. It does not wait, and returns 0 if there is no frame.
// The buffer needs space for MaxFrame bytes.
func (d *LAN95xx) Receive(frame []byte) (int, error) {
	if d.device == nil {
		return 0, errNoDevice
	}
	if len(d.received) == 0 {
		n, err := d.transfer(d.in, d.rx[:])
		if n == 0 || err != nil {
			return 0, err
		}
		d.received = d.rx[:n]
	}
	b := d.received
	d.received = nil
	if len(b) < rxHeader {
		return 0, errHeader
	}
	header := binary.LittleEndian.Uint32(b)
	size := int(header >> rxLengthPos & rxLengthMask)
	b = b[rxHeader:]
	if size > len(b) {
		return 0, errHeader
	}
	// The next frame starts at a multiple of 4 bytes.
	d.received = b[min(len(b), (size+3)&^3):]
	if header&rxError != 0 || size < shortestFrame+frameCRC {
		return 0, nil // the network damaged the frame
	}
	b = b[:size-frameCRC]
	if len(b) > len(frame) {
		return 0, errBuffer
	}
	return copy(frame, b), nil
}

func (d *LAN95xx) transfer(ep *usbhost.Endpoint, data []byte) (int, error) {
	n, err := d.host.Controller.Transfer(ep, data)
	if err == usbhost.ErrStall {
		d.host.ClearHalt(ep)
	}
	return n, err
}

// setup resets the device and starts the negotiation of the link.
func (d *LAN95xx) setup() error {
	mac, err := d.MAC()
	if err != nil {
		return err
	}
	if err := d.reset(regConfig, configReset); err != nil {
		return err
	}
	if err := d.reset(regPower, powerResetPHY); err != nil {
		return err
	}
	config, err := d.read(regConfig)
	if err != nil {
		return err
	}
	control, err := d.read(regMACControl)
	if err != nil {
		return err
	}
	d.macControl = control&^(macHashFilter|macPromiscuous|macAllMulticast) | macTxEnable | macRxEnable
	for _, r := range [...]struct {
		register uint16
		value    uint32
	}{
		{regAddressLow, binary.LittleEndian.Uint32(mac[:])},
		{regAddressHigh, uint32(binary.LittleEndian.Uint16(mac[4:]))},
		// Without a frame, the device sends an empty packet. Receive does not wait for this reason.
		{regConfig, config &^ (configEmptyIsNAK | configOffset | configFrames | configBurst)},
		{regBurst, 0},
		{regBulkInDelay, 0x2000},
		{regIntStatus, 0xffffffff},
		{regLED, 1<<24 | 1<<20 | 1<<16}, // speed, link and duplex
		{regFlow, 0},
		{regFlowConfig, 0x00f830a1},
		{regChecksum, 0},
		{regMACControl, d.macControl},
		{regTxConfig, txConfigOn},
	} {
		if err := d.write(r.register, r.value); err != nil {
			return err
		}
	}
	if err := d.writePHY(phyAdvertise, abilityAll); err != nil {
		return err
	}
	return d.writePHY(phyControl, controlNegotiate|controlRestart)
}

// checkLink sets the duplex mode for a new link.
func (d *LAN95xx) checkLink() error {
	status, err := d.readPHY(phyStatus)
	if err != nil {
		return err
	}
	if status&statusLink == 0 {
		d.link = false
		return nil
	}
	if d.link {
		return nil
	}
	partner, err := d.readPHY(phyPartner)
	if err != nil {
		return err
	}
	// The link uses the first common ability in the order of IEEE 802.3 annex 28B.3.
	// We have all of them, and a partner without negotiation is half duplex.
	d.macControl = d.macControl&^macFullDuplex | macIgnoreOwn
	if partner&ability100Full != 0 || partner&abilityOver10Mb == 0 && partner&ability10Full != 0 {
		d.macControl = d.macControl&^macIgnoreOwn | macFullDuplex
	}
	if err := d.write(regMACControl, d.macControl); err != nil {
		return err
	}
	d.link = true
	return nil
}

func (d *LAN95xx) readPHY(register uint32) (uint16, error) {
	if err := d.operatePHY(register, 0); err != nil {
		return 0, err
	}
	value, err := d.read(regMIIData)
	return uint16(value), err
}

func (d *LAN95xx) writePHY(register, value uint32) error {
	if err := d.write(regMIIData, value); err != nil {
		return err
	}
	return d.operatePHY(register, miiWrite)
}

// operatePHY starts a read or a write, and waits for its end.
func (d *LAN95xx) operatePHY(register, operation uint32) error {
	if err := d.write(regMIIAddress, miiPHY|register<<6|operation|miiBusy); err != nil {
		return err
	}
	return d.wait(regMIIAddress, miiBusy)
}

// reset sets a bit, and waits until the device clears it.
func (d *LAN95xx) reset(register uint16, bit uint32) error {
	if err := d.write(register, bit); err != nil {
		return err
	}
	return d.wait(register, bit)
}

// wait waits until a bit is 0.
func (d *LAN95xx) wait(register uint16, bit uint32) error {
	for end := time.Now().Add(requestTimeout); ; time.Sleep(time.Millisecond) {
		value, err := d.read(register)
		if err != nil || value&bit == 0 {
			return err
		}
		if time.Now().After(end) {
			return errTimeout
		}
	}
}

func (d *LAN95xx) read(register uint16) (uint32, error) {
	n, err := d.host.Controller.Control(d.device, usbhost.Setup{RequestType: 0xc0, Request: 0xa1, Index: register}, d.value[:])
	if err == nil && n != len(d.value) {
		err = errHeader
	}
	return binary.LittleEndian.Uint32(d.value[:]), err
}

func (d *LAN95xx) write(register uint16, value uint32) error {
	binary.LittleEndian.PutUint32(d.value[:], value)
	_, err := d.host.Controller.Control(d.device, usbhost.Setup{RequestType: 0x40, Request: 0xa0, Index: register}, d.value[:])
	return err
}
