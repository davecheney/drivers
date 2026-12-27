package usbhid

import "tinygo.org/x/drivers/usbhost"

// Buttons has one bit for each mouse button.
type Buttons uint8

const (
	Left Buttons = 1 << iota
	Right
	Middle
)

// Mouse is a driver for one mouse.
type Mouse struct {
	ep      *usbhost.Endpoint
	report  [8]byte
	buttons Buttons
	x, y    int
}

// Read returns the motion since the last call and the buttons that are pressed now.
// Positive values are to the right and down.
func (m *Mouse) Read() (x, y int, buttons Buttons) {
	x, y = m.x, m.y
	m.x, m.y = 0, 0
	return x, y, m.buttons
}

// Connected returns whether the driver has a mouse.
func (m *Mouse) Connected() bool { return m.ep != nil }

// Match implements usbhost.Driver.
func (m *Mouse) Match(i *usbhost.Interface) bool { return match(i, protocolMouse) }

// Attach implements usbhost.Driver.
func (m *Mouse) Attach(h *usbhost.Host, i *usbhost.Interface) (err error) {
	m.ep, err = attach(h, i)
	if err != nil {
		m.ep = nil
	}
	return err
}

// Detach implements usbhost.Driver.
func (m *Mouse) Detach() {
	m.ep, m.buttons = nil, 0
}

// Poll implements usbhost.Driver.
func (m *Mouse) Poll(h *usbhost.Host) {
	if n, ok := read(h, m.ep, m.report[:]); ok && n >= 3 {
		m.buttons = Buttons(m.report[0])
		m.x += int(int8(m.report[1]))
		m.y += int(int8(m.report[2]))
	}
}
