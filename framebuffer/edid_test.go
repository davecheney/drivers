package framebuffer

import "testing"

func TestEDIDMode(t *testing.T) {
	var edid [128]byte
	// 1280x720 at 60 Hz, as in CEA-861.
	copy(edid[54:], []byte{0x01, 0x1d, 0x00, 0x72, 0x51, 0xd0, 0x1e, 0x20, 0x6e, 0x28, 0x55, 0x00, 0, 0, 0, 0, 0, 0x1e})
	if m, err := EDIDMode(&edid); m != Mode1280x720 || err != nil {
		t.Errorf("mode is %+v, %v", m, err)
	}
	edid[54+17] = 0x18
	if m, _ := EDIDMode(&edid); !m.SyncLow {
		t.Error("the sync is not active low")
	}
	edid[54+17] = 0x9e
	if _, err := EDIDMode(&edid); err != errMode {
		t.Errorf("interlaced mode: error is %v", err)
	}
	if _, err := EDIDMode(&[128]byte{}); err != errMode {
		t.Errorf("empty data: error is %v", err)
	}
}
