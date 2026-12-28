package cyw43

import (
	"encoding/binary"
	"errors"
	"time"

	"tinygo.org/x/drivers/internal/ascii"
	"tinygo.org/x/drivers/sdhcd"
)

var (
	errFrame   = errors.New("cyw43: incorrect frame from the chip")
	errHalted  = errors.New("cyw43: firmware stopped")
	errBusy    = errors.New("cyw43: chip has no space for a frame")
	errNoReply = errors.New("cyw43: chip does not reply")
)

// Each frame has a header, brcmf_sdio_hdparse in Linux: a length, its complement, a sequence number,
// a channel, a length that we do not use, the position of the data, the flow control and the credit.
const (
	frameHeader = 12
	firstRead   = 64 // the header, and possibly all of the frame
	bufferSize  = 2048

	channelControl = 0
	channelEvent   = 1
	channelData    = 2
	channelNone    = 0xff // there is no frame

	maxCredit = 0x40
)

// The header of a request and its reply, struct brcmf_proto_bcdc_dcmd in Linux.
const (
	requestHeader = 16
	requestError  = 1 << 0
	requestSet    = 1 << 1
	requestID     = 16

	requestTimeout = 2 * time.Second
	creditTimeout  = 100 * time.Millisecond
)

// next receives one frame and returns its channel and its data, which are in rx.
// It does not wait. It processes an event itself.
func (d *Driver) next() (channel uint8, data []byte, err error) {
	b := &d.bus
	if !d.pending {
		status := b.read32(hostStatus) & statusAll
		if status == 0 {
			return channelNone, nil, b.result()
		}
		d.pending = true // also if there is an error, because the status is then possibly 0
		b.write32(hostStatus, status)
		if status&statusMessage != 0 {
			message := b.read32(chipMailbox)
			b.write32(hostReply, replyReceived)
			if b.err == nil && message&mailboxHalted != 0 {
				d.joined = false
				return channelNone, nil, errHalted
			}
		}
		if err := b.result(); err != nil {
			return channelNone, nil, err
		}
	}

	b.readFrame(d.rx[:firstRead])
	size := binary.LittleEndian.Uint16(d.rx[0:])
	check := binary.LittleEndian.Uint16(d.rx[2:])
	if b.err == nil && size == 0 && check == 0 {
		d.pending = false
		return channelNone, nil, nil
	}
	start := uint16(d.rx[7])
	if b.err == nil && (size != ^check || size > bufferSize || start < frameHeader || start > size) {
		b.err = errFrame
	}
	if b.err == nil && size > firstRead {
		b.readFrame(d.rx[firstRead : (int(size)+3)&^3])
	}
	if err := b.result(); err != nil {
		b.stopFrame(frameEndRead, framesRead)
		return channelNone, nil, err
	}

	d.flow, d.credit = d.rx[8], d.rx[9]
	if d.credit-d.sequence > maxCredit {
		d.credit = d.sequence + 2 // as in Linux
	}
	channel, data = d.rx[5]&0xf, d.rx[start:size]
	if channel == channelEvent {
		d.event(packet(data))
	}
	return channel, data, nil
}

// transmit sends a frame of tx, which has its data after the header.
func (d *Driver) transmit(channel uint8, size int) error {
	binary.LittleEndian.PutUint16(d.tx[0:], uint16(size))
	binary.LittleEndian.PutUint16(d.tx[2:], ^uint16(size))
	copy(d.tx[4:], []byte{d.sequence, channel, 0, frameHeader, 0, 0, 0, 0})
	end := (size + 3) &^ 3
	clear(d.tx[size:end])
	d.bus.writeFrame(d.tx[:end])
	if err := d.bus.result(); err != nil {
		d.bus.stopFrame(frameEndWrite, framesWritten)
		return err
	}
	d.sequence++
	return nil
}

// waitCredit waits until the chip has space for a frame. The frames that it receives are lost.
func (d *Driver) waitCredit(priorities uint8) error {
	for end := time.Now().Add(creditTimeout); d.sequence == d.credit || d.flow&priorities != 0; {
		channel, _, err := d.next()
		if err != nil {
			return err
		}
		if time.Now().After(end) {
			return errBusy
		}
		if channel == channelNone {
			time.Sleep(100 * time.Microsecond)
		}
	}
	return nil
}

// do sends a request to the firmware and returns its reply, which is in rx. The name is only for an error.
func (d *Driver) do(name string, command, flags uint32, data []byte) ([]byte, error) {
	if err := d.waitCredit(0); err != nil {
		return nil, err
	}
	d.request++
	h := d.tx[frameHeader:]
	binary.LittleEndian.PutUint32(h[0:], command)
	binary.LittleEndian.PutUint32(h[4:], uint32(len(data)))
	binary.LittleEndian.PutUint32(h[8:], uint32(d.request)<<requestID|flags)
	binary.LittleEndian.PutUint32(h[12:], 0)
	size := frameHeader + requestHeader + copy(h[requestHeader:], data)
	if err := d.transmit(channelControl, size); err != nil {
		return nil, err
	}
	for end := time.Now().Add(requestTimeout); ; {
		channel, reply, err := d.next()
		if err != nil {
			return nil, err
		}
		if channel == channelControl && len(reply) >= requestHeader {
			flags := binary.LittleEndian.Uint32(reply[8:])
			if uint16(flags>>requestID) != d.request {
				continue
			}
			if flags&requestError != 0 {
				status := int32(binary.LittleEndian.Uint32(reply[12:]))
				return nil, errors.New("cyw43: chip refuses " + name + ", status " + ascii.Itoa(int(status)))
			}
			return reply[requestHeader:], nil
		}
		if time.Now().After(end) {
			return nil, errNoReply
		}
		if channel == channelNone {
			time.Sleep(100 * time.Microsecond)
		}
	}
}

// packet removes the header of an event or a network frame, struct brcmf_proto_bcdc_header in Linux.
func packet(data []byte) []byte {
	if len(data) < packetHeader {
		return nil
	}
	return data[min(len(data), packetHeader+4*int(data[3])):]
}

const (
	packetHeader  = 4
	packetVersion = 2 << 4
)

// readFrame reads a part of a frame from the queue of function 2.
func (b *backplane) readFrame(data []byte) {
	at := b.selectWindow(chipID)
	if b.err == nil {
		b.err = sdhcd.ReadPort(b.device, frames, at, data)
	}
}

func (b *backplane) writeFrame(data []byte) {
	at := b.selectWindow(chipID)
	if b.err == nil {
		b.err = sdhcd.Write(b.device, frames, at, data)
	}
}

// stopFrame removes a damaged frame from a queue, brcmf_sdio_rxfail in Linux.
func (b *backplane) stopFrame(end uint8, count uint32) {
	b.err = sdhcd.WriteByte(b.device, 0, abortFunction, frames)
	b.writeByte(frameControl, end)
	for range 1000 {
		if b.readByte(count) == 0 && b.readByte(count+1) == 0 {
			break
		}
	}
	b.err = nil // the caller has an error already
}

const abortFunction = 0x06 // SDIO Simplified Specification 3.00 section 6.9
