// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

type photoReaderFunc func(context.Context, PhotoQuery) ([]PhotoFact, error)

func (f photoReaderFunc) Read(ctx context.Context, q PhotoQuery) ([]PhotoFact, error) {
	return f(ctx, q)
}

func TestAFactIsALabelOnlyWhereItsTextWritesIt(t *testing.T) {
	asked := []string{"maker", "model", "error code", "damage", "total"}
	facts, guesses, unread := CheckFacts(asked, []PhotoFact{
		{Name: "Maker", Value: "Bosch", How: HowLabel, Text: "BOSCH Made in Germany"},
		{Name: "model", Value: "SMV 4HTX 24E", How: HowLabel, Text: "E-Nr. SMV4HTX24E/12"},
		{Name: "error code", Value: "E2", How: HowLabel, Text: "E24"}, // only a part of what the text writes: a guess
		{Name: "damage", Value: "water under the door", How: HowSeen},
		{Name: "damage", Value: "a crack", How: "guessed"}, // no such way
		{Name: "colour", Value: "white", How: HowSeen},     // not asked
		{Name: "maker", Value: "Siemens", How: HowSeen},    // a label of the same name was read
		{Name: "model", Value: "", How: HowLabel, Text: "x"},
		{Name: "total", Value: "3.40", How: HowLabel, Text: "SUMME EUR 23,40"}, // not written as a number of its own
	})
	wantFacts := []PhotoFact{
		{Name: "maker", Value: "Bosch", How: HowLabel, Text: "BOSCH Made in Germany"},
		{Name: "model", Value: "SMV 4HTX 24E", How: HowLabel, Text: "E-Nr. SMV4HTX24E/12"},
	}
	wantGuesses := []PhotoFact{
		{Name: "error code", Value: "E2", How: HowSeen},
		{Name: "damage", Value: "water under the door", How: HowSeen},
		{Name: "total", Value: "3.40", How: HowSeen},
	}
	if !reflect.DeepEqual(facts, wantFacts) || !reflect.DeepEqual(guesses, wantGuesses) || len(unread) != 0 {
		t.Fatalf("facts %+v\nguesses %+v\nunread %v", facts, guesses, unread)
	}
	// A seen fact read first gives way to a label read later; a label that says two things is a guess; a fact that is missing is unread.
	facts, guesses, unread = CheckFacts([]string{"model", "total", "serial"}, []PhotoFact{
		{Name: "model", Value: "XR-7", How: HowSeen},
		{Name: "model", Value: "XR-7", How: HowLabel, Text: "Type XR-7"},
		{Name: "total", Value: "23,40", How: HowLabel, Text: "SUMME 23,40"},
		{Name: "total", Value: "19,99", How: HowLabel, Text: "BAR 19,99"},
	})
	if len(facts) != 1 || facts[0].Name != "model" || len(guesses) != 1 || guesses[0].Value != "23,40" || guesses[0].Text != "" || !reflect.DeepEqual(unread, []string{"serial"}) {
		t.Fatalf("facts %+v, guesses %+v, unread %v", facts, guesses, unread)
	}
}

func TestAValueIsWrittenInATextOnlyAsAWordOrNumberOfItsOwn(t *testing.T) {
	for _, tc := range []struct {
		value, text string
		want        bool
	}{
		{"SMV 4HTX 24E", "E-Nr. SMV4HTX24E/12", true},
		{"smv4htx24e", "SMV 4HTX 24E", true},
		{"23,40", "SUMME EUR 23,40", true},
		{"23.40", "SUMME EUR 23,40", true},
		{"F.28", "Fehler F.28", true},
		{"E2", "E24", false},
		{"3.40", "SUMME 23,40", false},
		{"24E", "SMV4HTX24E", false},
		{"1", "0815 1", true},
		{"1", "0815", false},
		{"Größe", "GRÖSSE", false},
		{"Größe", "größe 3", true},
		{"--", "-- --", false},
	} {
		if got := writtenIn(tc.value, tc.text); got != tc.want {
			t.Errorf("writtenIn(%q, %q) = %v", tc.value, tc.text, got)
		}
	}
}

