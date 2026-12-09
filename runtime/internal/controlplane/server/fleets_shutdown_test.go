// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
)

// idleWatch is a FleetWatch that, like the real one, holds the stream open until its context ends.
type idleWatch struct {
	fleetv1.UnimplementedFleetWatchServer
	opened chan struct{}
}

func (w *idleWatch) Watch(_ *fleetv1.WatchRequest, stream grpc.ServerStreamingServer[fleetv1.WatchEvent]) error {
	close(w.opened)
	<-stream.Context().Done()
	return stream.Context().Err()
}

func TestShutdownIsBoundedWhileAFleetWatchStreamIsOpen(t *testing.T) {
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	watch := &idleWatch{opened: make(chan struct{})}
	fleetv1.RegisterFleetWatchServer(server, watch)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	stream, err := fleetv1.NewFleetWatchClient(conn).Watch(context.Background(), &fleetv1.WatchRequest{})
	if err != nil {
		t.Fatalf("open the watch stream: %v", err)
	}
	select {
	case <-watch.opened:
	case <-time.After(5 * time.Second):
		t.Fatal("the watch stream never opened on the server")
	}

	const bound = 200 * time.Millisecond
	done := make(chan struct{})
	start := time.Now()
	go func() { stopFleetServers(server, nil, bound); close(done) }()
	select {
	case <-done:
	case <-time.After(bound + 3*time.Second):
		t.Fatal("shutdown did not return: an open watch stream blocks the drain")
	}
	if took := time.Since(start); took < bound {
		t.Fatalf("shutdown returned after %v, before the drain bound %v: open streams were not given time", took, bound)
	}
	if _, err := stream.Recv(); err == nil {
		t.Fatal("the watch stream got an event after shutdown, want an error")
	}
}
