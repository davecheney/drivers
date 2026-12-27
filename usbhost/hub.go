package usbhost

import (
	"errors"
	"time"
)

var errReset = errors.New("usb: hub port did not reset")

const hubClass = 9

// Hub requests, USB 2.0 table 11-15.
const (
	fromHub  = 0xA0
	toPort   = 0x23
	fromPort = 0xA3
)

// Port features, USB 2.0 table 11-17.
const (
	portEnable           = 1
	portReset            = 4
	portPower            = 8
	changeConnection     = 16
	changeReset          = 20
	numChanges           = 5
	statusConnected      = 1 << 0
	statusEnabled        = 1 << 1
	statusLowSpeed       = 1 << 9
	statusHighSpeed      = 1 << 10
	maxPorts             = 31
	resetTimeout         = 500 * time.Millisecond
	resetPollingInterval = 10 * time.Millisecond
)

type hub struct {
	status *Endpoint
	ports  uint8
	check  uint32 // the ports to check at the next poll. The bit is the port number.
}

func (h *Host) attachHub(i *Interface) error {
	d := i.Device
	status := i.Endpoint(Interrupt, true)
	if status == nil {
		return errDescriptor
	}
	// The descriptor can be shorter than 9 bytes only if it is not correct.
	n, err := h.Controller.Control(d, Setup{RequestType: fromHub, Request: getDescriptor, Value: 0x2900}, h.buf[:9])
	if err != nil {
		return err
	}
	if n < 7 {
		return errDescriptor
	}
	ports, powerTime := min(h.buf[2], maxPorts), h.buf[5]
	for port := uint8(1); port <= ports; port++ {
		if err := h.portFeature(d, setFeature, portPower, port); err != nil {
			return err
		}
	}
	time.Sleep(time.Duration(powerTime) * 2 * time.Millisecond)
	d.hub = &hub{status: status, ports: ports, check: 1<<(ports+1) - 2}
	return nil
}

// pollHub checks the ports that changed.
func (h *Host) pollHub(d *Device) error {
	hub := d.hub
	changes := h.buf[:min(int(hub.status.MaxPacket), 4)]
	clear(changes)
	n, err := h.Interrupt(hub.status, changes)
	switch err {
	case nil:
		for i := range n {
			hub.check |= uint32(changes[i]) << (8 * i)
		}
	case ErrNAK:
		err = nil
	case ErrStall:
		err = h.ClearHalt(hub.status)
	}
	for port := uint8(1); port <= hub.ports && hub.check != 0; port++ {
		if hub.check&(1<<port) != 0 {
			hub.check &^= 1 << port
			err = first(err, h.checkPort(d, port))
		}
	}
	hub.check = 0
	return err
}

func (h *Host) checkPort(d *Device, port uint8) error {
	status, changes, err := h.portStatus(d, port)
	if err != nil {
		return err
	}
	for i := uint16(0); i < numChanges; i++ {
		if changes&(1<<i) != 0 {
			if err := h.portFeature(d, clearFeature, changeConnection+i, port); err != nil {
				return err
			}
		}
	}
	child := h.child(d, port)
	if child != nil {
		if changes&1 == 0 && status&statusEnabled != 0 {
			return nil // for example, a change of the current
		}
		h.remove(child)
	} else if changes&1 == 0 && status&statusEnabled != 0 {
		return nil
	}
	if status&statusConnected == 0 {
		return nil
	}
	time.Sleep(debounce)
	if status, _, err = h.portStatus(d, port); err != nil || status&statusConnected == 0 {
		return err
	}
	err = h.attach(d, port, func() (Speed, error) { return h.resetPort(d, port) })
	if err != nil && h.child(d, port) == nil {
		// A device without an address must not respond to requests for the next one.
		h.portFeature(d, clearFeature, portEnable, port)
	}
	return err
}

func (h *Host) resetPort(d *Device, port uint8) (Speed, error) {
	if err := h.portFeature(d, setFeature, portReset, port); err != nil {
		return 0, err
	}
	for start := time.Now(); time.Since(start) < resetTimeout; {
		time.Sleep(resetPollingInterval)
		status, changes, err := h.portStatus(d, port)
		if err != nil {
			return 0, err
		}
		if changes&(1<<(changeReset-changeConnection)) == 0 {
			continue
		}
		if err := h.portFeature(d, clearFeature, changeReset, port); err != nil {
			return 0, err
		}
		switch {
		case status&statusEnabled == 0:
			return 0, errReset
		case status&statusLowSpeed != 0:
			return Low, nil
		case status&statusHighSpeed != 0:
			return High, nil
		default:
			return Full, nil
		}
	}
	return 0, errReset
}

func (h *Host) portStatus(d *Device, port uint8) (status, changes uint16, err error) {
	b := h.buf[:4]
	n, err := h.Controller.Control(d, Setup{RequestType: fromPort, Request: getStatus, Index: uint16(port)}, b)
	if err == nil && n != len(b) {
		err = errDescriptor
	}
	return le16(b), le16(b[2:]), err
}

func (h *Host) portFeature(d *Device, request uint8, feature uint16, port uint8) error {
	_, err := h.Controller.Control(d, Setup{RequestType: toPort, Request: request, Value: feature, Index: uint16(port)}, nil)
	return err
}
