package i2c

import (
	"time"

	"tinygo.org/x/drivers/internal/ascii"
)

// openDrain is a configured pin on a wire that other devices can pull low too.
type openDrain interface {
	// Set pulls the wire low or releases it.
	Set(low bool)

	// Get reports whether this pin or a device pulls the wire low.
	Get() (low bool)
}

// BitBang is a bus that software drives. It operates on any two pins.
type BitBang struct {
	sda, scl  openDrain
	frequency uint32
}

// NewBitBang returns a bus with a clock that is not faster than frequency.
func NewBitBang(sda, scl openDrain, frequency uint32) *BitBang {
	return &BitBang{sda: sda, scl: scl, frequency: frequency}
}

// Transfer implements Bus.
func (b *BitBang) Transfer(address uint8, prefix, w, r []byte) error {
	if err := check(address); err != nil {
		return err
	}
	if b.frequency == 0 {
		return errFrequency
	}
	if b.sda.Get() || b.scl.Get() {
		return errBus // a device pulls a wire low
	}
	err := b.transfer(address, prefix, w, r)
	if stop := b.stop(); err == nil {
		err = stop
	}
	return err
}

func (b *BitBang) transfer(address uint8, prefix, w, r []byte) error {
	if len(prefix)+len(w) > 0 || len(r) == 0 {
		if err := b.start(address << 1); err != nil {
			return err
		}
		for _, data := range [...][]byte{prefix, w} {
			for _, c := range data {
				if ack, err := b.write(c); err != nil {
					return err
				} else if !ack {
					return errNoAck
				}
			}
		}
	}
	if len(r) > 0 {
		if err := b.start(address<<1 | 1); err != nil {
			return err
		}
		for i := range r {
			c, err := b.read(i < len(r)-1)
			if err != nil {
				return err
			}
			r[i] = c
		}
	}
	return nil
}

// probe sends only an address on the wires of a controller that cannot do this.
func probe(sda, scl openDrain, frequency uint32, address uint8) error {
	time.Sleep(10 * time.Microsecond) // the pull-ups of a chip are slow
	b := BitBang{sda: sda, scl: scl, frequency: frequency}
	return b.Transfer(address, nil, nil, nil)
}

// start sends a start or a repeated start, and the address.
func (b *BitBang) start(address uint8) error {
	b.sda.Set(false)
	b.wait()
	if err := b.clockHigh(); err != nil {
		return err
	}
	b.sda.Set(true)
	b.wait()
	b.scl.Set(true)
	if ack, err := b.write(address); err != nil {
		return err
	} else if !ack {
		return ErrNoDevice
	}
	return nil
}

func (b *BitBang) stop() error {
	b.sda.Set(true)
	b.wait()
	err := b.clockHigh()
	b.sda.Set(false)
	b.wait()
	return err
}

func (b *BitBang) write(c byte) (ack bool, err error) {
	for i := 0; i < 8; i++ {
		if _, err := b.bit(c&0x80 == 0); err != nil {
			return false, err
		}
		c <<= 1
	}
	return b.bit(false)
}

func (b *BitBang) read(ack bool) (c byte, err error) {
	for i := 0; i < 8; i++ {
		low, err := b.bit(false)
		if err != nil {
			return 0, err
		}
		c <<= 1
		if !low {
			c |= 1
		}
	}
	_, err = b.bit(ack)
	return c, err
}

// bit sends one clock pulse, and returns whether SDA is low during the pulse.
func (b *BitBang) bit(low bool) (bool, error) {
	b.sda.Set(low)
	b.wait()
	if err := b.clockHigh(); err != nil {
		return false, err
	}
	low = b.sda.Get()
	b.scl.Set(true)
	return low, nil
}

// clockHigh releases SCL and waits, because a device can hold it low.
func (b *BitBang) clockHigh() error {
	b.scl.Set(false)
	for start := time.Now(); b.scl.Get(); {
		if time.Since(start) > 10*time.Millisecond {
			return errTimeout
		}
	}
	b.wait()
	return nil
}

// wait waits for half a clock period.
func (b *BitBang) wait() {
	half := time.Second / time.Duration(2*b.frequency)
	for start := time.Now(); time.Since(start) < half; {
	}
}

// String returns the pins and the maximum clock frequency.
func (b *BitBang) String() string {
	s := ""
	for _, wire := range [...]struct {
		name string
		pin  openDrain
	}{{"SDA ", b.sda}, {"SCL ", b.scl}} {
		if pin, ok := wire.pin.(interface{ String() string }); ok {
			s += wire.name + pin.String() + ", "
		}
	}
	return s + ascii.Itoa(int(b.frequency/1000)) + " kHz"
}
