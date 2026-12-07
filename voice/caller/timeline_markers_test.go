// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func st(start, end int64) Stretch { return Stretch{StartMS: start, EndMS: end} }

func snd(start, end int64) Sound { return Sound{Stretch: st(start, end), Over: true} }

func pair(pause, resume int64) []Marker {
	return []Marker{
		{Kind: MarkerPause, AtMS: pause, Derived: true},
		{Kind: MarkerResume, AtMS: resume, Derived: true},
	}
}

func TestDeriveMarkers(t *testing.T) {
	typed := Sound{Stretch: st(1000, 1000), Over: true, Typed: true}
	tests := []struct {
		name   string
		agent  []Stretch
		sounds []Sound
		want   []Marker
	}{
		{"nothing at all", nil, nil, []Marker{}},
		{"a pause and a resume", []Stretch{st(0, 1000), st(3000, 4000)}, []Sound{snd(900, 1500)}, pair(1000, 3000)},
		{"a stretch that ends with no own sound", []Stretch{st(0, 1000), st(3000, 4000)}, nil, []Marker{}},
		{"an own sound that ends before the stretch does", []Stretch{st(0, 1000), st(3000, 4000)}, []Sound{snd(100, 900)}, []Marker{}},
		{"an own sound that starts after the stretch ended", []Stretch{st(0, 1000), st(3000, 4000)}, []Sound{snd(1001, 1500)}, []Marker{}},
		{"the end on the start of the sound", []Stretch{st(0, 1000), st(3000, 4000)}, []Sound{snd(1000, 1500)}, pair(1000, 3000)},
		{"the end on the end of the sound", []Stretch{st(0, 1000), st(3000, 4000)}, []Sound{snd(500, 1000)}, pair(1000, 3000)},
		{"no later stretch gives no marker at all", []Stretch{st(0, 1000)}, []Sound{snd(900, 1500)}, []Marker{}},
		{"two sounds, the second one covers the end", []Stretch{st(0, 1000), st(3000, 4000)}, []Sound{snd(100, 200), snd(950, 1100)}, pair(1000, 3000)},
		{
			"a pause in each of two gaps",
			[]Stretch{st(0, 1000), st(2000, 3000), st(5000, 6000)},
			[]Sound{snd(900, 1100), snd(2900, 3100)},
			append(pair(1000, 2000), pair(3000, 5000)...),
		},
		{
			"stretches in no order",
			[]Stretch{st(5000, 6000), st(0, 1000), st(2000, 3000)},
			[]Sound{snd(2900, 3100), snd(900, 1100)},
			append(pair(1000, 2000), pair(3000, 5000)...),
		},
		{"a typed mark during the speech counts as an own sound", []Stretch{st(0, 1000), st(3000, 4000)}, []Sound{typed}, pair(1000, 3000)},
		{"a typed mark away from the end gives none", []Stretch{st(0, 1000), st(3000, 4000)}, []Sound{{Stretch: st(500, 500), Typed: true}}, []Marker{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agent := append([]Stretch(nil), tc.agent...)
			got := deriveMarkers(agent, tc.sounds)
			if got == nil || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("markers = %#v, want %#v", got, tc.want)
			}
			if !reflect.DeepEqual(agent, append([]Stretch(nil), tc.agent...)) {
				t.Errorf("the stretches were changed: %v", agent)
			}
		})
	}
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTheTimelineWithMarkersIsTheGoldenFile(t *testing.T) {
	var base Timeline
	if err := json.Unmarshal(readFixture(t, "timeline_v1.json"), &base); err != nil {
		t.Fatal(err)
	}
	base.Markers = deriveMarkers(base.Agent, base.Sounds)
	built, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if err := json.Unmarshal(built, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(readFixture(t, "timeline_markers.json"), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("timeline = %s\nwant %v", built, want)
	}
}

func TestATimelineWrittenBeforeMarkersExistedStillReads(t *testing.T) {
	var old Timeline
	if err := json.Unmarshal(readFixture(t, "timeline_v1.json"), &old); err != nil {
		t.Fatal(err)
	}
	if !old.Settled || len(old.Agent) != 2 || len(old.Sounds) != 1 || len(old.Markers) != 0 {
		t.Errorf("old = %+v", old)
	}
}
