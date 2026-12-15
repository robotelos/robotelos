// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"errors"
	"testing"
)

// A run that was started without a principal has nobody whose authority it acts with (ADR 0050, decisions 3 and 7): nobody may
// approve, change, stop, pause or resume it, and nobody may answer its questions. An empty caller is not admitted either.

func requestOf(t *testing.T, subject string) []byte {
	t.Helper()
	b, err := json.Marshal(Request{AccountID: "acct_1", ConversationID: "conv_1", TriggerEventID: "evt_1", Text: "book a table", Origin: Origin{Subject: subject}})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestNobodyCommandsARunWithoutAStarter(t *testing.T) {
	request := requestOf(t, "")
	for _, by := range []string{"", "par_bob", "par_alice"} {
		if err := requireStarter(request, by); !errors.Is(err, ErrNotYourWork) {
			t.Errorf("requireStarter(starterless, %q) = %v, want ErrNotYourWork", by, err)
		}
	}
}

func TestOnlyTheStarterCommandsARunWithAStarter(t *testing.T) {
	request := requestOf(t, "par_alice")
	if err := requireStarter(request, "par_alice"); err != nil {
		t.Errorf("the starter was refused: %v", err)
	}
	for _, by := range []string{"", "par_bob"} {
		if err := requireStarter(request, by); !errors.Is(err, ErrNotYourWork) {
			t.Errorf("requireStarter(par_alice's run, %q) = %v, want ErrNotYourWork", by, err)
		}
	}
}

func TestNobodyAnswersAQuestionThatNamesNoResponder(t *testing.T) {
	for _, by := range []string{"", "par_bob", "par_alice"} {
		if err := requireResponder("", by); !errors.Is(err, ErrNotYourWork) {
			t.Errorf("requireResponder(no one, %q) = %v, want ErrNotYourWork", by, err)
		}
	}
	if err := requireResponder("par_alice", "par_alice"); err != nil {
		t.Errorf("the named responder was refused: %v", err)
	}
	if err := requireResponder("par_alice", ""); !errors.Is(err, ErrNotYourWork) {
		t.Errorf("an empty caller = %v, want ErrNotYourWork", err)
	}
}

func TestNobodyAnswersAnObligationThatNamesNoResponder(t *testing.T) {
	o := modelObligation()
	o.Responders = nil
	for _, by := range []string{"", "par_1", "par_anyone"} {
		a := answerOf(o, by, map[string]string{"model_id": "large"})
		if err := o.Accept(a, obligationNow); !errors.Is(err, ErrWrongResponder) {
			t.Errorf("Accept by %q of an obligation without responders = %v, want ErrWrongResponder", by, err)
		}
		if err := o.admits(a, obligationNow); !errors.Is(err, ErrWrongResponder) {
			t.Errorf("admits by %q of an obligation without responders = %v, want ErrWrongResponder", by, err)
		}
	}
}
