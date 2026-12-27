package framebuffer

import "testing"

func TestLCDCPLL(t *testing.T) {
	for _, test := range []struct{ frequency, m, n uint32 }{
		{148_500_000, 99, 16},
		{54_000_000, 9, 4},
		{50_350_000, 21, 10}, // 50.4 MHz
	} {
		m, n := lcdcPLL(test.frequency)
		got := 24_000_000 * uint64(m) / uint64(n)
		want := 24_000_000 * uint64(test.m) / uint64(test.n)
		diff := func(f uint64) uint64 { return max(f, uint64(test.frequency)) - min(f, uint64(test.frequency)) }
		if diff(got) > diff(want) || n < 1 || n > 128 || m < 2 || m > 2047 {
			t.Errorf("lcdcPLL(%d) = %d, %d, which is %d Hz", test.frequency, m, n, got)
		}
	}
}

func TestLCDCTiming(t *testing.T) {
	for _, test := range []struct {
		mode Mode
		want [3]uint32
	}{
		{Mode1280x720, [3]uint32{0xdb6d9cf8, 0x140512cf, 0x0360ff00}},
		{Mode640x480, [3]uint32{0x2f0f7e70, 0x210a05df, 0x0b50ff00}},
	} {
		got, err := lcdcTiming(test.mode)
		if got != test.want || err != nil {
			t.Errorf("%dx%d: %#x, %v, want %#x", test.mode.Width, test.mode.Height, got, err, test.want)
		}
	}
	for _, change := range []func(*Mode){
		func(m *Mode) { m.Width = 1288 },
		func(m *Mode) { m.Width = 0 },
		func(m *Mode) { m.Clock = 0 },
		func(m *Mode) { m.Clock = 148_500_000 },
		func(m *Mode) { m.SyncY = 65 },
		func(m *Mode) { m.BackX = 1025 },
	} {
		m := Mode1280x720
		change(&m)
		if _, err := lcdcTiming(m); err != errMode {
			t.Errorf("%+v: error is %v", m, err)
		}
	}
}
