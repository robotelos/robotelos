// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

func bookingSpec(id string, crit ...evals.Criterion) evals.Spec {
	s := spec(id, "Book a table for Rita Vogel at 19:30", crit...)
	s.Start.Entities = []string{"Rita Vogel", "19:30"}
	s.Start.Intent = evals.IntentWork
	return s
}

func TestAFailedVoiceRunIsAttributedToTheRecognizerWhenAnEntityWasMisheard(t *testing.T) {
	tg := target(t)
	ch := &speechChannel{tg: tg, recognize: func(s string) string { return strings.ReplaceAll(s, "19:30", "9:30") }}
	s := bookingSpec("misheard",
		evals.Criterion{Kind: evals.CritEntitiesHeard},
		evals.Criterion{Kind: evals.CritAgentSaid, Value: "at 19:30"})
	opts := fast
	opts.Channel = ch
	r := runChecked(t, tg, []evals.Spec{s}, opts)
	run := r.Specs[0].Runs[0]
	if run.Verdict != evals.VerdictFail || run.Attribution != evals.AttributionRecognizer {
		t.Fatalf("verdict %v, attribution %q, findings %+v", run.Verdict, run.Attribution, run.Findings)
	}
	u := run.Voice.Utterances[0]
	if len(u.Missed) != 1 || u.Missed[0] != "19:30" || len(u.Entities) != 2 {
		t.Errorf("entities %v, missed %v", u.Entities, u.Missed)
	}
	if m := r.Metrics; m.FailedRecognizer != 1 || m.FailedAgent != 0 || m.FailedUnattributed != 0 {
		t.Errorf("metrics = %+v", m)
	}
}

func TestAFailedVoiceRunIsAttributedToTheAgentWhenEverythingThatMatteredArrived(t *testing.T) {
	tg := target(t)
	ch := &speechChannel{tg: tg, recognize: func(s string) string { return s + " please" }} // noise that hurts nothing
	s := bookingSpec("agent-fails",
		evals.Criterion{Kind: evals.CritEntitiesHeard},
		evals.Criterion{Kind: evals.CritAgentSaid, Value: "your table is booked"}) // the mock agent only echoes
	opts := fast
	opts.Channel = ch
	r := runChecked(t, tg, []evals.Spec{s}, opts)
	run := r.Specs[0].Runs[0]
	if run.Verdict != evals.VerdictFail || run.Attribution != evals.AttributionAgent {
		t.Fatalf("verdict %v, attribution %q", run.Verdict, run.Attribution)
	}
	if m := r.Metrics; m.FailedAgent != 1 || m.FailedRecognizer != 0 {
		t.Errorf("metrics = %+v", m)
	}
}

func TestOnlyAFailedVoiceRunHasAnAttribution(t *testing.T) {
	tg := target(t)
	ch := &speechChannel{tg: tg, recognize: func(s string) string { return s }}
	opts := fast
	opts.Channel = ch
	passing := bookingSpec("passes", evals.Criterion{Kind: evals.CritEntitiesHeard}, evals.Criterion{Kind: evals.CritAgentSaid, Value: "at 19:30"})
	r := runChecked(t, tg, []evals.Spec{passing}, opts)
	if run := r.Specs[0].Runs[0]; run.Verdict != evals.VerdictPass || run.Attribution != "" {
		t.Errorf("a passing run: verdict %v, attribution %q", run.Verdict, run.Attribution)
	}
	// The same failing spec as text: nothing was spoken, so nothing is attributed to a recognizer.
	failing := bookingSpec("text-fails", evals.Criterion{Kind: evals.CritAgentSaid, Value: "your table is booked"})
	r = runChecked(t, tg, []evals.Spec{failing}, fast)
	if run := r.Specs[0].Runs[0]; run.Verdict != evals.VerdictFail || run.Attribution != "" {
		t.Errorf("a failing text run: verdict %v, attribution %q", run.Verdict, run.Attribution)
	}
	if m := r.Metrics; m.FailedRecognizer+m.FailedAgent+m.FailedUnattributed != 0 {
		t.Errorf("a text run was attributed: %+v", m)
	}
}

func TestACompareNamesWhoIsToBlameForAVoiceRegression(t *testing.T) {
	tg := target(t)
	text := runChecked(t, tg, []evals.Spec{bookingSpec("b", evals.Criterion{Kind: evals.CritAgentSaid, Value: "at 19:30"})}, fast)
	if text.Metrics.Failed != 0 {
		t.Fatalf("the text run failed: %+v", text.Metrics)
	}
	ch := &speechChannel{tg: tg, recognize: func(s string) string { return strings.ReplaceAll(s, "19:30", "9:30") }}
	opts := fast
	opts.Channel = ch
	voice := runChecked(t, tg, []evals.Spec{bookingSpec("b", evals.Criterion{Kind: evals.CritAgentSaid, Value: "at 19:30"})}, opts)
	regs := e2e.Compare(text, voice, e2e.Tolerance{})
	if len(regs) == 0 || !strings.Contains(strings.Join(regs, "\n"), "recognizer") {
		t.Errorf("regressions %q do not name the recognizer", regs)
	}
}
