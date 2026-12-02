// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package lktest starts a real LiveKit server in a container for the tests that need one
// (testcontainers-go). Participants can join it from the host: the server offers the host's
// loopback address on its listen ports, which the container maps one to one.
package lktest

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// Image is the server's version, the one of the V0 spike (docs/architecture/voice-e2e-plan.md).
const Image = "livekit/livekit-server:v1.8.4"

// Dev credentials of the server.
const (
	Key    = "devkey"
	Secret = "secret"
)

// Start runs the server and returns its HTTP URL; it skips the test when no container engine is
// available. The container stops with the test.
func Start(t *testing.T) string {
	t.Helper()

	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()

	var c testcontainers.Container
	var err error
	for range 3 {
		c, err = testcontainers.GenericContainer(ctx, roomRequest(ctx, t))
		if err == nil {
			break
		}
		if cleanupErr := testcontainers.TerminateContainer(c); cleanupErr != nil {
			t.Fatalf("clean up failed LiveKit container: %v (startup: %v)", cleanupErr, err)
		}
		// Docker cannot reserve the ports while they are open in this process.
		// Retry with new ports if another process claimed one after release.
		message := strings.ToLower(err.Error())
		if !strings.Contains(message, "port is already allocated") &&
			!strings.Contains(message, "address already in use") &&
			!strings.Contains(message, "ports are not available") {
			break
		}
	}
	if err != nil {
		t.Fatalf("start LiveKit server: %v", err)
	}
	testcontainers.CleanupContainer(t, c)
	host, err := c.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	port, err := c.MappedPort(ctx, "7880/tcp")
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("http://%s:%s", host, port.Port())
}

func roomRequest(ctx context.Context, t *testing.T) testcontainers.GenericContainerRequest {
	t.Helper()
	var listen net.ListenConfig
	tcp, err := listen.Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	udp, err := listen.ListenPacket(ctx, "udp4", "127.0.0.1:0")
	if err != nil {
		_ = tcp.Close()
		t.Fatal(err)
	}
	tcpPort := strconv.Itoa(tcp.Addr().(*net.TCPAddr).Port)
	udpPort := strconv.Itoa(udp.LocalAddr().(*net.UDPAddr).Port)
	_ = tcp.Close()
	_ = udp.Close()

	// The server advertises its listen ports as ICE candidates, so the
	// container and host ports must match.
	tcpBinding, udpBinding := tcpPort+"/tcp", udpPort+"/udp"
	config := fmt.Sprintf("port: 7880\nkeys:\n  devkey: secret\nrtc:\n  tcp_port: %s\n  udp_port: %s\n  use_external_ip: false\n  node_ip: 127.0.0.1\n", tcpPort, udpPort)
	return testcontainers.GenericContainerRequest{
		Image:        Image,
		Env:          map[string]string{"LIVEKIT_CONFIG": config},
		ExposedPorts: []string{"7880/tcp", tcpBinding, udpBinding},
		HostConfigModifier: func(hc *container.HostConfig) {
			lo := netip.MustParseAddr("127.0.0.1")
			hc.PortBindings = network.PortMap{
				network.MustParsePort(tcpBinding): {{HostIP: lo, HostPort: tcpPort}},
				network.MustParsePort(udpBinding): {{HostIP: lo, HostPort: udpPort}},
			}
		},
		WaitingFor: wait.ForHTTP("/").WithPort("7880/tcp").WithStartupTimeout(2 * time.Minute),
		Started:    true,
	}
}
