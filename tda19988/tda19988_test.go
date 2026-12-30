package tda19988

import (
	"testing"

	"tinygo.org/x/drivers/framebuffer"
	"tinygo.org/x/machine/i2c"
)

// chip simulates the pages of the transmitter and a connected monitor.
type chip struct {
	cec    [256]byte
	pages  [256][256]byte
	page   byte
	writes []register
}

func (c *chip) Transfer(address uint8, prefix, w, r []byte) error {
	registers := &c.cec
	if address == addressHDMI {
		if c.cec[cecEnable]&2 == 0 {
			return i2c.ErrNoDevice
		}
		registers = &c.pages[c.page]
	} else if address != addressCEC {
		return i2c.ErrNoDevice
	}
	if len(prefix) == 2 {
		switch {
		case address == addressHDMI && prefix[0] == 0xff:
			c.page = prefix[1]
		default:
			registers[prefix[0]] = prefix[1]
			if address == addressHDMI {
				r := register(c.page)<<8 | register(prefix[0])
				c.writes = append(c.writes, r)
				if r == regEDIDControl && prefix[1] == 1 {
					c.pages[0][regInterrupt2] = 2
				}
			}
		}
		return nil
	}
	copy(r, registers[prefix[0]:])
	return nil
}

func newChip() *chip {
	c := &chip{}
	c.pages[0][regVersionLow], c.pages[0][regVersionHigh] = 0x31, 0x03
	c.cec[cecLevel] = 3
	return c
}

func TestStart(t *testing.T) {
	c := newChip()
	d := &Driver{Bus: c}
	if err := d.Start(framebuffer.Mode1280x720); err != nil {
		t.Fatal(err)
	}
	get := func(r register) uint16 { return uint16(c.pages[r>>8][r&0xff])<<8 | uint16(c.pages[r>>8][r&0xff+1]) }
	for _, test := range []struct {
		name string
		r    register
		want uint16
	}{
		{"REFPIX", 0x00a1, 153},
		{"REFLINE", 0x00a3, 6},
		{"NPIX", 0x00a5, 1650},
		{"NLINE", 0x00a7, 750},
		{"VS_LINE_STRT_1", 0x00a9, 5},
		{"VS_LINE_END_1", 0x00ad, 10},
		{"HS_PIX_START", 0x00b9, 110},
		{"HS_PIX_STOP", 0x00bb, 150},
		{"VWIN_START_1", 0x00bd, 29},
		{"VWIN_END_1", 0x00bf, 749},
		{"DE_START", 0x00c5, 370},
		{"DE_STOP", 0x00c7, 1650},
	} {
		if got := get(test.r); got != test.want {
			t.Errorf("%s is %d, want %d", test.name, got, test.want)
		}
	}
	if got := c.pages[2][1]; got != 1 {
		t.Errorf("PLL divider is %d, want 1", got)
	}
	if last := c.writes[len(c.writes)-1]; last != 0x00ca {
		t.Errorf("last register is %#x, want TBG_CNTRL_0", last)
	}
}

func TestStartOtherChip(t *testing.T) {
	c := newChip()
	c.pages[0][regVersionHigh] = 2
	if err := (&Driver{Bus: c}).Start(framebuffer.Mode1280x720); err != errChip {
		t.Errorf("error is %v", err)
	}
}

func TestEDID(t *testing.T) {
	c := newChip()
	d := &Driver{Bus: c}
	if connected, err := d.Connected(); !connected || err != nil {
		t.Errorf("Connected() = %v, %v", connected, err)
	}
	c.pages[9][1], c.pages[9][127] = 0xff, 1
	var block [128]byte
	if err := d.EDID(&block); err != nil || block[127] != 1 {
		t.Errorf("error is %v", err)
	}
	c.pages[9][127] = 2
	if err := d.EDID(&block); err != errEDID {
		t.Errorf("error with an incorrect sum is %v", err)
	}
}
