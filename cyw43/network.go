package cyw43

import (
	"encoding/binary"
	"errors"
	"time"
)

var (
	errName      = errors.New("cyw43: name of the network is too long")
	errPassword  = errors.New("cyw43: password must have 8 to 63 characters")
	errNoLink    = errors.New("cyw43: no link")
	errLength    = errors.New("cyw43: incorrect frame length")
	errBuffer    = errors.New("cyw43: frame is longer than the buffer")
	errNoNetwork = errors.New("cyw43: no such network")
	errRefused   = errors.New("cyw43: network refuses the connection")
	errKey       = errors.New("cyw43: password is not correct")
	errJoin      = errors.New("cyw43: no connection in 10 seconds")
)

// MaxFrame is the length of the longest Ethernet frame.
const MaxFrame = 1514

// Requests, brcmfmac/fwil.h in Linux.
const (
	commandUp          = 2
	commandInfra       = 20
	commandAuth        = 22
	commandNetwork     = 26
	commandPowerSaving = 86
	commandSecurity    = 134
	commandKeyMethod   = 165
	commandGetVariable = 262
	commandSetVariable = 263
	commandPassword    = 268

	securityAES  = 4
	keyMethodPSK = 0x80 // WPA2
)

// The download of Channels, brcmfmac/common.c in Linux.
const (
	downloadChunk    = 1400
	downloadFirst    = 1 << 1
	downloadLast     = 1 << 2
	downloadVersion  = 1 << 12
	downloadChannels = 2
)

// Events, brcmfmac/fweh.h in Linux.
const (
	eventNetwork         = 0 // the end of commandNetwork
	eventDeauth          = 5
	eventDeauthenticated = 6
	eventDisassociated   = 12
	eventLink            = 16
	eventKey             = 46

	eventLinkUp    = 1 << 0
	statusSuccess  = 0
	statusNone     = 3 // there is no network with this name
	statusHasKey   = 6
	reasonRoaming  = 14
	eventHeader    = 24 // the Ethernet header and the header of the vendor
	eventMinLength = eventHeader + 16
	eventType      = 0x886c
)

var joinTimeout = 10 * time.Second // the tests change it

// setup configures the firmware and turns the radio on.
func (d *Driver) setup() error {
	d.pending, d.joined, d.keyed = false, false, false
	d.sequence, d.credit, d.flow = 0, 1, 0

	if err := d.setVariable("bus:txglom", 0); err != nil { // each transfer has one frame
		return err
	}
	if err := d.download(); err != nil {
		return err
	}
	mac, err := d.do("cur_etheraddr", commandGetVariable, 0, []byte("cur_etheraddr\x00"))
	if err != nil {
		return err
	}
	if copy(d.MAC[:], mac) < len(d.MAC) {
		return errFrame
	}
	events := append([]byte("event_msgs\x00"), make([]byte, 18)...)
	for _, e := range []int{eventNetwork, eventDeauth, eventDeauthenticated, eventDisassociated, eventLink, eventKey} {
		events[len("event_msgs\x00")+e/8] |= 1 << (e % 8)
	}
	if _, err := d.do("event_msgs", commandSetVariable, requestSet, events); err != nil {
		return err
	}
	if err := d.set("up", commandUp, 0); err != nil {
		return err
	}
	return d.set("power saving", commandPowerSaving, 0)
}

func (d *Driver) download() error {
	flags := uint16(downloadVersion | downloadFirst)
	for data := d.Channels; len(data) > 0; {
		n := min(len(data), downloadChunk)
		if n == len(data) {
			flags |= downloadLast
		}
		request := append([]byte("clmload\x00"), byte(flags), byte(flags>>8), downloadChannels, 0)
		request = binary.LittleEndian.AppendUint32(request, uint32(n))
		request = binary.LittleEndian.AppendUint32(request, 0) // no CRC
		if _, err := d.do("clmload", commandSetVariable, requestSet, append(request, data[:n]...)); err != nil {
			return err
		}
		data = data[n:]
		flags &^= downloadFirst
	}
	return nil
}

func (d *Driver) set(name string, command, value uint32) error {
	_, err := d.do(name, command, requestSet, binary.LittleEndian.AppendUint32(nil, value))
	return err
}

func (d *Driver) setVariable(name string, value uint32) error {
	_, err := d.do(name, commandSetVariable, requestSet, binary.LittleEndian.AppendUint32([]byte(name+"\x00"), value))
	return err
}

