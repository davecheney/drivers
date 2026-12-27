//go:build bcm2835 || bcm2836 || bcm2837

package usbhost

import (
	"device/bcm"
	"errors"
	"runtime/volatile"
	"time"
	"unsafe"

	"tinygo.org/x/drivers/dma"
)

// DWC2 is the Synopsys DesignWare Hi-Speed USB 2.0 controller.
// It uses one channel, DMA and no interrupts, as drivers/usb/host/dwc2.c in U-Boot.
type DWC2 struct {
	regs *dwc2Registers
	buf  *dma.Buffer
}

// NewDWC2 returns the USB controller of the chip. U-Boot turns on its power.
func NewDWC2() *DWC2 {
	return &DWC2{regs: (*dwc2Registers)(unsafe.Pointer(uintptr(bcm.PeripheralBase + 0x980000)))}
}

type dwc2Registers struct {
	_         [2]uint32
	GAHBCFG   volatile.Register32 // 0x008
	GUSBCFG   volatile.Register32 // 0x00c
	GRSTCTL   volatile.Register32 // 0x010
	_         [4]uint32
	GRXFSIZ   volatile.Register32 // 0x024
	GNPTXFSIZ volatile.Register32 // 0x028
	_         [(0x100 - 0x02c) / 4]uint32
	HPTXFSIZ  volatile.Register32 // 0x100
	_         [(0x400 - 0x104) / 4]uint32
	HCFG      volatile.Register32 // 0x400
	_         uint32
	HFNUM     volatile.Register32 // 0x408
	_         [(0x440 - 0x40c) / 4]uint32
	HPRT      volatile.Register32 // 0x440
	_         [(0x500 - 0x444) / 4]uint32
	HCCHAR    volatile.Register32 // 0x500, channel 0
	HCSPLT    volatile.Register32 // 0x504
	HCINT     volatile.Register32 // 0x508
	_         uint32
	HCTSIZ    volatile.Register32 // 0x510
	HCDMA     volatile.Register32 // 0x514
	_         [(0xe00 - 0x518) / 4]uint32
	PCGCCTL   volatile.Register32 // 0xe00
}

// The register bits are from drivers/usb/common/dwc2_core.h in U-Boot.
const (
	ahbDMA       = 1 << 5
	ahbWaitWrite = 1 << 4 // BCM283x only, dwc2_set_bcm_params in Linux

	usbPHYWidth16 = 1 << 3
	usbULPI       = 1 << 4
	usbForceHost  = 1 << 29

	resetCore    = 1 << 0
	resetRxFIFO  = 1 << 4
	resetTxFIFO  = 1 << 5
	resetAllTx   = 0x10 << 6
	resetAHBIdle = 1 << 31

	portConnected  = 1 << 0
	portIsEnabled  = 1 << 2
	portResetting  = 1 << 8
	portPowered    = 1 << 12
	portWriteClear = 1<<1 | 1<<2 | 1<<3 | 1<<5 // the port also disables if a program writes 1 to bit 2
	portSpeedPos   = 17
)

var (
	errController = errors.New("usb: controller does not respond")
	errPort       = errors.New("usb: port did not reset")
)

// Start implements Controller.
func (c *DWC2) Start() error {
	if c.buf == nil {
		c.buf = dma.NewBuffer(dwc2Buffer)
	}
	r := c.regs
	r.GAHBCFG.Set(0)
	if err := c.resetCore(); err != nil {
		return err
	}
	// The PHY has an 8-bit UTMI interface. The controller needs a reset after this selection.
	r.GUSBCFG.ClearBits(usbPHYWidth16 | usbULPI)
	if err := c.resetCore(); err != nil {
		return err
	}
	r.GUSBCFG.SetBits(usbForceHost)
	time.Sleep(50 * time.Millisecond)

	r.PCGCCTL.Set(0)
	r.HCFG.ClearBits(3) // 30 or 60 MHz PHY clock
	// The sizes are in words, and each FIFO starts at the end of the previous one.
	const rx, tx, periodic = 532, 256, 512
	r.GRXFSIZ.Set(rx)
	r.GNPTXFSIZ.Set(tx<<16 | rx)
	r.HPTXFSIZ.Set(periodic<<16 | (rx + tx))
	r.GRSTCTL.Set(resetAllTx | resetTxFIFO)
	if !wait(&r.GRSTCTL, resetTxFIFO, 0) {
		return errController
	}
	r.GRSTCTL.Set(resetRxFIFO)
	if !wait(&r.GRSTCTL, resetRxFIFO, 0) {
		return errController
	}
	r.GAHBCFG.Set(ahbDMA | ahbWaitWrite)
	r.HPRT.Set(r.HPRT.Get()&^portWriteClear | portPowered)
	return nil
}

func (c *DWC2) resetCore() error {
	r := c.regs
	if !wait(&r.GRSTCTL, resetAHBIdle, resetAHBIdle) {
		return errController
	}
	r.GRSTCTL.Set(resetCore)
	if !wait(&r.GRSTCTL, resetCore, 0) {
		return errController
	}
	return nil
}

