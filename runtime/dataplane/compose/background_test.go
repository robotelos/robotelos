// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package compose

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// The background loops of a Built stop, and are waited for, when the engine returns: the caller
// closes the databases they use right after RunAll, and the error is the engine's.
func TestRunWithStopsAndWaitsForTheLoopsWhenTheMainReturns(t *testing.T) {
	var running, finished atomic.Int32
	loop := func(ctx context.Context) error {
		running.Add(1)
		<-ctx.Done()
		time.Sleep(50 * time.Millisecond) // a pass that is finishing
		finished.Add(1)
		return ctx.Err()
	}
	boom := errors.New("engine failed")
	started := make(chan struct{})
	main := func(context.Context) error {
		for running.Load() < 2 {
			time.Sleep(time.Millisecond)
		}
		close(started)
		return boom
	}
	if err := runWith(context.Background(), main, []func(context.Context) error{loop, loop}); !errors.Is(err, boom) {
		t.Fatalf("error %v, want the engine's", err)
	}
	<-started
	if finished.Load() != 2 {
		t.Fatalf("%d loops finished when RunAll returned, want 2", finished.Load())
	}
}
