// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// photosDef lists photos and the parcels seen on them: a source of another kind than the ones of the product.
func photosDef(change func(*CapabilityDef)) CapabilityDef {
	d := CapabilityDef{
		ID: "photos.list", Version: "1", Description: "Lists photos.", Kind: KindQuery, RetrySafe: true,
		InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
		Outputs:     []string{"photos", "ids", "photos_count", "with_place", "failed", "failed_by", "own_count", "source"}, OptionalOutputs: []string{"own_count"},
		Outcome: &Outcome{Field: "photos_count", Op: "exists"},
		Private: &Private{Member: "own", Hidden: "own_count", Lists: []PrivateList{
			{Output: "photos", Refs: "ids", Count: "photos_count", AtMost: 2},
			{Output: "with_place", Repeats: true},
			{Output: "failed", Count: "failed_by", By: "why"},
		}},
	}
	if change != nil {
		change(&d)
	}
	return d
}

const photosResult = `{"source":"phone","own_count":99,
	"photos":[{"t":"a"},{"t":"secret","own":true},{"t":"b","own":false},{"t":"c"}],"ids":["1","2","3","4"],
	"with_place":[{"t":"secret","own":true},{"t":"b"}],
	"failed":[{"n":"x","why":"BLUR"},{"n":"hidden","why":"DARK","own":true},{"n":"y","why":"BLUR"}]}`

func TestPrivateEntriesAreToldToThePersonAloneAndCountedForOthers(t *testing.T) {
	p := *photosDef(nil).Private
	for _, c := range []struct {
		name, result string
		alone        bool
		want         string
	}{
		{"alone", photosResult, true, `{"source":"phone","photos":[{"t":"a"},{"t":"secret","own":true}],"ids":["1","2"],"photos_count":4,
			"with_place":[{"t":"secret","own":true},{"t":"b"}],
			"failed":[{"n":"x","why":"BLUR"},{"n":"hidden","why":"DARK","own":true},{"n":"y","why":"BLUR"}],"failed_by":{"BLUR":2,"DARK":1}}`},
		{"others read along", photosResult, false, `{"source":"phone","photos":[{"t":"a"},{"t":"b","own":false}],"ids":["1","3"],"photos_count":3,
			"with_place":[{"t":"b"}],"failed":[{"n":"x","why":"BLUR"},{"n":"y","why":"BLUR"}],"failed_by":{"BLUR":2},"own_count":2}`},
		{"nothing there", `{"photos":[],"ids":[],"with_place":[],"failed":null}`, false, `{"photos":[],"ids":[],"photos_count":0,"with_place":[],"failed":[],"failed_by":{}}`},
	} {
		got, err := p.Told(json.RawMessage(c.result), c.alone)
		var g, w any
		_ = json.Unmarshal(got, &g)
		_ = json.Unmarshal([]byte(c.want), &w)
		if err != nil || !reflect.DeepEqual(g, w) {
			t.Errorf("%s: %s (%v)\nwant %s", c.name, got, err, c.want)
		}
	}
	if marked, err := p.Marks(json.RawMessage(photosResult)); !marked || err != nil {
		t.Errorf("a private entry was not seen: %v", err)
	}
	if marked, err := p.Marks(json.RawMessage(`{"photos":[{"own":false}],"ids":[1],"with_place":[],"failed":[]}`)); marked || err != nil {
		t.Errorf("nothing is private: %v %v", marked, err)
	}
}

// What cannot be read may be private: it is an error, and the error does not say what was there.
func TestAResultWhosePrivateEntriesCannotBeToldApartIsRefused(t *testing.T) {
	p := *photosDef(nil).Private
	for name, result := range map[string]string{
		"no object":             `["secret"]`,
		"null":                  `null`,
		"no list":               `{"photos":{"t":"secret"},"ids":[],"with_place":[],"failed":[]}`,
		"a list left out":       `{"photos":[],"ids":[],"failed":[]}`,
		"an entry of text":      `{"photos":["secret"],"ids":[1],"with_place":[],"failed":[]}`,
		"an entry that is null": `{"photos":[null],"ids":[1],"with_place":[],"failed":[]}`,
		"a mark of text":        `{"photos":[{"t":"secret","own":"yes"}],"ids":[1],"with_place":[],"failed":[]}`,
		"a mark that is null":   `{"photos":[{"t":"secret","own":null}],"ids":[1],"with_place":[],"failed":[]}`,
		"fewer identifiers":     `{"photos":[{"t":"secret","own":true},{"t":"b"}],"ids":["secret"],"with_place":[],"failed":[]}`,
		"no reason to count by": `{"photos":[],"ids":[],"with_place":[],"failed":[{"n":"secret"}]}`,
	} {
		for _, alone := range []bool{true, false} {
			if got, err := p.Told(json.RawMessage(result), alone); err == nil || got != nil || strings.Contains(err.Error(), "secret") {
				t.Errorf("%s: %s, %v", name, got, err)
			}
		}
	}
}

func TestPrivateEntriesAreDeclaredWellOrRefused(t *testing.T) {
	if _, err := NewRegistry(photosDef(nil)); err != nil {
		t.Fatal(err)
	}
	for why, change := range map[string]func(*CapabilityDef){
		"an action":                         func(d *CapabilityDef) { d.Kind, d.Approval = KindAction, AskAlways },
		"an answer that others are given":   func(d *CapabilityDef) { d.SharedAnswer = true },
		"no member":                         func(d *CapabilityDef) { d.Private.Member = "" },
		"no list":                           func(d *CapabilityDef) { d.Private.Lists = nil },
		"a number that is always there":     func(d *CapabilityDef) { d.OptionalOutputs = nil },
		"a list that is no output":          func(d *CapabilityDef) { d.Private.Lists[0].Output = "nope" },
		"a list without a name":             func(d *CapabilityDef) { d.Private.Lists[0].Output = "" },
		"identifiers that are no output":    func(d *CapabilityDef) { d.Private.Lists[0].Refs = "nope" },
		"an output named twice":             func(d *CapabilityDef) { d.Private.Lists[1].Output = "photos" },
		"counted by a member into nothing":  func(d *CapabilityDef) { d.Private.Lists[2].Count = "" },
		"a negative bound":                  func(d *CapabilityDef) { d.Private.Lists[0].AtMost = -1 },
		"only lists that repeat each other": func(d *CapabilityDef) { d.Private.Lists = []PrivateList{{Output: "with_place", Repeats: true}} },
		"a widget with other identifiers": func(d *CapabilityDef) {
			d.Private.Lists[0].Refs = ""
			d.Internal = []string{"ids"}
			d.Presents = &Presentation{Widget: WidgetList, From: "photos", Refs: "ids", Title: "t"}
		},
	} {
		if _, err := NewRegistry(photosDef(change)); err == nil {
			t.Errorf("%s was accepted", why)
		}
	}
}
