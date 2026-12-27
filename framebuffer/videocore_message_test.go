package framebuffer

import "testing"

// reply does what the firmware does with the tags of a message.
func reply(t *testing.T, m *openMessage, pitch, size uint32) {
	i := 2
	for m[i] != 0 {
		value := m[i+3:][:m[i+1]/4]
		switch m[i] {
		case tagAllocate:
			value[0], value[1] = 0xc0000000|0x3c100000, size
		case tagGetPitch:
			value[0] = pitch
		}
		i += 3 + len(value)
	}
	if i != len(m)-1 {
		t.Fatalf("the message ends at %d", i)
	}
}

func TestOpenMessage(t *testing.T) {
	open := func(change func(m *openMessage)) (layout, error) {
		m := newOpenMessage(6, 4, 16)
		reply(t, &m, 32, 128)
		change(&m)
		return m.layout(16)
	}
	l, err := open(func(m *openMessage) {})
	if want := (layout{0x3c100000, 128, 6, 4, 32}); l != want || err != nil {
		t.Errorf("the layout is %+v, %v", l, err)
	}
	for name, change := range map[string]func(m *openMessage){
		"another depth":          func(m *openMessage) { m[15] = 32 },
		"another order":          func(m *openMessage) { m[19] = 0 },
		"no memory":              func(m *openMessage) { m[23] = 0xc0000000 },
		"no width":               func(m *openMessage) { m[10] = 0 },
		"no height":              func(m *openMessage) { m[11] = 0 },
		"memory too small":       func(m *openMessage) { m[24] = 127 },
		"pitch too small":        func(m *openMessage) { m[28] = 10 },
		"pitch not whole pixels": func(m *openMessage) { m[28] = 31 },
	} {
		if _, err := open(change); err != errRefused {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPixelOrder(t *testing.T) {
	for depth, want := range map[uint32]uint32{16: 1, 32: 0} {
		if got := newOpenMessage(6, 4, depth)[19]; got != want {
			t.Errorf("%d bits: order %d, want %d", depth, got, want)
		}
	}
}
