package usbhid

import (
	"reflect"
	"testing"
	"time"

	"tinygo.org/x/drivers/internal/usbtest"
	"tinygo.org/x/drivers/usbhost"
)

// device returns a simulated device, which sends the reports in the queue.
func device(protocol byte, size byte, queue *[][]byte) *usbtest.Device {
	return &usbtest.Device{
		Speed: usbhost.Low, NumInterfaces: 1,
		Interfaces: []byte{9, 4, 0, 0, 1, 3, 1, protocol, 0, 9, 0x21, 0x11, 1, 0, 1, 0x22, 63, 0, 7, 5, 0x81, 3, size, 0, 1},
		Control: func(s usbhost.Setup, data []byte) (int, error) {
			if s.RequestType == 0x21 && s.Request == 0x0B && s.Value == 0 {
				return 0, nil
			}
			return 0, usbhost.ErrStall // many mice refuse the idle request
		},
		Transfer: func(ep *usbhost.Endpoint, data []byte) (int, error) {
			if len(*queue) == 0 {
				return 0, usbhost.ErrNAK
			}
			n := copy(data, (*queue)[0])
			*queue = (*queue)[1:]
			return n, nil
		},
	}
}

func start(t *testing.T, d *usbtest.Device, driver usbhost.Driver) (*usbtest.Bus, *usbhost.Host) {
	t.Helper()
	b := usbtest.NewBus(t)
	b.Plug(d)
	h := &usbhost.Host{Controller: b, Drivers: []usbhost.Driver{driver}}
	if err := h.Start(); err != nil {
		t.Fatal(err)
	}
	return b, h
}

func poll(t *testing.T, h *usbhost.Host) {
	t.Helper()
	time.Sleep(time.Millisecond) // the interval of the endpoint
	if err := h.Poll(); err != nil {
		t.Fatal(err)
	}
}

func TestKeyboard(t *testing.T) {
	queue := [][]byte{}
	k := &Keyboard{}
	b, h := start(t, device(1, 8, &queue), k)
	poll(t, h)
	if !k.Connected() {
		t.Fatal("no keyboard")
	}
	for _, test := range []struct {
		name   string
		report []byte
		want   []Event
	}{
		{"press A", []byte{0, 0, 4, 0, 0, 0, 0, 0}, []Event{{KeyA, 0, true}}},
		{"no change", []byte{0, 0, 4, 0, 0, 0, 0, 0}, nil},
		{"press Shift and 1", []byte{2, 0, 4, 0x1E, 0, 0, 0, 0}, []Event{{0xE1, 2, true}, {0x1E, 2, true}}},
		{"too many keys", []byte{2, 0, 1, 1, 1, 1, 1, 1}, nil},
		{"short report", []byte{0, 0, 0}, nil},
		{"release A, new order", []byte{2, 0, 0x1E, 0, 0, 0, 0, 0}, []Event{{KeyA, 2, false}}},
		{"change of key", []byte{2, 0, 0x1F, 0, 0, 0, 0, 0}, []Event{{0x1E, 2, false}, {0x1F, 2, true}}},
	} {
		queue = append(queue, test.report)
		poll(t, h)
		var got []Event
		for e, ok := k.Read(); ok; e, ok = k.Read() {
			got = append(got, e)
		}
		if !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s: got %v, want %v", test.name, got, test.want)
		}
	}

	// A person disconnects the keyboard while keys are pressed.
	b.Plug(nil)
	poll(t, h)
	shift, _ := k.Read()
	two, _ := k.Read()
	if k.Connected() || shift != (Event{0xE1, 0, false}) || two != (Event{0x1F, 0, false}) {
		t.Errorf("after the removal: %v, %v", shift, two)
	}
}

func TestQueue(t *testing.T) {
	k := &Keyboard{}
	for i := range 20 {
		k.add(Event{Key: Key(i)})
	}
	for i := 4; i < 20; i++ {
		if e, ok := k.Read(); !ok || e.Key != Key(i) {
			t.Fatalf("got %v, %v, want %d", e, ok, i)
		}
	}
	if _, ok := k.Read(); ok {
		t.Error("the queue is not empty")
	}
}

func TestRune(t *testing.T) {
	for _, test := range []struct {
		key          Key
		plain, shift rune
	}{
		{KeyA, 'a', 'A'}, {0x1D, 'z', 'Z'}, {0x1E, '1', '!'}, {0x27, '0', ')'}, {KeyEnter, '\n', '\n'},
		{KeyEscape, 0x1b, 0x1b}, {KeyBackspace, '\b', '\b'}, {KeyTab, '\t', '\t'}, {KeySpace, ' ', ' '},
		{0x2D, '-', '_'}, {0x33, ';', ':'}, {0x35, '`', '~'}, {0x38, '/', '?'}, {0x39, 0, 0}, {KeyUp, 0, 0}, {3, 0, 0},
	} {
		if got := (Event{Key: test.key}).Rune(); got != test.plain {
			t.Errorf("%#x: got %q, want %q", test.key, got, test.plain)
		}
		if got := (Event{Key: test.key, Modifiers: 0x20}).Rune(); got != test.shift {
			t.Errorf("%#x with Shift: got %q, want %q", test.key, got, test.shift)
		}
	}
}

func TestMouse(t *testing.T) {
	queue := [][]byte{{1, 5, 0xFF, 0}, {1, 100, 0x80}, {3, 100, 0, 1}}
	m := &Mouse{}
	b, h := start(t, device(2, 4, &queue), m)
	for range 5 {
		poll(t, h)
	}
	if x, y, buttons := m.Read(); x != 205 || y != -129 || buttons != Left|Right {
		t.Errorf("got %d, %d, %d", x, y, buttons)
	}
	if x, y, buttons := m.Read(); x != 0 || y != 0 || buttons != Left|Right {
		t.Errorf("got %d, %d, %d", x, y, buttons)
	}
	b.Plug(nil)
	poll(t, h)
	if _, _, buttons := m.Read(); buttons != 0 || m.Connected() {
		t.Error("the mouse is not detached")
	}
}
