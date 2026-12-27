package usbhost

import "time"

// Device is a device on the bus. The Host makes it, and it does not change until Detach.
type Device struct {
	Address         uint8 // 0 until the Host selects one
	Speed           Speed
	Parent          *Device // the hub, or nil on the root port
	Port            uint8   // of the hub, from 1
	MaxPacket0      uint16  // of endpoint 0
	Vendor, Product uint16
	Interfaces      []Interface

	hub *hub // nil if the device is not a hub
}

// translator returns the high-speed hub that translates for a slower device, and the port of that hub.
// It returns nil for a high-speed device. The root port must be high-speed.
func (d *Device) translator() (hub *Device, port uint8) {
	if d.Speed == High {
		return nil, 0
	}
	for d.Parent != nil && d.Parent.Speed != High {
		d = d.Parent
	}
	return d.Parent, d.Port
}

// Interface is one function of a device.
type Interface struct {
	Device                    *Device
	Number                    uint8
	Class, SubClass, Protocol uint8
	Endpoints                 []Endpoint
}

// Endpoint returns the first endpoint with this type and direction, or nil.
func (i *Interface) Endpoint(t EndpointType, in bool) *Endpoint {
	for n := range i.Endpoints {
		if ep := &i.Endpoints[n]; ep.Type == t && ep.In == in {
			return ep
		}
	}
	return nil
}

// Endpoint is one end of a bulk or interrupt transfer.
type Endpoint struct {
	Device    *Device
	Number    uint8
	In        bool
	Type      EndpointType
	MaxPacket uint16
	Interval  uint8
	Toggle    uint8 // 0 or 1, for the next packet. The controller changes it.

	next time.Time // of an interrupt transfer
}

// period returns the time between two interrupt transfers, USB 2.0 table 9-13.
func (ep *Endpoint) period() time.Duration {
	if ep.Device.Speed == High {
		return 125 * time.Microsecond << (min(max(ep.Interval, 1), 16) - 1)
	}
	return time.Duration(ep.Interval) * time.Millisecond
}

// parse reads the interfaces from a configuration descriptor. It ignores alternate settings.
func (d *Device) parse(b []byte) {
	const interfaceDescriptor, endpointDescriptor = 4, 5
	d.Interfaces = nil
	var current *Interface
	for len(b) >= 2 && b[0] >= 2 && int(b[0]) <= len(b) {
		switch desc := b[:b[0]]; {
		case desc[1] == interfaceDescriptor && len(desc) >= 9:
			current = nil
			if desc[3] == 0 {
				d.Interfaces = append(d.Interfaces, Interface{
					Device:   d,
					Number:   desc[2],
					Class:    desc[5],
					SubClass: desc[6],
					Protocol: desc[7],
				})
				current = &d.Interfaces[len(d.Interfaces)-1]
			}
		case desc[1] == endpointDescriptor && len(desc) >= 7 && current != nil:
			size := le16(desc[4:]) & 0x7ff
			if size == 0 {
				break
			}
			current.Endpoints = append(current.Endpoints, Endpoint{
				Device:    d,
				Number:    desc[2] & 0x0f,
				In:        desc[2]&0x80 != 0,
				Type:      EndpointType(desc[3] & 3),
				MaxPacket: size,
				Interval:  desc[6],
			})
		}
		b = b[b[0]:]
	}
}

func le16(b []byte) uint16 { return uint16(b[0]) | uint16(b[1])<<8 }