func TestOnlyAPhotoThePersonSharedInTheConversationIsRead(t *testing.T) {
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0}
	var asked PhotoQuery
	var lookedUp []any
	reader := photoReaderFunc(func(_ context.Context, q PhotoQuery) ([]PhotoFact, error) {
		asked = q
		return []PhotoFact{{Name: "model", Value: "VC 206", How: HowLabel, Text: "ecoTEC VC 206/5-5"}, {Name: "error code", Value: "F.28", How: HowSeen}}, nil
	})
	b := &fakeBudget{}
	p, err := NewPhotos(reader, config(b))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Invoke(context.Background(), call(capabilities.PhotosRead, `{"facts":["model"]}`, 1)); !errors.Is(err, engine.ErrRefused) {
		t.Fatalf("without the photos of a conversation: %v", err)
	}
	p.WithPhotos(func(_ context.Context, account, conversation, person string, back int) ([]capabilities.Photo, error) {
		lookedUp = []any{account, conversation, person, back}
		all := []capabilities.Photo{{EventID: "e2", SharedAt: "2026-12-26T09:00:00Z", MediaType: "image/jpeg", Bytes: jpeg}, {EventID: "e1", MediaType: "image/png", Bytes: []byte("png")}}
		return all[:min(back+1, len(all))], nil
	})
	raw, err := p.Invoke(context.Background(), call(capabilities.PhotosRead, `{"facts":["model","error code","model ","serial number"]}`, 1))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(lookedUp, []any{"acct_1", "conv_1", "p_1", 0}) {
		t.Errorf("looked up %v", lookedUp)
	}
	if asked.MediaType != "image/jpeg" || !reflect.DeepEqual(asked.Image, jpeg) || !reflect.DeepEqual(asked.Facts, []string{"model", "error code", "serial number"}) {
		t.Errorf("asked %+v", asked)
	}
	var out struct {
		Facts   []PhotoFact     `json:"facts"`
		Lines   []string        `json:"lines"`
		Guesses []PhotoFact     `json:"guesses"`
		Count   int             `json:"count"`
		Unread  []string        `json:"unread"`
		Photo   map[string]any  `json:"photo"`
		Source  string          `json:"source"`
		Extra   json.RawMessage `json:"image"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Count != 2 || len(out.Facts) != 1 || out.Facts[0].How != HowLabel || len(out.Guesses) != 1 || out.Guesses[0].How != HowSeen || !reflect.DeepEqual(out.Unread, []string{"serial number"}) || out.Photo["shared_at"] != "2026-12-26T09:00:00Z" || out.Source != "fake" || out.Extra != nil ||
		!reflect.DeepEqual(out.Lines, []string{"model: VC 206"}) {
		t.Errorf("out %s", raw)
	}
	if len(b.settled) != 1 {
		t.Errorf("settled %v", b.settled)
	}
	// An earlier photo is the one before; none that far back is a refusal, as is a run that no person started.
	if _, err := p.Invoke(context.Background(), call(capabilities.PhotosRead, `{"facts":["model"],"earlier":1}`, 1)); err != nil || asked.MediaType != "image/png" {
		t.Errorf("the earlier photo: %v, %+v", err, asked.MediaType)
	}
	for name, c := range map[string]engine.Call{
		"none that far back": call(capabilities.PhotosRead, `{"facts":["model"],"earlier":3}`, 1),
		"no person": func() engine.Call {
			c := call(capabilities.PhotosRead, `{"facts":["model"]}`, 1)
			c.Principal = ""
			return c
		}(),
		"too many facts":      call(capabilities.PhotosRead, `{"facts":["a1","a2","a3","a4","a5","a6","a7","a8","a9"]}`, 1),
		"too far back":        call(capabilities.PhotosRead, `{"facts":["model"],"earlier":5}`, 1),
		"blank facts only":    call(capabilities.PhotosRead, `{"facts":["  "]}`, 1),
		"names of no letters": call(capabilities.PhotosRead, `{"facts":["??","--"]}`, 1),
		"another capability":  call(capabilities.DocumentsDates, `{"facts":["model"]}`, 1),
	} {
		if _, err := p.Invoke(context.Background(), c); !errors.Is(err, engine.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := NewPhotos(nil, config(b)); err == nil {
		t.Error("no reader")
	}
}
