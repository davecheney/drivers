package usbhost_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"tinygo.org/x/drivers/internal/usbtest"
	"tinygo.org/x/drivers/usbhost"
)

// fakeDriver supports a class and records the calls.
type fakeDriver struct {
	class uint8
	err   error
	log   string
	polls int
	i     *usbhost.Interface
}

func (d *fakeDriver) Match(i *usbhost.Interface) bool { return i.Class == d.class }

func (d *fakeDriver) Attach(h *usbhost.Host, i *usbhost.Interface) error {
	d.log += fmt.Sprintf("+%x ", i.Device.Product)
	if d.err == nil {
		d.i = i
	}
	return d.err
}

func (d *fakeDriver) Detach() {
	d.log += fmt.Sprintf("-%x ", d.i.Device.Product)
	d.i = nil
}

func (d *fakeDriver) Poll(h *usbhost.Host) {
	if d.i == nil {
		panic("Poll without a device")
	}
	d.polls++
}

func device(product uint16, class byte, speed usbhost.Speed) *usbtest.Device {
	return &usbtest.Device{Speed: speed, Vendor: 0xabcd, Product: product, NumInterfaces: 1,
		Interfaces: []byte{9, 4, 0, 0, 1, class, 1, 2, 0, 7, 5, 0x82, 3, 8, 0, 10}}
}

func start(t *testing.T, b *usbtest.Bus, drivers ...usbhost.Driver) *usbhost.Host {
	t.Helper()
	t.Parallel()
	h := &usbhost.Host{Controller: b, Drivers: drivers}
	if err := h.Start(); err != nil {
		t.Fatal(err)
	}
	poll(t, h)
	return h
}

func poll(t *testing.T, h *usbhost.Host) {
	t.Helper()
	// The status endpoint of a high-speed hub has an interval of 125 µs, and other hubs 1 ms.
	for range 3 {
		time.Sleep(time.Millisecond)
		if err := h.Poll(); err != nil {
			t.Fatal(err)
		}
	}
}

func tree(h *usbhost.Host) string {
	s := ""
	for _, d := range h.Devices() {
		for p := d.Parent; p != nil; p = p.Parent {
			s += "."
		}
		s += fmt.Sprintf("%x:%d ", d.Product, d.Address)
	}
	return strings.TrimSpace(s)
}

func check(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %q, want %q", what, got, want)
	}
}

func TestRootPort(t *testing.T) {
	b := usbtest.NewBus(t)
	d := &fakeDriver{class: 3}
	h := start(t, b, d)
	check(t, "empty port", tree(h)+d.log, "")

	b.Plug(device(0x10, 3, usbhost.Low))
	poll(t, h)
	check(t, "attach", tree(h)+" "+d.log, "10:1 +10 ")
	if d.i.SubClass != 1 || d.i.Protocol != 2 || d.i.Device.Vendor != 0xabcd || d.polls == 0 {
		t.Errorf("interface is %+v, %d polls", d.i, d.polls)
	}
	ep := d.i.Endpoint(usbhost.Interrupt, true)
	if ep == nil || ep.Number != 2 || ep.MaxPacket != 8 || ep.Interval != 10 || ep.Device != d.i.Device {
		t.Errorf("endpoint is %+v", ep)
	}

	// A person replaces the device between two polls.
	b.Plug(device(0x11, 3, usbhost.High))
	poll(t, h)
	b.Plug(nil)
	poll(t, h)
	check(t, "detach", tree(h)+d.log, "+10 -10 +11 -11 ")
}

func TestHubs(t *testing.T) {
	b := usbtest.NewBus(t)
	hub, inner := usbtest.NewHub(usbhost.High, 4), usbtest.NewHub(usbhost.Full, 3)
	inner.Product = 2
	b.PlugHub(hub, 1, device(0x10, 3, usbhost.Low))
	b.PlugHub(hub, 4, inner)
	b.PlugHub(inner, 3, device(0x20, 8, usbhost.Full))
	b.PlugHub(inner, 1, device(0x30, 3, usbhost.Low))
	b.Plug(hub)
	k1, k2, disk := &fakeDriver{class: 3}, &fakeDriver{class: 3}, &fakeDriver{class: 8}
	h := start(t, b, k1, k2, disk)
	poll(t, h)
	check(t, "tree", tree(h), "1:1 .10:2 .2:3 ..30:4 ..20:5")
	check(t, "drivers", k1.log+k2.log+disk.log, "+10 +30 +20 ")

	b.PlugHub(hub, 1, nil)
	poll(t, h)
	// The free address and the free driver are for the next device.
	b.PlugHub(inner, 2, device(0x40, 3, usbhost.Full))
	poll(t, h)
	check(t, "replaced", tree(h), "1:1 .2:3 ..40:2 ..30:4 ..20:5")
	check(t, "keyboard 1", k1.log, "+10 -10 +40 ")

	b.PlugHub(hub, 4, nil)
	poll(t, h)
	check(t, "no inner hub", tree(h), "1:1")
	check(t, "drivers", k1.log+k2.log+disk.log, "+10 -10 +40 -40 +30 -30 +20 -20 ")

	b.PlugHub(hub, 4, inner)
	poll(t, h)
	b.Plug(nil)
	poll(t, h)
	check(t, "empty", tree(h), "")
}

