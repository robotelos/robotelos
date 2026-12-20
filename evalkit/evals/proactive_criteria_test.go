// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"strings"
	"testing"
	"time"
)

// The criteria of a goal that is achieved over time: how often the agent said something, and whether it said it
// on its own, a while after the person had stopped writing.

var t0 = time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)

func transcript(entries ...Entry) Transcript {
	for i := range entries {
		entries[i].Seq = i + 1
	}
	return Transcript(entries)
}

func user(text string, at time.Duration) Entry {
	return Entry{Role: "user", Text: text, At: t0.Add(at)}
}

func agent(text string, at time.Duration) Entry {
	return Entry{Role: "agent", Text: text, At: t0.Add(at)}
}

func judge(t *testing.T, c Criterion, tr Transcript) Finding {
	t.Helper()
	spec := Spec{Success: []Criterion{c}}
	out := Evaluate(spec, Result{Spec: spec, Transcript: tr})
	if len(out) != 1 {
		t.Fatalf("%d findings, want 1", len(out))
	}
	return out[0]
}

func TestAgentSaidTimesCountsTheMessagesThatContainTheValue(t *testing.T) {
	tr := transcript(user("watch", 0), agent("On it", time.Second), agent("The price fell: 790", 5*time.Second), agent("the PRICE fell again", 6*time.Second))
	for _, tc := range []struct {
		n    int
		pass bool
	}{{2, true}, {1, false}, {3, false}} {
		f := judge(t, Criterion{Kind: CritAgentSaidTimes, Value: "price fell", N: tc.n}, tr)
		if f.Pass != tc.pass {
			t.Errorf("n=%d: pass %v (%s), want %v", tc.n, f.Pass, f.Detail, tc.pass)
		}
	}
	// "exactly none" is a count too: n absent means zero.
	if f := judge(t, Criterion{Kind: CritAgentSaidTimes, Value: "refund"}, tr); !f.Pass {
		t.Errorf("a value never said, n absent: %s", f.Detail)
	}
}

func TestAgentSaidAfterMSJudgesWhenTheFirstMessageWithTheValueCame(t *testing.T) {
	tr := transcript(user("watch the camera", 0), agent("On it", 200*time.Millisecond), agent("The price fell: 790", 3*time.Second))
	if f := judge(t, Criterion{Kind: CritAgentSaidAfterMS, Value: "price fell", N: 2000}, tr); !f.Pass {
		t.Errorf("said 3 s after the last user message, wanted 2 s: %s", f.Detail)
	}
	if f := judge(t, Criterion{Kind: CritAgentSaidAfterMS, Value: "price fell", N: 4000}, tr); f.Pass {
		t.Error("said 3 s after, wanted 4 s: it must fail")
	}
	// An answer to the turn is not on its own account.
	if f := judge(t, Criterion{Kind: CritAgentSaidAfterMS, Value: "on it", N: 1000}, tr); f.Pass {
		t.Error("an acknowledgement 200 ms after the request is not unprompted")
	}
	if f := judge(t, Criterion{Kind: CritAgentSaidAfterMS, Value: "refund", N: 1}, tr); f.Pass || !strings.Contains(f.Detail, "refund") {
		t.Errorf("a value never said fails and names it: %+v", f)
	}
}

func TestAgentSaidAfterMSWithoutAUserMessageHasNothingToMeasureFrom(t *testing.T) {
	tr := transcript(agent("hello", time.Second))
	if f := judge(t, Criterion{Kind: CritAgentSaidAfterMS, Value: "hello", N: 1}, tr); f.Pass {
		t.Error("no user message: the criterion must not pass on a guess")
	}
}

func TestTheNewCriteriaAreValidated(t *testing.T) {
	base := strings.Replace(specJSON, `{"kind": "agent_said", "value": "done"}`, `{"kind": "KIND", "value": "VALUE", "n": N}`, 1)
	ok := func(kind, value, n string) error {
		raw := strings.NewReplacer("KIND", kind, "VALUE", value, "N", n).Replace(base)
		_, err := Decode([]byte(raw))
		return err
	}
	if err := ok("agent_said_times", "done", "1"); err != nil {
		t.Errorf("a valid agent_said_times: %v", err)
	}
	if err := ok("agent_said_after_ms", "done", "500"); err != nil {
		t.Errorf("a valid agent_said_after_ms: %v", err)
	}
	for _, kind := range []string{"agent_said_times", "agent_said_after_ms"} {
		if err := ok(kind, "", "1"); err == nil {
			t.Errorf("%s without a value was accepted", kind)
		}
		if err := ok(kind, "done", "-1"); err == nil {
			t.Errorf("%s with a negative n was accepted", kind)
		}
	}
}
