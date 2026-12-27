package main

import (
	"bytes"
	"time"

	"github.com/soypat/lneto/tcp"
	"github.com/soypat/lneto/x/xnet"

	"tinygo.org/x/drivers/internal/ascii"
)

const (
	dhcpTimeout    = 5 * time.Second
	requestTimeout = 5 * time.Second
)

// server gets an address with DHCP, answers ping, and has one web page.
// It works from one loop, because the BCM2835 has no goroutines.
type server struct {
	stack xnet.StackAsync
	conn  tcp.Conn

	started time.Time
	leased  bool
	retry   time.Time // of DHCP

	request  []byte
	open     bool
	deadline time.Time // of the connection
	count    int

	rx, tx  [1024]byte
	scratch [512]byte
}

func (s *server) start(mac [6]byte) error {
	s.started = time.Now()
	err := s.stack.Reset(xnet.StackConfig{
		Hostname:          "tinygo",
		HardwareAddress:   mac,
		RandSeed:          time.Now().UnixNano() ^ int64(mac[5])<<40 ^ int64(mac[4])<<48 | 1,
		MTU:               1500,
		ICMPQueueLimit:    24, // 64 bytes each, and the longest ping has 1472
		MaxActiveTCPPorts: 1,
		PassivePeers:      8, // the computers that can connect
	})
	if err != nil {
		return err
	}
	return s.conn.Configure(tcp.ConnConfig{
		RxBuf:             s.rx[:],
		TxBuf:             s.tx[:],
		TxPacketQueueSize: 4,
		RWBackoff:         func(uint) time.Duration { return time.Millisecond },
	})
}

// connect asks for an address. The loop calls it when the cable is connected.
func (s *server) connect() error {
	s.leased, s.retry = false, time.Now().Add(dhcpTimeout)
	println("asking for an address")
	return s.stack.StartDHCPv4Request([4]byte{})
}

// poll operates the server.
func (s *server) poll() error {
	if s.leased {
		return s.serve()
	}
	result, err := s.stack.ResultDHCP()
	if err != nil {
		if time.Now().After(s.retry) {
			return s.connect()
		}
		return nil
	}
	if err := s.stack.AssimilateDHCPResults(result); err != nil {
		return err
	}
	s.leased = true
	println("open http://" + address(result.AssignedAddr4))
	return s.stack.EnableICMP(true)
}

func address(ip [4]byte) string {
	var text []byte
	for i, b := range ip {
		if i > 0 {
			text = append(text, '.')
		}
		text = ascii.AppendUint(text, uint(b))
	}
	return string(text)
}

// serve operates the connection. There is only one at a time.
func (s *server) serve() error {
	state := s.conn.State()
	switch {
	case s.open && (state.IsClosed() || time.Now().After(s.deadline)):
		s.conn.Abort()
		s.open = false
	case !s.open && state.IsClosed():
		s.request = s.request[:0]
		return s.stack.ListenTCP4(&s.conn, 80)
	case !s.open && state != tcp.StateListen:
		s.open, s.deadline = true, time.Now().Add(requestTimeout)
	case s.conn.BufferedInput() > 0:
		n, err := s.conn.Read(s.scratch[:])
		if err != nil {
			return err
		}
		s.request = append(s.request, s.scratch[:n]...)
		if bytes.Contains(s.request, []byte("\r\n\r\n")) {
			s.request = s.request[:0]
			return s.respond()
		}
		if len(s.request) > 4096 {
			s.conn.Abort()
		}
	case state == tcp.StateCloseWait:
		return s.conn.Close()
	}
	return nil
}

func (s *server) respond() error {
	s.count++
	page := "HTTP/1.1 200 OK\r\nContent-Type: text/html\r\nConnection: close\r\n\r\n" +
		"<!doctype html><title>TinyGo</title><h1>Hello from TinyGo</h1>" +
		"<p>Request " + ascii.Itoa(s.count) + ", " + ascii.Itoa(int(time.Since(s.started)/time.Second)) + " seconds after the start.</p>\n"
	if _, err := s.conn.Write([]byte(page)); err != nil {
		return err
	}
	return s.conn.Close()
}
