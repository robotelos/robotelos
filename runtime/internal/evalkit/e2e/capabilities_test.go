// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// The customer of a scenario is a client with a channel: a voice-only app cannot draw a widget.
// The runner reports that to the server, as a real client would, and judges what the server did.
func TestAClientThatCannotRenderIsSentNoWidgetAndCannotTapOne(t *testing.T) {
	tg := target(t)
	voiceApp := &evals.Customer{Name: "Rita", Client: &evals.ClientProfile{Kind: "voice", RendersWidgets: new(false)}}

	// The choice reaches it as text: no widget was shown, and the fallback is there.
	s := spec("voice-app", "pick tea,coffee,water",
		evals.Criterion{Kind: evals.CritNoWidgetShown},
		evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	s.Customer = voiceApp
	s.Start.Intent = evals.IntentWork
	if run := run1(t, tg, s, nil); run.Verdict != evals.VerdictPass {
		t.Fatalf("verdict %v, error %q, findings %+v", run.Verdict, run.Error, run.Findings)
	}

	// The same client cannot tap what it was never shown.
	tap := choiceSpec("voice-app-tap", evals.Utterance{Tap: &evals.Tap{Option: "coffee"}}, evals.Criterion{Kind: evals.CritAnswersRecorded, N: 1})
	tap.Customer = voiceApp
	run := run1(t, tg, tap, nil)
	if run.Verdict != evals.VerdictFail || run.Error != "" {
		t.Fatalf("verdict %v, error %q: a tap by a client that cannot render is a finding", run.Verdict, run.Error)
	}
	var said bool
	for _, f := range run.Findings {
		if !f.Pass && f.Criterion.Kind == "tap" {
			said = true
		}
	}
	if !said {
		t.Errorf("findings %+v do not say that the client cannot tap", run.Findings)
	}
}

func TestAClientThatCanRenderIsSentTheWidgetAndTheCriterionSaysSo(t *testing.T) {
	tg := target(t)
	web := &evals.Customer{Name: "Rita", Client: &evals.ClientProfile{Kind: "web", RendersWidgets: new(true)}}
	s := choiceSpec("web-tap", evals.Utterance{Tap: &evals.Tap{Option: "coffee"}},
		evals.Criterion{Kind: evals.CritSurfaceShown, Value: "Button", N: 3},
		evals.Criterion{Kind: evals.CritObligationAnswered, Value: "coffee", Key: "ui"})
	s.Customer = web
	if run := run1(t, tg, s, nil); run.Verdict != evals.VerdictPass {
		t.Fatalf("verdict %v, error %q, findings %+v", run.Verdict, run.Error, run.Findings)
	}
	// ... and the criterion that no widget was shown fails for it: it was.
	s.Success = []evals.Criterion{{Kind: evals.CritNoWidgetShown}}
	if run := run1(t, tg, s, nil); run.Verdict != evals.VerdictFail {
		t.Errorf("verdict %v: a client that can render was sent a widget, so no_widget_shown must fail", run.Verdict)
	}
}