// wait waits up to 100 ms for a value of the bits in mask.
func wait(r *volatile.Register32, mask, value uint32) bool {
	for start := time.Now(); r.Get()&mask != value; {
		if time.Since(start) > 100*time.Millisecond {
			return false
		}
	}
	return true
}

// Port implements Controller.
func (c *DWC2) Port() PortStatus {
	v := c.regs.HPRT.Get()
	return PortStatus{
		Connected: v&portConnected != 0,
		Enabled:   v&portIsEnabled != 0,
		Speed:     Speed(v >> portSpeedPos & 3),
	}
}

// ResetPort implements Controller.
func (c *DWC2) ResetPort() error {
	r := &c.regs.HPRT
	r.Set(r.Get()&^portWriteClear | portResetting)
	time.Sleep(50 * time.Millisecond) // USB 2.0 7.1.7.5
	r.Set(r.Get() &^ (portWriteClear | portResetting))
	if !wait(r, portIsEnabled, portIsEnabled) {
		return errPort
	}
	return nil
}

// Control implements Controller.
func (c *DWC2) Control(d *Device, s Setup, data []byte) (int, error) {
	n := len(data)
	setup := [8]byte{s.RequestType, s.Request, byte(s.Value), byte(s.Value >> 8), byte(s.Index), byte(s.Index >> 8), byte(n), byte(n >> 8)}
	ep := Endpoint{Device: d, MaxPacket: d.MaxPacket0}
	pid := uint32(pidSetup)
	if _, err := c.transfer(&ep, &pid, setup[:]); err != nil {
		return 0, err
	}
	in := s.RequestType&0x80 != 0
	n = 0
	if len(data) > 0 {
		ep.In, pid = in, pidData1
		var err error
		if n, err = c.transfer(&ep, &pid, data); err != nil {
			return n, err
		}
	}
	// The status has the opposite direction of the data.
	ep.In, pid = !in || len(data) == 0, pidData1
	_, err := c.transfer(&ep, &pid, nil)
	return n, err
}

// Transfer implements Controller.
func (c *DWC2) Transfer(ep *Endpoint, data []byte) (int, error) {
	pid := uint32(pidData0)
	if ep.Toggle != 0 {
		pid = pidData1
	}
	n, err := c.transfer(ep, &pid, data)
	ep.Toggle = uint8(pid / pidData1)
	return n, err
}

func (c *DWC2) transfer(ep *Endpoint, pid *uint32, data []byte) (int, error) {
	var hub *Device
	var port uint8
	if c.Port().Speed == High {
		hub, port = ep.Device.translator()
	}
	n, err := transfer(c, ep, pid, data, hub, port)
	if hub != nil && ep.Type != Interrupt && (err == ErrBus || err == ErrTimeout) {
		c.clearTranslator(hub, ep)
	}
	return n, err
}

// clearTranslator makes the hub ready for other devices after an error, USB 2.0 11.24.2.3.
func (c *DWC2) clearTranslator(hub *Device, ep *Endpoint) {
	const clearBuffer = 8
	value := uint16(ep.Number) | uint16(ep.Device.Address)<<4 | uint16(ep.Type)<<11
	for _, in := range [...]bool{false, true} {
		// A control endpoint has both directions.
		if ep.Type != Control && ep.In != in {
			continue
		}
		if in {
			value |= 1 << 15
		}
		// The hub has one translator for all ports, and its number is 1.
		c.Control(hub, Setup{RequestType: toPort, Request: clearBuffer, Value: value, Index: 1}, nil)
	}
}

func (c *DWC2) frame() uint32 { return c.regs.HFNUM.Get() & frameMask }

func (c *DWC2) read(p []byte) {
	c.buf.Invalidate(len(p))
	copy(p, c.buf.Bytes())
}

func (c *DWC2) execute(o operation, end time.Time) (flags, left uint32) {
	r := c.regs
	if o.channel&channelIn != 0 {
		c.buf.Invalidate(o.size)
	} else {
		c.buf.Flush(copy(c.buf.Bytes(), o.data))
	}
	r.HCSPLT.Set(o.split)
	r.HCINT.Set(intAll)
	r.HCTSIZ.Set(uint32(o.size) | uint32(o.packets)<<sizePacketsPos | o.pid<<sizePIDPos)
	r.HCDMA.Set(c.buf.Address())
	r.HCCHAR.Set(o.channel | channelEnable)
	for !r.HCINT.HasBits(intHalted) {
		if time.Now().After(end) {
			// The controller repeats a transaction while the device has no data.
			r.HCCHAR.Set(o.channel | channelEnable | channelDisable)
			wait(&r.HCINT, intHalted, intHalted)
			flags = intTimeout
			break
		}
	}
	return flags | r.HCINT.Get(), r.HCTSIZ.Get()
}
