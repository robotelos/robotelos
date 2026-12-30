// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/react"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// blockingAdmitter answers only when its context ends, and records the deadline it was given.
type blockingAdmitter struct {
	deadline time.Time
	hasLimit bool
	calls    int
}

func (b *blockingAdmitter) Admit(ctx context.Context, _, _, _ string, _ Origin) (Agent, error) {
	b.calls++
	b.deadline, b.hasLimit = ctx.Deadline()
	<-ctx.Done()
	return Agent{}, ctx.Err()
}

type noStepModel struct{}

func (noStepModel) Step(context.Context, StepRequest) (StepResult, error) { return StepResult{}, nil }

func shortAdmitTimeout(t *testing.T, d time.Duration) {
	t.Helper()
	old := admitTimeout
	admitTimeout = d
	t.Cleanup(func() { admitTimeout = old })
}

func TestTheAdmissionOfAReactRunIsBoundedAndATimeoutIsRetryable(t *testing.T) {
	shortAdmitTimeout(t, 30*time.Millisecond)
	b := &blockingAdmitter{}
	e := &Engine{cfg: Config{Agents: b, StepModel: noStepModel{}}}
	st := &runState{ID: "r1", Account: "acct", Conversation: "conv", Request: Request{AgentID: "agent"}}
	start := time.Now()
	worked, err := e.stepRun(context.Background(), st)
	if worked || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("stepRun = %v, %v, want no progress and the deadline", worked, err)
	}
	if errors.Is(err, ErrRefused) {
		t.Fatalf("a timeout of the admission is a refusal: %v", err)
	}
	if !b.hasLimit || time.Since(start) > 5*time.Second {
		t.Fatalf("the admission had no deadline (limit %v) or took %s", b.hasLimit, time.Since(start))
	}
}

func TestTheDefaultOfTheAdmissionDeadlineIsFiveSeconds(t *testing.T) {
	if DefaultAdmitTimeout != 5*time.Second || admitTimeout != DefaultAdmitTimeout {
		t.Fatalf("default %s, in use %s, want 5s", DefaultAdmitTimeout, admitTimeout)
	}
}

// The steps of one pass of a ReAct run that can hold the claim at the same time must end inside the lease floor: the
// admission, the release checker with its waits, a tool call at its limit and its close.
func TestTheBoundsOfOneStepStayInsideTheLeaseFloor(t *testing.T) {
	const (
		toolCallLimit = 60 * time.Second
		toolClose     = time.Second
	)
	var waits time.Duration
	for _, w := range releaseCheckWaits {
		waits += w
	}
	total := DefaultAdmitTimeout + time.Duration(releaseCheckTries)*releaseCheckTry + waits + toolCallLimit + toolClose
	if total != 73500*time.Millisecond {
		t.Fatalf("total = %s, want 5s + 7.5s + 60s + 1s = 73.5s", total)
	}
	if lease := 75 * time.Second; total >= lease {
		t.Fatalf("the bounds take %s, the lease floor is %s", total, lease)
	}
}

func TestAnAdmissionThatAnswersInTimeIsNotCutShort(t *testing.T) {
	shortAdmitTimeout(t, time.Minute)
	e := &Engine{cfg: Config{Agents: admitFunc(func(ctx context.Context, _, _, _ string, _ Origin) (Agent, error) {
		if dl, ok := ctx.Deadline(); !ok || time.Until(dl) < 30*time.Second {
			t.Errorf("deadline %v ok %v, want about a minute", dl, ok)
		}
		return Agent{}, ErrRefused
	}), StepModel: noStepModel{}}}
	if _, err := e.admitForRun(context.Background(), &runState{Request: Request{AgentID: "agent"}}); !errors.Is(err, ErrRefused) {
		t.Fatalf("err = %v, want the refusal as it is", err)
	}
}

type admitFunc func(ctx context.Context, account, agent, conversation string, o Origin) (Agent, error)

func (f admitFunc) Admit(ctx context.Context, account, agent, conversation string, o Origin) (Agent, error) {
	return f(ctx, account, agent, conversation, o)
}

// A react release is never planned by the goal path: with the process option on, an admission that names the react
// strategy is an answer for the planner call (nothing sent), not a plan.
func TestTheGoalPathRefusesAReactAgentWhoseReleaseWouldBePlanned(t *testing.T) {
	e := &Engine{cfg: Config{Agents: admitFunc(func(context.Context, string, string, string, Origin) (Agent, error) {
		return Agent{Strategy: steps.StrategyReact, React: &react.Spec{AgentID: "a"}}, nil
	})}}
	st := &runState{Account: "acct", Conversation: "conv", Request: Request{AgentID: "agent"}}
	agent, err := e.admitForPlanner(context.Background(), st)
	var ns *notSent
	if agent != nil || !errors.As(err, &ns) {
		t.Fatalf("admitForPlanner = %+v, %v, want no agent and a notSent refusal", agent, err)
	}
	e.cfg.Agents = admitFunc(func(context.Context, string, string, string, Origin) (Agent, error) { return Agent{Digest: "d"}, nil })
	if agent, err := e.admitForPlanner(context.Background(), st); err != nil || agent == nil || agent.Digest != "d" {
		t.Fatalf("a goal agent: %+v, %v, want it admitted unchanged", agent, err)
	}
}
