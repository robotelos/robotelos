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
	asked := []string{"maker", "model", "error code", "damage"}
	kept, unread := CheckFacts(asked, []PhotoFact{
		{Name: "Maker", Value: "Bosch", How: HowLabel, Text: "BOSCH Made in Germany"},
		{Name: "model", Value: "SMV 4HTX 24E", How: HowLabel, Text: "E-Nr. SMV4HTX24E/12"},
		{Name: "error code", Value: "E24", How: HowLabel, Text: "E 15"}, // the text writes another code: only seen
		{Name: "damage", Value: "water under the door", How: HowSeen},
		{Name: "damage", Value: "a crack", How: "guessed"}, // no such way
		{Name: "colour", Value: "white", How: HowSeen},     // not asked
		{Name: "maker", Value: "Siemens", How: HowSeen},    // a label of the same name was read
		{Name: "model", Value: "", How: HowLabel, Text: "x"},
	})
	want := []PhotoFact{
		{Name: "maker", Value: "Bosch", How: HowLabel, Text: "BOSCH Made in Germany"},
		{Name: "model", Value: "SMV 4HTX 24E", How: HowLabel, Text: "E-Nr. SMV4HTX24E/12"},
		{Name: "error code", Value: "E24", How: HowSeen},
		{Name: "damage", Value: "water under the door", How: HowSeen},
	}
	if !reflect.DeepEqual(kept, want) || len(unread) != 0 {
		t.Fatalf("kept %+v, unread %v", kept, unread)
	}
	// A seen fact read first gives way to a label read later; a fact that is missing is unread.
	kept, unread = CheckFacts([]string{"model", "serial"}, []PhotoFact{
		{Name: "model", Value: "XR-7", How: HowSeen},
		{Name: "model", Value: "XR-7", How: HowLabel, Text: "Type XR-7"},
	})
	if len(kept) != 1 || kept[0].How != HowLabel || !reflect.DeepEqual(unread, []string{"serial"}) {
		t.Fatalf("kept %+v, unread %v", kept, unread)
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
	if _, err := p.Invoke(context.Background(), call(capabilities.PhotosRead, `{"facts":["model"]}`, 1)); err == nil || errors.Is(err, engine.ErrRefused) {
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
		Facts  []PhotoFact     `json:"facts"`
		Count  int             `json:"count"`
		Unread []string        `json:"unread"`
		Photo  map[string]any  `json:"photo"`
		Source string          `json:"source"`
		Extra  json.RawMessage `json:"image"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Count != 2 || out.Facts[0].How != HowLabel || out.Facts[1].How != HowSeen || !reflect.DeepEqual(out.Unread, []string{"serial number"}) || out.Photo["shared_at"] != "2026-12-26T09:00:00Z" || out.Source != "fake" || out.Extra != nil {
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
			c.Subject = ""
			return c
		}(),
		"too many facts":     call(capabilities.PhotosRead, `{"facts":["a1","a2","a3","a4","a5","a6","a7","a8","a9"]}`, 1),
		"too far back":       call(capabilities.PhotosRead, `{"facts":["model"],"earlier":5}`, 1),
		"blank facts only":   call(capabilities.PhotosRead, `{"facts":["  "]}`, 1),
		"another capability": call(capabilities.DocumentsDates, `{"facts":["model"]}`, 1),
	} {
		if _, err := p.Invoke(context.Background(), c); !errors.Is(err, engine.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := NewPhotos(nil, config(b)); err == nil {
		t.Error("no reader")
	}
}
