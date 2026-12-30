// Package tda19988 is a driver for the TDA19988 HDMI transmitter.
//
// The program sets it up over I2C. The pixels come from a display controller.
// NXP does not publish the registers. The names and values are from tda998x_drv.c in Linux.
package tda19988

import (
	"errors"
	"time"

	"tinygo.org/x/drivers/framebuffer"
	"tinygo.org/x/machine/i2c"
)

var (
	errChip      = errors.New("tda19988: a different chip is at this address")
	errNoMonitor = errors.New("tda19988: monitor does not send its data")
	errEDID      = errors.New("tda19988: monitor data is not correct")
)

// Driver operates the transmitter. The transmitter uses the addresses 0x70 and 0x34.
type Driver struct {
	Bus i2c.Bus

	awake bool
	page  int16
	buf   [2]byte
}

const (
	addressHDMI = 0x70
	addressCEC  = 0x34
)

// register is the page in the high byte and the address in the low byte.
type register uint16

const (
	regVersionLow  register = 0x0000
	regMain        register = 0x0001
	regVersionHigh register = 0x0002
	regSoftReset   register = 0x000a
	regDDCDisable  register = 0x000b
	regPowerDown   register = 0x000e
	regInterrupt2  register = 0x0011
	regEnableVP0   register = 0x0018
	regRefPixel    register = 0x00a1
	regEDID        register = 0x0900
	regEDIDControl register = 0x09fa
	regDDCAddress  register = 0x09fb
	regMemory      register = 0x129b
	regHDMIMode    register = 0x12b8
)

// Registers of the address 0x34.
const (
	cecClock     = 0xfb
	cecInterrupt = 0xfc
	cecLevel     = 0xfe
	cecEnable    = 0xff
)

type setting struct {
	register register
	value    byte
}

var resetSettings = [...]setting{
	{0x0200, 0x00}, // PLL_SERIAL_1
	{0x0201, 0x01}, // PLL_SERIAL_2
	{0x0202, 0x00}, // PLL_SERIAL_3
	{0x0203, 0x00}, // SERIALIZER
	{0x0204, 0x00}, // BUFFER_OUT
	{0x0205, 0x00}, // PLL_SCG1
	{0x020e, 0x03}, // AUDIO_DIV
	{0x0211, 0x09}, // SEL_CLK
	{0x0207, 0xfa}, // PLL_SCGN1
	{0x0208, 0x00}, // PLL_SCGN2
	{0x0209, 0x5b}, // PLL_SCGR1
	{0x020a, 0x00}, // PLL_SCGR2
	{0x0206, 0x10}, // PLL_SCG2
	{0x0027, 0x24}, // MUX_VP_VIP_OUT
	{regDDCDisable, 0x00},
	{0x129a, 39}, // TX3, the clock of the monitor data
}

var videoSettings = [...]setting{
	{0x00cb, 0x40}, // TBG_CNTRL_1, no HDMI data
	{0x110d, 0x00}, // ENC_CNTRL
	{0x00e4, 0x00}, // HVF_CNTRL_0
	{0x0025, 0x00}, // VIP_CNTRL_5
	{0x0024, 0x00}, // VIP_CNTRL_4
	{0x0203, 0x00}, // SERIALIZER
	{0x00e5, 0x00}, // HVF_CNTRL_1
	{0x00f0, 0x00}, // RPT_CNTRL
	{0x0211, 0x09}, // SEL_CLK
	{0x0080, 0x05}, // MAT_CONTRL, no colour conversion
	{0x0212, 0x09}, // ANA_GENERAL
	{0x00a0, 0x00}, // VIDFORMAT
}

var portSettings = [...]setting{
	{0x00d6, 0x00}, // ENABLE_SPACE
	{regEnableVP0, 0xff},
	{regEnableVP0 + 1, 0xff},
	{regEnableVP0 + 2, 0xff},
	{0x0020, 0x23}, // VIP_CNTRL_0, the wires of each colour
	{0x0021, 0x01}, // VIP_CNTRL_1
	{0x0022, 0x45}, // VIP_CNTRL_2
}

// Start sends a picture with the timing of m. Start the display controller first.
func (d *Driver) Start(m framebuffer.Mode) error {
	if err := d.wake(); err != nil {
		return err
	}
	if err := d.writeAll(videoSettings[:]); err != nil {
		return err
	}
	if err := d.change(regHDMIMode, 1<<1, 0); err != nil { // DVI, without sound
		return err
	}
	if err := d.change(regPowerDown, 0, 1<<0|1<<1); err != nil { // prefilter and conversion
		return err
	}
	// The PLL range is 0 for 80 MHz and more, 1 for 40 MHz and more, and then 2.
	divider := byte(0)
	for divider < 2 && m.Clock < 80_000_000>>divider {
		divider++
	}
	input, output := byte(1<<5), byte(1<<6|1<<2)
	if m.SyncLow {
		input |= 1<<1 | 1<<2
		output |= 1<<0 | 1<<1
	}
	if err := d.writeAll([]setting{{0x0201, divider}, {0x0023, input}}); err != nil {
		return err
	}
	timing := timing(m)
	for i, v := range timing {
		r := regRefPixel + register(2*i)
		if err := d.writeAll([]setting{{r, byte(v >> 8)}, {r + 1, byte(v)}}); err != nil {
			return err
		}
	}
	if err := d.writeAll(portSettings[:]); err != nil {
		return err
	}
	// TBG_CNTRL_0 must be the last register.
	return d.writeAll([]setting{{0x00cb, output}, {0x00ca, 0}})
}