func TestFailures(t *testing.T) {
	t.Parallel()
	b := usbtest.NewBus(t)
	hub := usbtest.NewHub(usbhost.High, 4)
	slow, broken := device(0x10, 3, usbhost.Full), device(0x20, 3, usbhost.Full)
	slow.FailResets, broken.FailResets = 1, 1000
	b.PlugHub(hub, 1, broken)
	b.PlugHub(hub, 2, slow)
	b.PlugHub(hub, 3, device(0x30, 8, usbhost.Full))
	b.PlugHub(hub, 4, device(0x40, 7, usbhost.Full))
	b.Plug(hub)
	k, disk := &fakeDriver{class: 3}, &fakeDriver{class: 8, err: errors.New("not ready")}
	h := &usbhost.Host{Controller: b, Drivers: []usbhost.Driver{k, disk}}
	h.Start()
	if err := h.Poll(); err != usbhost.ErrBus {
		t.Errorf("Poll returned %v", err)
	}
	check(t, "tree", tree(h), "1:1 .10:2 .30:3 .40:4")
	resets := broken.FailResets
	poll(t, h) // no more errors
	if broken.FailResets != resets {
		t.Error("the host tried the device again")
	}
	if disk.polls != 0 {
		t.Error("the host polled a driver without a device")
	}
	b.PlugHub(hub, 3, nil)
	poll(t, h)
	check(t, "drivers", k.log+disk.log, "+10 +30 ")

	// A device can fail on the root port too.
	b = usbtest.NewBus(t)
	b.Plug(broken)
	h = &usbhost.Host{Controller: b}
	h.Start()
	if err := h.Poll(); err != usbhost.ErrBus {
		t.Errorf("Poll returned %v", err)
	}
	poll(t, h)
	if b.Resets != 2 {
		t.Errorf("%d resets, want 2", b.Resets)
	}
}

func TestTooManyDevices(t *testing.T) {
	t.Parallel()
	b := usbtest.NewBus(t)
	hub, inner := usbtest.NewHub(usbhost.High, 7), usbtest.NewHub(usbhost.High, 7)
	third := usbtest.NewHub(usbhost.High, 7)
	b.PlugHub(hub, 7, inner)
	b.PlugHub(inner, 7, third)
	for i, d := range []*usbtest.Device{hub, inner, third} {
		for p := 1; p < 7; p++ {
			b.PlugHub(d, p, device(uint16(i<<4+p), 3, usbhost.Full))
		}
	}
	b.Plug(hub)
	h := &usbhost.Host{Controller: b}
	h.Start()
	if err := h.Poll(); err == nil {
		t.Error("Poll returned no error")
	}
	if n := len(h.Devices()); n != 16 {
		t.Errorf("%d devices, want 16", n)
	}
}

// TestDescriptors checks incorrect configuration descriptors.
func TestDescriptors(t *testing.T) {
	t.Parallel()
	for _, data := range [][]byte{
		{},
		{9, 4, 0},
		{0, 4, 0, 0},
		{9, 4, 0, 0, 1, 3, 1, 2, 0, 200, 5, 1},
		{7, 5, 0x81, 3, 8, 0, 1}, // an endpoint without an interface
		{9, 4, 0, 1, 1, 3, 1, 2, 0, 7, 5, 0x81, 3, 8, 0, 1},                            // only an alternate setting
		{9, 4, 0, 0, 1, 3, 1, 2, 0, 9, 4, 0, 1, 1, 3, 1, 2, 0, 7, 5, 0x81, 3, 8, 0, 1}, // both settings
	} {
		b := usbtest.NewBus(t)
		d := device(0x10, 3, usbhost.Full)
		d.Interfaces = data
		b.Plug(d)
		h := &usbhost.Host{Controller: b}
		h.Start()
		if err := h.Poll(); err != nil {
			t.Errorf("% x: %v", data, err)
			continue
		}
		for _, i := range h.Devices()[0].Interfaces {
			if len(i.Endpoints) != 0 {
				t.Errorf("% x: interface is %+v", data, i)
			}
		}
	}
}
