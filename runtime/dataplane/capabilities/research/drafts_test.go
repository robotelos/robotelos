// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

type draftWriterFunc func(context.Context, DraftQuery) (string, error)

func (f draftWriterFunc) Write(ctx context.Context, q DraftQuery) (string, error) { return f(ctx, q) }

var inquiry = DraftQuery{
	Purpose: "ask for a repair of a dishwasher that leaks and when they can come", To: "a repair service", Language: "de",
	Known: []string{"maker: Bosch", "model: SMV 4HTX 24E"}, Said: []string{"postal code 60311", "at home on weekdays after 16:00", "phone 069 1234 5678"},
}

// A draft keeps to what it was written from: a number nothing gave it is made up, and a contact the person did not give is disclosed.
func TestADraftNamesOnlyNumbersItWasGivenAndContactsThePersonGave(t *testing.T) {
	for name, draft := range map[string]string{
		"facts and words":        "Guten Tag, unsere Bosch-Spülmaschine (SMV4HTX24E) läuft aus. PLZ 60311. Wir sind werktags ab 16:00 zu Hause. Telefon 069 1234 5678.",
		"no number at all":       "Guten Tag, unsere Spülmaschine läuft aus. Wann könnten Sie kommen?",
		"a number in other form": "Modell SMV 4HTX 24E, ab 16 Uhr.",
	} {
		if err := CheckDraft(draft, inquiry); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, c := range map[string]struct {
		draft string
		want  error
	}{
		"a guessed model":                        {"Unser Modell SMV4HTX26E läuft aus.", errUngrounded},
		"a price nobody named":                   {"Wir zahlen höchstens 150 Euro.", errUngrounded},
		"a part of a number":                     {"Modell 4HT.", errUngrounded},
		"a mail address the person did not give": {"Antworten Sie an service@example.com.", errDiscloses},
		"a link":                                 {"Siehe https://example.org/foto.", errDiscloses},
	} {
		if err := CheckDraft(c.draft, inquiry); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	// The purpose and the recipient are written by the planner, not found or said: a number only they hold is not grounded.
	planned := inquiry
	planned.Purpose = "ask for a repair of model SMV4HTX26E"
	if err := CheckDraft("Unser Modell SMV4HTX26E läuft aus.", planned); !errors.Is(err, errUngrounded) {
		t.Errorf("a number only the purpose holds: %v", err)
	}
	// A telephone number among the facts is not the person's word: only what they said themselves may be named.
	fact := inquiry
	fact.Known, fact.Said = append(fact.Known, "phone of the seller: 0800 555 0199"), []string{"postal code 60311"}
	if err := CheckDraft("Rufen Sie 0800 555 0199 an.", fact); !errors.Is(err, errDiscloses) {
		t.Errorf("a contact among the facts: %v", err)
	}
}

func TestADraftIsWrittenFromTheInputAndRefusedWhenItBreaksTheRules(t *testing.T) {
	var asked DraftQuery
	answer := "Guten Tag, unsere Bosch-Spülmaschine SMV 4HTX 24E läuft aus. Wir sind werktags ab 16:00 zu Hause."
	writer := draftWriterFunc(func(_ context.Context, q DraftQuery) (string, error) {
		asked = q
		return answer, nil
	})
	b := &fakeBudget{}
	d, err := NewDrafts(writer, config(b))
	if err != nil {
		t.Fatal(err)
	}
	input, _ := json.Marshal(map[string]any{
		"purpose": " " + inquiry.Purpose, "to": inquiry.To, "language": "DE", "known": append(slices.Clone(inquiry.Known), "   "), "said": inquiry.Said,
	})
	raw, err := d.Invoke(context.Background(), call(capabilities.DraftsWrite, string(input), 1))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(asked, inquiry) {
		t.Errorf("asked %+v", asked)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil || out["draft"] != answer || out["language"] != "de" || out["source"] != "fake" || len(out) != 3 {
		t.Errorf("out %s", raw)
	}
	if len(b.settled) != 1 {
		t.Errorf("settled %v", b.settled)
	}
	for name, a := range map[string]string{
		"made up":   "Modell SMV 4HTX 26E.",
		"empty":     "  ",
		"too long":  strings.Repeat("a", maxDraft+1),
		"hidden":    "Guten Tag\u0007",
		"a contact": "Schreiben Sie an a@example.com.",
	} {
		answer = a
		if _, err := d.Invoke(context.Background(), call(capabilities.DraftsWrite, string(input), 1)); !errors.Is(err, engine.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	answer = "Guten Tag."
	for name, in := range map[string]string{
		"blank purpose":      `{"purpose":"     ","to":"a service","language":"de"}`,
		"no language code":   `{"purpose":"ask for a repair","to":"a service","language":"d1"}`,
		"too many facts":     `{"purpose":"ask for a repair","to":"a service","language":"de","known":["a: 1","b: 2","c: 3","d: 4","e: 5","f: 6","g: 7","h: 8","i: 9","j: 10","k: 11","l: 12","m: 13"]}`,
		"another capability": `{"purpose":"ask for a repair","to":"a service","language":"de"}`,
	} {
		c := call(capabilities.DraftsWrite, in, 1)
		if name == "another capability" {
			c.Capability = capabilities.PhotosRead
		}
		if _, err := d.Invoke(context.Background(), c); !errors.Is(err, engine.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := NewDrafts(nil, config(b)); err == nil {
		t.Error("no writer")
	}
}
