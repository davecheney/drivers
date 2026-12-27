// Package usbhid operates USB keyboards and mice. It uses the boot protocol of HID 1.11.
package usbhid

import (
	"errors"

	"tinygo.org/x/drivers/usbhost"
)

var errEndpoint = errors.New("usbhid: device has no interrupt endpoint")

const (
	class    = 3
	subClass = 1 // boot interface

	protocolKeyboard = 1
	protocolMouse    = 2
)

func match(i *usbhost.Interface, protocol uint8) bool {
	return i.Class == class && i.SubClass == subClass && i.Protocol == protocol
}

func attach(h *usbhost.Host, i *usbhost.Interface) (*usbhost.Endpoint, error) {
	const setIdle, setProtocol = 0x0A, 0x0B
	ep := i.Endpoint(usbhost.Interrupt, true)
	if ep == nil {
		return nil, errEndpoint
	}
	if _, err := h.Controller.Control(i.Device, usbhost.Setup{RequestType: 0x21, Request: setProtocol, Index: uint16(i.Number)}, nil); err != nil {
		return nil, err
	}
	// After this request, the device sends a report only after a change. It can refuse it.
	_, err := h.Controller.Control(i.Device, usbhost.Setup{RequestType: 0x21, Request: setIdle, Index: uint16(i.Number)}, nil)
	if err == usbhost.ErrStall {
		err = nil
	}
	return ep, err
}

// read reads a report. It returns false if there is no report.
func read(h *usbhost.Host, ep *usbhost.Endpoint, report []byte) (int, bool) {
	n, err := h.Interrupt(ep, report)
	if err == usbhost.ErrStall {
		h.ClearHalt(ep)
	}
	return n, err == nil
}

// Key is a usage of the keyboard page, for example 4 for the A key. HID Usage Tables, chapter 10.
type Key uint8

const (
	KeyA          Key = 0x04
	KeyEnter      Key = 0x28
	KeyEscape     Key = 0x29
	KeyBackspace  Key = 0x2A
	KeyTab        Key = 0x2B
	KeySpace      Key = 0x2C
	KeyRight      Key = 0x4F
	KeyLeft       Key = 0x50
	KeyDown       Key = 0x51
	KeyUp         Key = 0x52
	KeyLeftCtrl   Key = 0xE0 // the first of the 8 modifier keys
	KeyRightShift Key = 0xE5
)

// Modifiers has one bit for each modifier key. Bit 0 is the left Ctrl key.
type Modifiers uint8

const (
	Ctrl  Modifiers = 0x11
	Shift Modifiers = 0x22
	Alt   Modifiers = 0x44
	GUI   Modifiers = 0x88
)

// Event is a change of one key.
type Event struct {
	Key       Key
	Modifiers Modifiers // after the change
	Pressed   bool
}

// Rune returns the character of the key on a US keyboard, or 0.
func (e Event) Rune() rune {
	shift := e.Modifiers&Shift != 0
	switch {
	case e.Key >= KeyA && e.Key < KeyA+26:
		if shift {
			return 'A' + rune(e.Key-KeyA)
		}
		return 'a' + rune(e.Key-KeyA)
	case e.Key >= firstSymbol && int(e.Key-firstSymbol) < len(symbols):
		if shift {
			return rune(shiftedSymbols[e.Key-firstSymbol])
		}
		return rune(symbols[e.Key-firstSymbol])
	}
	return 0
}

const (
	firstSymbol    = 0x1E
	symbols        = "1234567890\n\x1b\b\t -=[]\\#;'`,./"
	shiftedSymbols = "!@#$%^&*()\n\x1b\b\t _+{}|~:\"~<>?"
)

// Keyboard is a driver for one keyboard. It retains the last 16 events.
type Keyboard struct {
	ep     *usbhost.Endpoint
	last   [8]byte
	report [8]byte
	events [16]Event
	first  uint8
	count  uint8
}

// Read returns the next event, or false if there is none.
func (k *Keyboard) Read() (Event, bool) {
	if k.count == 0 {
		return Event{}, false
	}
	e := k.events[k.first]
	k.first = (k.first + 1) % uint8(len(k.events))
	k.count--
	return e, true
}

// Connected returns whether the driver has a keyboard.
func (k *Keyboard) Connected() bool { return k.ep != nil }

// Match implements usbhost.Driver.
func (k *Keyboard) Match(i *usbhost.Interface) bool { return match(i, protocolKeyboard) }

// Attach implements usbhost.Driver.
func (k *Keyboard) Attach(h *usbhost.Host, i *usbhost.Interface) (err error) {
	k.ep, err = attach(h, i)
	if err != nil {
		k.ep = nil
	}
	return err
}

// Detach implements usbhost.Driver. It releases all keys.
func (k *Keyboard) Detach() {
	k.ep = nil
	k.update([8]byte{})
}

// Poll implements usbhost.Driver.
func (k *Keyboard) Poll(h *usbhost.Host) {
	if n, ok := read(h, k.ep, k.report[:]); ok && n == len(k.report) && k.report[2] != 1 {
		// The value 1 means that too many keys are pressed.
		k.update(k.report)
	}
}

// update adds an event for each difference. Byte 0 contains the modifiers and bytes 2 to 7 the keys.
func (k *Keyboard) update(report [8]byte) {
	last := k.last
	k.last = report
	modifiers := Modifiers(report[0])
	for i := range 8 {
		if bit := byte(1) << i; (last[0]^report[0])&bit != 0 {
			k.add(Event{KeyLeftCtrl + Key(i), modifiers, report[0]&bit != 0})
		}
	}
	k.compare(last, report, modifiers, false)
	k.compare(report, last, modifiers, true)
}

// compare adds an event for each key that is in a and not in b.
func (k *Keyboard) compare(a, b [8]byte, modifiers Modifiers, pressed bool) {
next:
	for _, key := range a[2:] {
		if key < 4 {
			continue // no key, or an error code
		}
		for _, other := range b[2:] {
			if key == other {
				continue next
			}
		}
		k.add(Event{Key(key), modifiers, pressed})
	}
}

// add removes the oldest event if there is no space.
func (k *Keyboard) add(e Event) {
	size := uint8(len(k.events))
	if k.count == size {
		k.first = (k.first + 1) % size
		k.count--
	}
	k.events[(k.first+k.count)%size] = e
	k.count++
}
