//go:build imslab && linux

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// capture records the UDP datagrams to one port that reach this container, also when no process listens there.
type capture struct {
	socket   int
	port     string
	stopping chan struct{}
	ended    chan struct{}
	found    []datagram
	failure  error
}

// startCapture needs the right to see all packets (CAP_NET_RAW, see deploy/ims-lab/compose.yaml).
func startCapture(port string) (*capture, error) {
	ipv4 := binary.NativeEndian.Uint16([]byte{0x08, 0x00}) // ETH_P_IP in the order of the network
	// With SOCK_DGRAM a packet starts at its IP header.
	socket, err := unix.Socket(unix.AF_PACKET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, int(ipv4))
	if err != nil {
		return nil, problem(proofMissing, "open the capture: %v", err)
	}
	if err := unix.SetsockoptTimeval(socket, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Usec: 200_000}); err != nil {
		_ = unix.Close(socket)
		return nil, problem(proofMissing, "set the time limit of the capture: %v", err)
	}
	c := &capture{socket: socket, port: port, stopping: make(chan struct{}), ended: make(chan struct{})}
	go c.read()
	return c, nil
}

func (c *capture) read() {
	defer close(c.ended)
	packet := make([]byte, 65535)
	for {
		select {
		case <-c.stopping:
			return
		default:
		}
		length, _, err := unix.Recvfrom(c.socket, packet, 0)
		switch {
		case errors.Is(err, unix.EAGAIN), errors.Is(err, unix.EINTR): // no packet within the time limit
			continue
		case err != nil:
			c.failure = problem(proofMissing, "the capture failed: %v", err)
			return
		}
		if d, ok := readDatagram(packet[:length], c.port); ok {
			c.found = append(c.found, d)
		}
	}
}

// stop returns the datagrams and keeps them in the file.
func (c *capture) stop(file string) ([]datagram, error) {
	close(c.stopping)
	<-c.ended
	_ = unix.Close(c.socket)
	var text strings.Builder
	for _, d := range c.found {
		text.WriteString(d.String())
	}
	if err := os.WriteFile(file, []byte(text.String()), 0o644); err != nil {
		return c.found, errors.Join(c.failure, fmt.Errorf("keep the capture: %w", err))
	}
	return c.found, c.failure
}

// dialWithCapture places a call while nobody answers on the address of our server. The counters cannot be read then. The error
// is that of the call. An error of the capture is in the call, and coreAsked returns it.
func (c caseRun) dialWithCapture(caller, callee string, phones scenario) (call, error) {
	// The capture starts before the call. The core asks only once, and that packet would be lost.
	asked, err := startCapture(serverPort)
	if err != nil {
		return call{}, err
	}
	placed, failure := live.placeCall(c.ctx, c.id, live.subscribers[caller], live.subscribers[callee], phones)
	placed.captured, placed.captureFailure = asked.stop(live.file(c.id + "-capture.txt"))
	return placed, failure
}