// Join connects to a network. It has WPA2, or no security if the password is empty.
// It waits for up to 10 seconds. After the network ends the connection, call it again.
func (d *Driver) Join(network, password string) error {
	if len(network) > 32 {
		return errName
	}
	security, method, supplicant := uint32(0), uint32(0), uint32(0)
	if password != "" {
		if len(password) < 8 || len(password) > 63 {
			return errPassword
		}
		security, method, supplicant = securityAES, keyMethodPSK, 1
	}
	if err := d.set("wsec", commandSecurity, security); err != nil {
		return err
	}
	if err := d.setVariable("sup_wpa", supplicant); err != nil { // the firmware does the exchange of the keys
		return err
	}
	if password != "" {
		var key [68]byte
		key[0] = byte(len(password))
		key[2] = 1 // this is not a key of 32 bytes
		copy(key[4:], password)
		time.Sleep(2 * time.Millisecond) // cyw43_ll_wifi_join in georgerobotics/cyw43-driver
		if _, err := d.do("password", commandPassword, requestSet, key[:]); err != nil {
			return err
		}
	}
	if err := d.set("infra", commandInfra, 1); err != nil {
		return err
	}
	if err := d.set("auth", commandAuth, 0); err != nil {
		return err
	}
	if err := d.set("wpa_auth", commandKeyMethod, method); err != nil {
		return err
	}

	d.joined, d.keyed, d.failed = false, password == "", nil
	var name [36]byte
	name[0] = byte(len(network))
	copy(name[4:], network)
	if _, err := d.do("network", commandNetwork, requestSet, name[:]); err != nil {
		return err
	}
	for end := time.Now().Add(joinTimeout); !d.Link(); {
		if d.failed != nil {
			return d.failed
		}
		if time.Now().After(end) {
			return errJoin
		}
		channel, _, err := d.next()
		if err != nil {
			return err
		}
		if channel == channelNone {
			time.Sleep(time.Millisecond)
		}
	}
	return nil
}

// event changes the state of the link, brcmf_is_linkup and brcmf_is_linkdown in Linux.
func (d *Driver) event(frame []byte) {
	if len(frame) < eventMinLength || binary.BigEndian.Uint16(frame[12:]) != eventType {
		return
	}
	message := frame[eventHeader:]
	flags := binary.BigEndian.Uint16(message[2:])
	status := binary.BigEndian.Uint32(message[8:])
	switch binary.BigEndian.Uint32(message[4:]) {
	case eventNetwork:
		switch d.joined = status == statusSuccess; status {
		case statusSuccess:
		case statusNone:
			d.failed = errNoNetwork
		default:
			d.failed = errRefused
		}
	case eventKey:
		if status == statusHasKey {
			d.keyed = true
		} else if binary.BigEndian.Uint32(message[12:]) != reasonRoaming {
			d.failed = errKey
		}
	case eventLink:
		if flags&eventLinkUp == 0 {
			d.joined = false
		}
	case eventDeauth, eventDeauthenticated, eventDisassociated:
		if d.joined && !d.keyed {
			d.failed = errKey
		}
		d.joined = false
	}
}

// Link reports whether there is a connection to the network. This changes only in Join, Send and Receive.
func (d *Driver) Link() bool { return d.joined && d.keyed }

// Send sends an Ethernet frame, from its destination address to the byte before its CRC. It returns an error
// if there is no link. If the chip has no space, it waits, and can lose frames that the chip received.
func (d *Driver) Send(frame []byte) error {
	if !d.Link() {
		return errNoLink
	}
	if len(frame) < 14 || len(frame) > MaxFrame {
		return errLength
	}
	if err := d.waitCredit(1); err != nil {
		return err
	}
	copy(d.tx[frameHeader:], []byte{packetVersion, 0, 0, 0})
	size := frameHeader + packetHeader + copy(d.tx[frameHeader+packetHeader:], frame)
	return d.transmit(channelData, size)
}

// Receive copies an Ethernet frame and returns its length. It does not wait, and returns 0 if there is no frame.
// The buffer needs space for MaxFrame bytes.
func (d *Driver) Receive(frame []byte) (int, error) {
	for {
		channel, data, err := d.next()
		if err != nil || channel == channelNone {
			return 0, err
		}
		if channel != channelData {
			continue
		}
		if data = packet(data); len(data) > len(frame) {
			return 0, errBuffer
		} else if len(data) > 0 {
			return copy(frame, data), nil
		}
	}
}
