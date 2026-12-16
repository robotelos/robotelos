// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package interaction_test

import (
	"context"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// Work that stopped by itself (robotelos/robotelos#291) is shown to the model as open work with the status PAUSED, so that "cancel the
// reservation" can be a stop of it and not a new request; the words are escaped like any other.
func TestStoppedWorkIsShownAsPausedOpenWork(t *testing.T) {
	got := interaction.Render(interaction.Request{TurnText: "cancel it", OpenStopped: []string{"a table <for two>"}})
	if !strings.Contains(got, `<open_work status="PAUSED">a table &lt;for two&gt;</open_work>`) {
		t.Errorf("the stopped work is not shown as paused open work:\n%s", got)
	}
	m := &replyModel{replies: []string{cancelJSON}}
	in, err := interaction.Interpreter{Model: m}.InterpretWith(context.Background(), "cancel it", nil, nil, interaction.Open{Stopped: []string{"a table"}})
	if err != nil || len(in.Acts) != 1 || in.Acts[0].Kind != interaction.ActCancelWork {
		t.Fatalf("%+v %v", in, err)
	}
	if len(m.seen) != 1 || len(m.seen[0].OpenStopped) != 1 || len(m.seen[0].OpenWork) != 0 {
		t.Errorf("the model was told %+v", m.seen)
	}
}

// Stopped work can only be dropped: a change of it ("try 20:00") is not an AMEND_WORK. The model that answers AMEND_WORK is corrected, as
// for a change with no work open, and told that a turn that wants something done is a REQUEST_WORK, which rule 11a asks for: the words
// become a new request of their own, and the paused work is left as it is.
func TestAChangeOfStoppedWorkIsCorrectedToARequest(t *testing.T) {
	request := `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REQUEST_WORK","objective":"a table at 20:00"}]}`
	m := &replyModel{replies: []string{amendJSON, request}}
	in, err := interaction.Interpreter{Model: m}.InterpretWith(context.Background(), "try 20:00", nil, nil, interaction.Open{Stopped: []string{"a table"}})
	if err != nil || len(in.Acts) != 1 || in.Acts[0].Kind != interaction.ActRequestWork {
		t.Fatalf("%+v %v", in, err)
	}
	if len(m.seen) != 2 || !strings.Contains(m.seen[1].Correction, "REQUEST_WORK") {
		t.Errorf("the change was not corrected to a request: %+v", m.seen)
	}
	if d := interaction.Decide(in); d.Amend || d.Cancel || !d.Work {
		t.Errorf("a change of stopped work is decided as %+v, want a new request only", d)
	}
}

// The prompt says what paused open work is and that it can only be stopped.
func TestThePromptSaysPausedWorkCanOnlyBeCancelled(t *testing.T) {
	text := prompts.Interpreter().Text
	for _, want := range []string{`<open_work status="PAUSED">`, "only CANCEL_WORK"} {
		if !strings.Contains(text, want) {
			t.Errorf("the interpreter prompt does not say %q", want)
		}
	}
}
