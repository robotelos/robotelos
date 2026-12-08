// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package interaction_test

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
)

const cancelJSON = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"CANCEL_WORK"}]}`

func TestACancellationIsAnActWithoutWordsOfItsOwn(t *testing.T) {
	in, err := interaction.Decode([]byte(cancelJSON))
	if err != nil {
		t.Fatal(err)
	}
	if out := interaction.Decide(in); !out.Cancel || out.Work || out.Answer {
		t.Errorf("a cancellation creates no work of its own: %+v", out)
	}
	for name, raw := range map[string]string{
		"twice":                 `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"CANCEL_WORK"},{"key":"b","kind":"CANCEL_WORK"}]}`,
		"without a disposition": `{"format":"interaction-v1","disposition":"SILENT","acts":[{"key":"a","kind":"CANCEL_WORK"}]}`,
	} {
		if _, err := interaction.Decode([]byte(raw)); err == nil {
			t.Errorf("a cancellation that %s must be refused", name)
		}
	}
}

// "Forget the taxi, and book a table instead": both are meant. The cancellation comes first, the
// request is new work.
func TestACancellationMayComeWithANewRequest(t *testing.T) {
	in, err := interaction.Decode([]byte(`{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"CANCEL_WORK"},{"key":"b","kind":"REQUEST_WORK","objective":"book a table"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if out := interaction.Decide(in); !out.Cancel || !out.Work {
		t.Errorf("%+v", out)
	}
}

// A cancellation is not an answer: it ends the open question as well as the work.
func TestACancellationWinsOverAnAnswer(t *testing.T) {
	in, err := interaction.Decode([]byte(`{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"CANCEL_WORK"},{"key":"b","kind":"ANSWER_INPUT"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if out := interaction.Decide(in); !out.Cancel || out.Answer {
		t.Errorf("%+v", out)
	}
}