// timing returns the registers from REFPIX to DE_STOP.
func timing(m framebuffer.Mode) [20]uint16 {
	width := m.Width + m.FrontX + m.SyncX + m.BackX
	height := m.Height + m.FrontY + m.SyncY + m.BackY
	firstLine := height - m.Height - 1
	return [20]uint16{
		// The LCDC sends VSYNC one HSYNC pulse late, and RGB needs 3 more pixels.
		uint16(3 + m.FrontX + m.SyncX), // REFPIX
		uint16(1 + m.FrontY),           // REFLINE
		uint16(width),                  // NPIX
		uint16(height),                 // NLINE
		uint16(m.FrontY),               // VS_LINE_STRT_1
		uint16(m.FrontX),               // VS_PIX_STRT_1
		uint16(m.FrontY + m.SyncY),     // VS_LINE_END_1
		uint16(m.FrontX),               // VS_PIX_END_1
		0, 0, 0, 0,                     // the second field
		uint16(m.FrontX),             // HS_PIX_START
		uint16(m.FrontX + m.SyncX),   // HS_PIX_STOP
		uint16(firstLine),            // VWIN_START_1
		uint16(firstLine + m.Height), // VWIN_END_1
		0, 0,                         // the second field
		uint16(width - m.Width), // DE_START
		uint16(width),           // DE_STOP
	}
}

// Connected reports whether a monitor is connected.
func (d *Driver) Connected() (bool, error) {
	if err := d.wake(); err != nil {
		return false, err
	}
	err := d.Bus.Transfer(addressCEC, []byte{cecLevel}, nil, d.buf[:1])
	return d.buf[0]&(1<<1) != 0, err
}

// EDID reads the first block of the data that describes the monitor.
func (d *Driver) EDID(block *[128]byte) error {
	if err := d.wake(); err != nil {
		return err
	}
	if err := d.change(regMemory, 1<<1, 0); err != nil { // turns the memory for the data on
		return err
	}
	if err := d.write(regInterrupt2, 1<<1); err != nil { // enables the flag for a complete read
		return err
	}
	if _, err := d.read(regInterrupt2); err != nil { // clears an old flag
		return err
	}
	if err := d.writeAll([]setting{
		{regDDCAddress, 0xa0}, {regDDCAddress + 1, 0}, {regDDCAddress + 2, 0x60}, {regDDCAddress + 3, 0},
		{regEDIDControl, 1}, {regEDIDControl, 0},
	}); err != nil {
		return err
	}
	for i := 0; ; i++ {
		time.Sleep(time.Millisecond)
		flags, err := d.read(regInterrupt2)
		if err != nil {
			return err
		}
		if flags&(1<<1) != 0 {
			break
		}
		if i == 100 {
			return errNoMonitor
		}
	}
	if err := d.setPage(regEDID); err != nil {
		return err
	}
	if err := d.Bus.Transfer(addressHDMI, []byte{byte(regEDID & 0xff)}, nil, block[:]); err != nil {
		return err
	}
	sum := byte(0)
	for _, b := range block {
		sum += b
	}
	if sum != 0 || block[0] != 0 || block[1] != 0xff {
		return errEDID
	}
	return nil
}

// wake turns the HDMI part on and resets it, on the first call.
func (d *Driver) wake() error {
	if d.awake {
		return nil
	}
	d.page = -1
	if err := d.writeCEC(cecEnable, 1<<1|1<<2); err != nil {
		return err
	}
	const audio, monitorBus = 1 << 0, 1 << 1
	if err := d.write(regSoftReset, audio|monitorBus); err != nil {
		return err
	}
	time.Sleep(50 * time.Millisecond)
	if err := d.write(regSoftReset, 0); err != nil {
		return err
	}
	time.Sleep(50 * time.Millisecond)
	if err := d.change(regMain, 0, 1); err != nil {
		return err
	}
	if err := d.change(regMain, 1, 0); err != nil {
		return err
	}
	low, err := d.read(regVersionLow)
	if err != nil {
		return err
	}
	high, err := d.read(regVersionHigh)
	if err != nil {
		return err
	}
	if low&^0x30 != 0x01 || high != 0x03 { // bits 4 and 5 are options of the chip
		return errChip
	}
	if err := d.writeAll(resetSettings[:]); err != nil {
		return err
	}
	if err := d.writeCEC(cecClock, 1<<7|1<<1); err != nil {
		return err
	}
	if err := d.writeCEC(cecInterrupt, 0); err != nil {
		return err
	}
	d.awake = true
	return nil
}

func (d *Driver) writeCEC(address, value byte) error {
	d.buf = [2]byte{address, value}
	return d.Bus.Transfer(addressCEC, d.buf[:], nil, nil)
}

func (d *Driver) writeAll(settings []setting) error {
	for _, s := range settings {
		if err := d.write(s.register, s.value); err != nil {
			return err
		}
	}
	return nil
}

func (d *Driver) write(r register, value byte) error {
	if err := d.setPage(r); err != nil {
		return err
	}
	d.buf = [2]byte{byte(r), value}
	return d.Bus.Transfer(addressHDMI, d.buf[:], nil, nil)
}

func (d *Driver) read(r register) (byte, error) {
	if err := d.setPage(r); err != nil {
		return 0, err
	}
	d.buf[0] = byte(r)
	err := d.Bus.Transfer(addressHDMI, d.buf[:1], nil, d.buf[1:])
	return d.buf[1], err
}

// change clears and sets bits of a register.
func (d *Driver) change(r register, clear, set byte) error {
	value, err := d.read(r)
	if err != nil {
		return err
	}
	return d.write(r, value&^clear|set)
}

func (d *Driver) setPage(r register) error {
	page := int16(r >> 8)
	if page == d.page {
		return nil
	}
	d.buf = [2]byte{0xff, byte(page)}
	if err := d.Bus.Transfer(addressHDMI, d.buf[:], nil, nil); err != nil {
		return err
	}
	d.page = page
	return nil
}
