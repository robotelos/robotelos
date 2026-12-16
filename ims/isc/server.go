// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package isc is the SIP side of the IMS Application Server (docs/architecture/design-ims-application-server.md). It
// takes a message from the IMS core, checks it, and hands it back to the same core server. It keeps nothing about
// a call: what it writes depends only on the message, the configuration and whether the server is stopping.
//
// It is the only package that imports sipgo (ADR 0051), and only its message package. No sipgo type is exported. sipgo
// parses a message; what is sent is the received text with our changes, and syntax.go checks that text.
package isc

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync/atomic"
)

const (
	maxPacket     = 65535
	maxReadErrors = 10
)

// Peer is one trusted server of the IMS core.
type Peer struct {
	// Name is the host the core server writes in its own Route entry.
	Name string
	// Addr is where we send to. Only its IP address is compared with the sender of a packet.
	Addr netip.AddrPort
}

// Config says who we are and whom we trust. The caller has validated it.
type Config struct {
	// Host is the name or IP address under which the core calls us.
	Host string
	// Listen is the address of the socket.
	Listen netip.AddrPort
	Peers  []Peer
}

// PacketConn is the part of *net.UDPConn the server uses.
type PacketConn interface {
	ReadFromUDPAddrPort(b []byte) (int, netip.AddrPort, error)
	WriteToUDPAddrPort(b []byte, addr netip.AddrPort) (int, error)
}

// Server reads and handles packets one after the other.
type Server struct {
	cfg      Config
	peers    map[netip.Addr]Peer
	conn     PacketConn
	observer Observer
	stopping atomic.Bool
}

// New returns a server on conn. The caller owns conn and ends Serve by closing it.
func New(cfg Config, conn PacketConn, observer Observer) *Server {
	s := &Server{cfg: cfg, peers: make(map[netip.Addr]Peer, len(cfg.Peers)), conn: conn, observer: observer}
	for _, p := range cfg.Peers {
		p.Addr = netip.AddrPortFrom(p.Addr.Addr().Unmap(), p.Addr.Port())
		s.peers[p.Addr.Addr()] = p
	}
	return s
}

// Drain makes the server answer status requests with 503 from now on. It keeps forwarding.
func (s *Server) Drain() { s.stopping.Store(true) }

// Serve reads and handles packets until conn is closed, then it returns nil. After maxReadErrors read errors in a row it
// returns the last one. It starts no goroutine.
func (s *Server) Serve() error {
	buf := make([]byte, maxPacket)
	failed := 0
	for {
		n, source, err := s.conn.ReadFromUDPAddrPort(buf)
		if errors.Is(err, net.ErrClosed) {
			return nil
		}
		if err != nil {
			s.observer.ReadError()
			failed++
			if failed == maxReadErrors {
				return fmt.Errorf("read the SIP socket, %d errors in a row: %w", failed, err)
			}
			continue
		}
		failed = 0
		out, to, event := s.handle(buf[:n], source.Addr())
		if len(out) > 0 {
			if _, err := s.conn.WriteToUDPAddrPort(out, to); err != nil {
				event.Result = SendFailed
			}
		}
		s.observer.Message(event)
	}
}
