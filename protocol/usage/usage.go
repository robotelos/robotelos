// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package usage carries the origin of a model call through a context, so that the seam that makes the
// call can record who and what it was for (ADR 0041). The origin holds identifiers, never content.
// It knows nothing of storage or of the meter.
package usage

import (
	"context"
	"strconv"
	"sync/atomic"
)

// The traffic classes. A call has the class of the run that caused it; the class is set where the
// run starts, never guessed later.
const (
	ClassLive           = "live"
	ClassControlPlane   = "control_plane"
	ClassEvaluation     = "evaluation"
	ClassTestPlayground = "test_playground"
	ClassTestAutomation = "test_automation"
	ClassTestWorkflow   = "test_workflow"
)

// Origin says where the model calls of one attempt of a turn come from. Make one per attempt: it
// numbers the calls of the attempt.
type Origin struct {
	AccountID      string
	ConversationID string
	TurnID         string
	// Attempt is how many times the turn was claimed, this claim included. A re-executed turn is a
	// new billed call, so it has other keys.
	Attempt int
	AgentID string
	// MemberID is the user who drove the call, when the run knows one.
	MemberID     string
	TrafficClass string

	calls atomic.Int64
}

// SourceKey returns the key of the next call of this origin: turn, attempt and the ordinal of the
// call in the attempt, so the same call written again keeps its key and a new call gets a new one.
func (o *Origin) SourceKey() string {
	n := o.calls.Add(1)
	return o.TurnID + "/" + strconv.Itoa(o.Attempt) + "/" + strconv.FormatInt(n, 10)
}

type originKey struct{}

// WithOrigin returns a context that carries the origin.
func WithOrigin(ctx context.Context, o *Origin) context.Context {
	return context.WithValue(ctx, originKey{}, o)
}

// From returns the origin of the context, or false when the call has none.
func From(ctx context.Context) (*Origin, bool) {
	o, ok := ctx.Value(originKey{}).(*Origin)
	return o, ok && o != nil
}
