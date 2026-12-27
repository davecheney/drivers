// Package usbhost finds the devices on a USB bus and connects them to drivers.
package usbhost

import "errors"

// Controller is a host controller with one root port.
type Controller interface {
	Start() error

	Port() PortStatus

	// ResetPort resets the device on the root port and enables the port.
	ResetPort() error

	// Control does a transfer on endpoint 0, and returns the length of the data.
	Control(d *Device, s Setup, data []byte) (int, error)

	// Transfer does a bulk or interrupt transfer, and returns the length of the data.
	// It stops at a short packet. A bulk transfer waits for its end or a timeout.
	// An interrupt transfer has one packet, and returns ErrNAK immediately if the device has no data.
	Transfer(ep *Endpoint, data []byte) (int, error)
}

var (
	ErrNAK     = errors.New("usb: device has no data")
	ErrStall   = errors.New("usb: device refuses the request")
	ErrTimeout = errors.New("usb: timeout")
	ErrBus     = errors.New("usb: transaction error")

	errController = errors.New("usb: controller does not respond")
	errPort       = errors.New("usb: port did not reset")
)

// Speed is the speed of a device.
type Speed uint8

const (
	High Speed = iota // 480 Mbit/s
	Full              // 12 Mbit/s
	Low               // 1.5 Mbit/s
)

func (s Speed) String() string {
	return [...]string{"high speed", "full speed", "low speed"}[s%3]
}

// PortStatus is the state of the root port.
type PortStatus struct {
	Connected bool
	Enabled   bool // from the end of a reset until the device disconnects
	Speed     Speed
}

// Setup is the request of a control transfer. Its length field is the length of the data.
type Setup struct {
	RequestType, Request uint8
	Value, Index         uint16
}

// EndpointType has the values of the endpoint descriptor.
type EndpointType uint8

const (
	Control EndpointType = iota
	Isochronous
	Bulk
	Interrupt
)
