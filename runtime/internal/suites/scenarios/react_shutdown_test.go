//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// A shutdown right after a decision was committed gives the claim back: the restarted engine goes
// on at once and does not wait for the lease of the one that stopped.
func TestAReactRunStoppedByShutdownIsClaimedWithoutWaitingForTheLease(t *testing.T) {
	w := newWorld(t)
	w.agents = &fakeAgents{agent: reactAgent()}
	sm := answering(capitalAnswer)
	long := func(c *engine.Config) { c.Lease = 10 * time.Minute }

	ctx, shutdown := context.WithCancel(w.ctx)
	defer shutdown()
	var once sync.Once
	first := w.reactEngine("engine-1", engine.Hooks{AfterIntent: func(string) error {
		once.Do(shutdown)
		return nil
	}}, sm, long)
	runID, convID := w.submitReact("What is the capital of France?")
	ended := make(chan error, 1)
	go func() { ended <- first.Run(ctx) }()
	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("the first engine ended with %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the first engine did not stop")
	}

	w.start(w.reactEngine("engine-2", engine.Hooks{}, sm, long))
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	if n := w.messagesWith(convID, capitalAnswer); n != 1 {
		t.Errorf("the answer was posted %d times, want once", n)
	}
}
