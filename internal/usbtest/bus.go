// Package usbtest simulates a USB bus for the tests of drivers.
package usbtest

import (
	"testing"

	"tinygo.org/x/drivers/usbhost"
)

// Device is a simulated device.
type Device struct {
	Speed           usbhost.Speed
	Vendor, Product uint16
	Interfaces      []byte // the interface and endpoint descriptors
	NumInterfaces   uint8

	// Control receives the requests that are not in chapter 9, or is nil.
	Control func(s usbhost.Setup, data []byte) (int, error)

	// Transfer receives bulk and interrupt transfers, or is nil.
	Transfer func(ep *usbhost.Endpoint, data []byte) (int, error)

	FailResets int // number of resets after which the device does not respond

	address, configuration uint8
	silent                 bool
	ports                  []port
}

type port struct {
	device  *Device
	powered bool
	enabled bool
	changes uint16
}

// Bus is a simulated controller. It implements usbhost.Controller.
type Bus struct {
	Resets int
	t      *testing.T
	root   port
}

// NewBus returns a bus without devices.
func NewBus(t *testing.T) *Bus { return &Bus{t: t, root: port{powered: true}} }

// Plug connects a device to the root port. A nil device disconnects it.
func (b *Bus) Plug(d *Device) { b.root.plug(d) }

// PlugHub connects a device to a port of a hub.
func (b *Bus) PlugHub(hub *Device, number int, d *Device) { hub.ports[number-1].plug(d) }

func (p *port) plug(d *Device) {
	if d != nil {
		d.disconnect()
	}
	p.device, p.enabled = d, false
	p.changes |= 1
}

func (d *Device) disconnect() {
	d.address, d.configuration = 0, 0
	for i := range d.ports {
		p := &d.ports[i]
		p.powered, p.enabled, p.changes = false, false, 0
	}
}

func (p *port) reset() bool {
	if p.device == nil {
		return false
	}
	p.device.disconnect()
	p.device.silent = p.device.FailResets > 0
	p.device.FailResets--
	p.enabled = true
	return true
}

// NewHub returns a hub.
func NewHub(speed usbhost.Speed, ports int) *Device {
	d := &Device{
		Speed: speed, Vendor: 0x1234, Product: 1, NumInterfaces: 1,
		Interfaces: []byte{9, 4, 0, 0, 1, 9, 0, 0, 0, 7, 5, 0x81, 3, 1, 0, 1},
		ports:      make([]port, ports),
	}
	d.Control = d.hubControl
	d.Transfer = func(ep *usbhost.Endpoint, data []byte) (int, error) {
		changed := byte(0)
		for i := range d.ports {
			if p := &d.ports[i]; p.powered && p.changes != 0 {
				changed |= 2 << i
			}
		}
		if changed == 0 {
			return 0, usbhost.ErrNAK
		}
		data[0] = changed
		return 1, nil
	}
	return d
}

func (d *Device) hubControl(s usbhost.Setup, data []byte) (int, error) {
	if s.RequestType == 0xA0 && s.Request == 6 {
		return copy(data, []byte{9, 0x29, byte(len(d.ports)), 0, 0, 5, 0, 0, 0xff}), nil
	}
	if s.Index < 1 || int(s.Index) > len(d.ports) {
		return 0, usbhost.ErrStall
	}
	p := &d.ports[s.Index-1]
	switch {
	case s.RequestType == 0xA3 && s.Request == 0:
		status := uint16(0)
		if p.powered {
			status |= 1 << 8
			if p.device != nil {
				status |= 1
				switch p.device.Speed {
				case usbhost.Low:
					status |= 1 << 9
				case usbhost.High:
					status |= 1 << 10
				}
			}
			if p.enabled {
				status |= 2
			}
		}
		return copy(data, []byte{byte(status), byte(status >> 8), byte(p.changes), byte(p.changes >> 8)}), nil
	case s.RequestType == 0x23 && s.Request == 3 && s.Value == 8:
		p.powered = true
		if p.device != nil {
			p.changes |= 1
		}
		return 0, nil
	case s.RequestType == 0x23 && s.Request == 3 && s.Value == 4 && p.powered:
		if p.reset() {
			p.changes |= 1 << 4
		}
		return 0, nil
	case s.RequestType == 0x23 && s.Request == 1 && s.Value == 1:
		p.enabled = false
		return 0, nil
	case s.RequestType == 0x23 && s.Request == 1 && s.Value >= 16 && s.Value <= 20:
		p.changes &^= 1 << (s.Value - 16)
		return 0, nil
	}
	return 0, usbhost.ErrStall
}

