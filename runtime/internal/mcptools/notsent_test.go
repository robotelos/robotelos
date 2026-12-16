// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcptools

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/mcpmock"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// withInput changes the tool input of a call before it is encoded.
func withInput(t *testing.T, tool, arguments string, change func(*steps.ToolInput)) json.RawMessage {
	t.Helper()
	in, err := steps.DecodeToolInput(input(t, tool, arguments))
	if err != nil {
		t.Fatal(err)
	}
	change(&in)
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// A call that fails before its tools/call is sent says so with engine.ErrNotSent, whatever the reason: an input
// that cannot be read, a key without a part, no connection, or a connection that cannot be opened.
func TestACallThatFailsBeforeItIsSentIsNotSent(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	noAccount := call(input(t, "echo", `{}`))
	noAccount.AccountID = ""
	for name, c := range map[string]engine.Call{
		"no account":    noAccount,
		"unreadable":    call(json.RawMessage(`{"tool":`)),
		"no revision":   call(withInput(t, "echo", `{}`, func(in *steps.ToolInput) { in.EffectiveRevision = "" })),
		"bad arguments": call(input(t, "echo", `[1]`)),
		"no connection": call(withInput(t, "echo", `{}`, func(in *steps.ToolInput) { in.Tool.ServerID = "other" })),
	} {
		if _, err := w.provider.Invoke(ctx, c); !errors.Is(err, engine.ErrNotSent) {
			t.Errorf("%s: error %v, want engine.ErrNotSent", name, err)
		}
	}
	if n := w.count("echo"); n != 0 {
		t.Fatalf("echo was called %d times, want 0", n)
	}

	// A server that cannot be reached: the session is never opened.
	server := httptest.NewServer(mcpmock.Handler())
	url := server.URL
	server.Close()
	p, err := NewProvider(newRunner(t, url), environment, obs.Providers{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Invoke(ctx, call(input(t, "echo", `{}`))); !errors.Is(err, engine.ErrNotSent) {
		t.Errorf("closed server: error %v, want engine.ErrNotSent", err)
	}
}

// The tool's timeout bounds the call. A call that runs out of time after its tools/call was sent is not
// ErrNotSent: the tool may have run, so the outcome is unknown, and it was sent once.
func TestTheToolTimeoutEndsACallWithAnUnknownOutcome(t *testing.T) {
	w := newWorld(t)
	raw := withInput(t, "slow", `{"milliseconds":3000}`, func(in *steps.ToolInput) { in.TimeoutMS = 200 })
	start := time.Now()
	_, err := w.provider.Invoke(context.Background(), call(raw))
	if err == nil || errors.Is(err, engine.ErrNotSent) {
		t.Fatalf("error %v, want an unknown outcome", err)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("the call took %v, want it ended by the tool's timeout of 200ms", took)
	}
	if n := w.count("slow"); n != 1 {
		t.Fatalf("slow was called %d times, want 1", n)
	}
}

// A result over the cap is a success whose stored output is a fixed marker: no part of the result is kept.
func TestAResultOverTheCapIsAMarker(t *testing.T) {
	w := newWorld(t)
	out, err := w.provider.Invoke(context.Background(), call(input(t, "big", `{"bytes":70000}`)))
	if err != nil {
		t.Fatal(err)
	}
	var got steps.ToolOutput
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if !got.Capped || !got.IsError || got.Text != resultTooLarge || strings.Contains(string(out), "xxxx") {
		t.Fatalf("output = %.200s", out)
	}
	// A result just under the cap is kept as it is.
	out, err = w.provider.Invoke(context.Background(), call(input(t, "big", `{"bytes":60000}`)))
	if err != nil || len(out) > MaxResultBytes || !strings.Contains(string(out), "xxxx") {
		t.Fatalf("output of %d bytes, %v", len(out), err)
	}
}
