// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpconn

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/mcpclient"
)

// countingConnections counts the lookups and answers with one connection.
type countingConnections struct {
	n    int
	conn Connection
}

func (c *countingConnections) Connection(context.Context, Key) (Connection, error) {
	c.n++
	return c.conn, nil
}

// Two keys that differ only in the revision are two connections: a call made under one revision never reaches the
// connection of another.
func TestKeysThatDifferOnlyInTheRevisionAreDifferent(t *testing.T) {
	w := newWorld(t)
	other := key
	other.EffectiveRevision = "sha256:" + strings.Repeat("b", 64)
	if other == key {
		t.Fatal("the keys are equal")
	}
	_, err := echo(context.Background(), runner(w.connections, loopback(t)), other)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("a call under another revision: %v, want ErrNotFound", err)
	}
	if n := w.count("echo"); n != 0 {
		t.Fatalf("the server was called %d times, want never", n)
	}
}

// Every part of a key is required. A key with a part missing is refused before any lookup: nothing is read and
// nothing is sent.
func TestAKeyWithAPartMissingIsRefusedBeforeAnyLookup(t *testing.T) {
	w := newWorld(t)
	for name, clear := range map[string]func(*Key){
		"account":     func(k *Key) { k.AccountID = "" },
		"agent":       func(k *Key) { k.AgentID = "" },
		"environment": func(k *Key) { k.Environment = "" },
		"release":     func(k *Key) { k.ReleaseDigest = "" },
		"server":      func(k *Key) { k.ServerID = "" },
		"revision":    func(k *Key) { k.EffectiveRevision = "" },
	} {
		t.Run(name, func(t *testing.T) {
			k := key
			clear(&k)
			lookups := &countingConnections{conn: w.connections[key]}
			_, err := echo(context.Background(), runner(lookups, loopback(t)), k)
			if !errors.Is(err, ErrIncompleteKey) {
				t.Fatalf("err = %v, want ErrIncompleteKey", err)
			}
			if lookups.n != 0 {
				t.Errorf("%d lookups, want none", lookups.n)
			}
			if n := w.count("echo"); n != 0 {
				t.Errorf("the server was called %d times, want never", n)
			}
		})
	}
}

// The complete key reaches the lookup and the server.
func TestACompleteKeyIsLookedUpOnce(t *testing.T) {
	w := newWorld(t)
	lookups := &countingConnections{conn: Connection{URL: w.server.URL + "/mcp", Transport: mcpclient.TransportStreamableHTTP}}
	if _, err := echo(context.Background(), runner(lookups, loopback(t)), key); err != nil {
		t.Fatal(err)
	}
	if lookups.n != 1 || w.count("echo") != 1 {
		t.Fatalf("lookups %d, calls %d; want 1 and 1", lookups.n, w.count("echo"))
	}
}
