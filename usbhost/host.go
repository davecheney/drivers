package usbhost

import (
	"errors"
	"time"
)

var (
	errTooMany       = errors.New("usb: too many devices")
	errDescriptor    = errors.New("usb: descriptor is not correct")
	errNotConfigured = errors.New("usb: device has no configuration")
)

// Driver operates one device at a time.
type Driver interface {
	// Match returns whether the driver supports the interface. It does not use the bus.
	Match(i *Interface) bool

	// Attach prepares the device. If it fails, the driver has no device.
	Attach(h *Host, i *Interface) error

	// Detach tells the driver that its device is not on the bus.
	Detach()

	// Poll does the periodic work of the driver. The Host calls it only after Attach.
	Poll(h *Host)
}

// Host finds devices and connects their interfaces to drivers. It operates hubs itself.
type Host struct {
	Controller Controller
	Drivers    []Driver

	owners  []*Device   // the device of each driver
	devices [16]*Device // the index is the address minus one
	tried   bool        // the Host tried to attach the device on the root port
	buf     [18]byte
}

// Start starts the controller. Poll finds the devices.
func (h *Host) Start() error {
	h.owners = make([]*Device, len(h.Drivers))
	return h.Controller.Start()
}

// Poll finds changes on the ports and polls the drivers. A program calls it from its main loop.
// When a person connects a device, Poll waits for more than 100 ms.
// The error is from a device or a hub. Poll does not try the device again until a person connects it again.
func (h *Host) Poll() error {
	err := h.pollRoot()
	for i := range h.devices {
		// A hub can remove other hubs, so do not use a copy of the list.
		if d := h.devices[i]; d != nil && d.hub != nil {
			err = first(err, h.pollHub(d))
		}
	}
	for i, driver := range h.Drivers {
		if h.owners[i] != nil {
			driver.Poll(h)
		}
	}
	return err
}

// Devices returns the devices on the bus. A hub is before the devices on its ports.
func (h *Host) Devices() []*Device {
	var list []*Device
	var add func(parent *Device)
	add = func(parent *Device) {
		for _, d := range h.devices {
			if d != nil && d.Parent == parent {
				list = append(list, d)
				add(d)
			}
		}
	}
	add(nil)
	return list
}

// Interrupt does an interrupt transfer. Between the intervals of the endpoint, it returns ErrNAK.
func (h *Host) Interrupt(ep *Endpoint, data []byte) (int, error) {
	now := time.Now()
	if now.Before(ep.next) {
		return 0, ErrNAK
	}
	ep.next = now.Add(ep.period())
	return h.Controller.Transfer(ep, data)
}

// ClearHalt permits transfers on an endpoint after ErrStall.
func (h *Host) ClearHalt(ep *Endpoint) error {
	index := uint16(ep.Number)
	if ep.In {
		index |= 0x80
	}
	_, err := h.Controller.Control(ep.Device, Setup{RequestType: 0x02, Request: clearFeature, Index: index}, nil)
	ep.Toggle = 0
	return err
}

func (h *Host) pollRoot() error {
	status := h.Controller.Port()
	if root := h.child(nil, 0); root != nil && !status.Enabled {
		h.remove(root)
		h.tried = false
	}
	if !status.Connected {
		h.tried = false
		return nil
	}
	if h.tried {
		return nil
	}
	time.Sleep(debounce)
	if !h.Controller.Port().Connected {
		return nil
	}
	h.tried = true
	return h.attach(nil, 0, func() (Speed, error) {
		err := h.Controller.ResetPort()
		return h.Controller.Port().Speed, err
	})
}

// Standard requests, USB 2.0 table 9-4.
const (
	getStatus        = 0
	clearFeature     = 1
	setFeature       = 3
	setAddress       = 5
	getDescriptor    = 6
	setConfiguration = 9
)

const (
	debounce      = 100 * time.Millisecond // USB 2.0 7.1.7.3
	resetRecovery = 10 * time.Millisecond  // USB 2.0 7.1.7.5
	setTime       = 2 * time.Millisecond   // after setAddress, USB 2.0 9.2.6.3
)