// Start implements usbhost.Controller.
func (b *Bus) Start() error { return nil }

// Port implements usbhost.Controller.
func (b *Bus) Port() usbhost.PortStatus {
	if b.root.device == nil {
		return usbhost.PortStatus{}
	}
	return usbhost.PortStatus{Connected: true, Enabled: b.root.enabled, Speed: b.root.device.Speed}
}

// ResetPort implements usbhost.Controller.
func (b *Bus) ResetPort() error {
	b.Resets++
	if !b.root.reset() {
		return usbhost.ErrTimeout
	}
	return nil
}

func (b *Bus) find(d *usbhost.Device) *Device {
	var match []*Device
	var walk func(p *port)
	walk = func(p *port) {
		if p.device == nil || !p.enabled {
			return
		}
		if p.device.address == d.Address {
			match = append(match, p.device)
		}
		for i := range p.device.ports {
			walk(&p.device.ports[i])
		}
	}
	walk(&b.root)
	if len(match) > 1 {
		b.t.Errorf("%d devices have the address %d", len(match), d.Address)
	}
	if len(match) == 0 || match[0].silent {
		return nil
	}
	if d.Speed != match[0].Speed {
		b.t.Errorf("speed of device %d is %v, want %v", d.Address, d.Speed, match[0].Speed)
	}
	return match[0]
}

// Control implements usbhost.Controller.
func (b *Bus) Control(d *usbhost.Device, s usbhost.Setup, data []byte) (int, error) {
	dev := b.find(d)
	if dev == nil {
		return 0, usbhost.ErrBus
	}
	switch {
	case s.RequestType == 0x80 && s.Request == 6 && s.Value == 0x100:
		return copy(data, []byte{18, 1, 0, 2, 0, 0, 0, 8, byte(dev.Vendor), byte(dev.Vendor >> 8),
			byte(dev.Product), byte(dev.Product >> 8), 0, 1, 0, 0, 0, 1}), nil
	case s.RequestType == 0x80 && s.Request == 6 && s.Value == 0x200:
		size := 9 + len(dev.Interfaces)
		return copy(data, append([]byte{9, 2, byte(size), byte(size >> 8), dev.NumInterfaces, 3, 0, 0x80, 50}, dev.Interfaces...)), nil
	case s.RequestType == 0 && s.Request == 5:
		if dev.address != 0 {
			b.t.Errorf("device %d has an address", dev.address)
		}
		dev.address = uint8(s.Value)
		return 0, nil
	case s.RequestType == 0 && s.Request == 9:
		if s.Value != 3 || dev.address == 0 {
			b.t.Errorf("configuration %d at address %d", s.Value, dev.address)
		}
		dev.configuration = uint8(s.Value)
		return 0, nil
	}
	if dev.configuration == 0 || dev.Control == nil {
		return 0, usbhost.ErrStall
	}
	return dev.Control(s, data)
}

// Transfer implements usbhost.Controller.
func (b *Bus) Transfer(ep *usbhost.Endpoint, data []byte) (int, error) {
	dev := b.find(ep.Device)
	if dev == nil {
		return 0, usbhost.ErrBus
	}
	if dev.configuration == 0 || dev.Transfer == nil {
		b.t.Errorf("incorrect transfer to device %d", ep.Device.Address)
		return 0, usbhost.ErrStall
	}
	return dev.Transfer(ep, data)
}
