//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// An answer that arrives after the engine's context ended is still recorded, and the claim is given back afterwards
// although the context has ended (issue #216: the in-flight pass and its claim release).
func TestAnAnswerAfterTheContextEndedIsRecordedAndTheClaimReleased(t *testing.T) {
	for _, p := range modelPaths {
		t.Run(p.name, func(t *testing.T) {
			r := newStaleRig(t)
			r.e.cfg.AnswerGrace, r.e.cfg.ReleaseTimeout = 2*time.Second, 2*time.Second
			r.seed("model", p.capability, "AUTHORIZED", 0)
			st, o := r.loadAsB()
			ctx, shutdown := context.WithCancel(r.ctx)
			defer shutdown()
			err := p.send(ctx, r.e, func(context.Context) error {
				shutdown()
				<-ctx.Done() // the answer arrives only after the context ended
				return nil
			}, &st, o)
			if err != nil {
				t.Fatalf("send returned %v", err)
			}
			if got := r.str(opState); got != "SUCCEEDED/1" {
				t.Errorf("the operation is %s, want SUCCEEDED/1", got)
			}
			r.e.release(ctx, st.ID, st.Epoch, st.FactSeq, false, 0)
			if got := r.str(`SELECT owner || '/' || (lease_until IS NULL) FROM robotelos_engine_runs WHERE run_id = $1`); got != "/true" {
				t.Errorf("owner/lease released = %q, want the claim given back", got)
			}
		})
	}
}

// The detached recording of an answer ends at the configured grace after the shutdown, not at a constant.
func TestTheAnswerRecordingIsCutAtTheConfiguredGrace(t *testing.T) {
	for _, p := range modelPaths {
		t.Run(p.name, func(t *testing.T) {
			r := newStaleRig(t)
			r.e.cfg.AnswerGrace = 150 * time.Millisecond
			r.seed("model", p.capability, "AUTHORIZED", 0)
			st, o := r.loadAsB()
			ctx, shutdown := context.WithCancel(r.ctx)
			defer shutdown()
			done := make(chan struct{})
			var start time.Time
			err := p.send(ctx, r.e, func(context.Context) error {
				tx, err := r.admin.BeginTx(r.ctx, nil)
				if err != nil {
					return fmt.Errorf("begin: %w", err)
				}
				if _, err := tx.ExecContext(r.ctx, `SELECT 1 FROM robotelos_engine_operations WHERE run_id = $1 FOR UPDATE`, r.runID); err != nil {
					return errors.Join(err, tx.Rollback())
				}
				start = time.Now()
				shutdown()
				go func() { defer close(done); time.Sleep(3 * time.Second); _ = tx.Rollback() }()
				return nil
			}, &st, o)
			elapsed := time.Since(start)
			<-done
			if err == nil {
				t.Fatal("send returned nil, want the recording cut by the grace")
			}
			if elapsed > 2*time.Second {
				t.Errorf("the recording ended after %s, want about the grace of 150ms", elapsed)
			}
			if got := r.str(opState); got == "SUCCEEDED/1" {
				t.Errorf("the operation is %s although the recording was cut", got)
			}
		})
	}
}