// attach adds the device on a port. It tries two times, because some devices need a second reset.
func (h *Host) attach(parent *Device, port uint8, reset func() (Speed, error)) error {
	var err error
	for range 2 {
		var speed Speed
		if speed, err = reset(); err != nil {
			continue
		}
		time.Sleep(resetRecovery)
		d := &Device{Speed: speed, Parent: parent, Port: port}
		if err = h.configure(d); err == nil {
			return h.connect(d)
		}
	}
	return err
}

// configure selects an address, reads the descriptors and selects the first configuration.
func (h *Host) configure(d *Device) (err error) {
	slot := -1
	for i := range h.devices {
		if h.devices[i] == nil {
			slot = i
			break
		}
	}
	if slot < 0 {
		return errTooMany
	}

	// The first 8 bytes contain the packet size of endpoint 0.
	d.MaxPacket0 = 8
	if d.Speed != Low {
		d.MaxPacket0 = 64
	}
	if err := h.descriptor(d, 1, h.buf[:8]); err != nil {
		return err
	}
	switch h.buf[7] {
	case 8, 16, 32, 64:
		d.MaxPacket0 = uint16(h.buf[7])
	default:
		return errDescriptor
	}
	address := uint8(slot + 1)
	if _, err := h.Controller.Control(d, Setup{Request: setAddress, Value: uint16(address)}, nil); err != nil {
		return err
	}
	time.Sleep(setTime)
	d.Address = address

	if err := h.descriptor(d, 1, h.buf[:18]); err != nil {
		return err
	}
	d.Vendor, d.Product = le16(h.buf[8:]), le16(h.buf[10:])
	if h.buf[17] == 0 {
		return errNotConfigured
	}
	if err := h.descriptor(d, 2, h.buf[:9]); err != nil {
		return err
	}
	size, value := int(le16(h.buf[2:])), h.buf[5]
	if size < 9 || size > 4096 {
		return errDescriptor
	}
	config := make([]byte, size)
	if err := h.descriptor(d, 2, config); err != nil {
		return err
	}
	d.parse(config)
	if _, err := h.Controller.Control(d, Setup{Request: setConfiguration, Value: uint16(value)}, nil); err != nil {
		return err
	}
	h.devices[slot] = d
	return nil
}

// descriptor reads a descriptor and checks its length and type.
func (h *Host) descriptor(d *Device, kind uint8, b []byte) error {
	n, err := h.Controller.Control(d, Setup{RequestType: 0x80, Request: getDescriptor, Value: uint16(kind) << 8}, b)
	if err != nil {
		return err
	}
	if n != len(b) || b[1] != kind {
		return errDescriptor
	}
	return nil
}

// connect gives each interface to the first free driver that supports it.
func (h *Host) connect(d *Device) error {
	var err error
	for n := range d.Interfaces {
		i := &d.Interfaces[n]
		if i.Class == hubClass {
			err = first(err, h.attachHub(i))
			continue
		}
		for k, driver := range h.Drivers {
			if h.owners[k] == nil && driver.Match(i) {
				if e := driver.Attach(h, i); e != nil {
					err = first(err, e)
				} else {
					h.owners[k] = d
				}
				break
			}
		}
	}
	return err
}

// remove detaches a device, and first the devices on its ports.
func (h *Host) remove(d *Device) {
	for _, child := range h.devices {
		if child != nil && child.Parent == d {
			h.remove(child)
		}
	}
	for i, owner := range h.owners {
		if owner == d {
			h.owners[i] = nil
			h.Drivers[i].Detach()
		}
	}
	h.devices[d.Address-1] = nil
}

// child returns the device on a port of a hub, or on the root port.
func (h *Host) child(parent *Device, port uint8) *Device {
	for _, d := range h.devices {
		if d != nil && d.Parent == parent && d.Port == port {
			return d
		}
	}
	return nil
}

func first(a, b error) error {
	if a != nil {
		return a
	}
	return b
}
