// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"testing"
	"time"
)

func TestAWatchConditionComparesTypedValuesAndNeverReadsWords(t *testing.T) {
	num := func(op, v string) Watch { return Watch{Field: "price", Op: op, Value: json.RawMessage(v)} }
	for _, tc := range []struct {
		w      Watch
		result string
		want   bool
		err    bool
	}{
		{num(WatchLT, "800"), `{"price": 799.99}`, true, false},
		{num(WatchLT, "800"), `{"price": 800}`, false, false},
		{num(WatchLTE, "800"), `{"price": 800}`, true, false},
		{num(WatchGT, "10"), `{"price": 11}`, true, false},
		{num(WatchGTE, "10"), `{"price": 9.9}`, false, false},
		{Watch{Field: "status", Op: WatchEQ, Value: json.RawMessage(`"confirmed"`)}, `{"status":"confirmed"}`, true, false},
		{Watch{Field: "status", Op: WatchNE, Value: json.RawMessage(`"confirmed"`)}, `{"status":"cancelled"}`, true, false},
		{num(WatchLT, "800"), `{"price": "cheap"}`, false, true}, // a word is not a number: unreadable, not "no"
		{num(WatchLT, "800"), `{"cost": 1}`, false, true},        // the field is missing
		{num(WatchLT, "800"), `<html>799</html>`, false, true},   // a page is not a result
	} {
		got, err := tc.w.Holds(json.RawMessage(tc.result))
		if (err != nil) != tc.err || got != tc.want {
			t.Errorf("%s %s %s on %s: got %v, %v; want %v, error %v", tc.w.Field, tc.w.Op, tc.w.Value, tc.result, got, err, tc.want, tc.err)
		}
	}
}

func TestAWatchNeedsAHorizonInRangeAPeriodAboveTheFloorAndACapabilityThatOnlyReads(t *testing.T) {
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	read := &CapabilityDef{Kind: KindQuery, Outputs: []string{"price"}}
	act := &CapabilityDef{Kind: KindAction, Outputs: []string{"price"}}
	ok := Watch{EverySeconds: 60, Until: "2030-01-31T00:00:00Z", Field: "price", Op: WatchLT, Value: json.RawMessage(`800`)}
	if got := ok.issues(read, now); len(got) != 0 {
		t.Fatalf("a good watch has issues %v", got)
	}
	mut := func(f func(*Watch)) Watch { w := ok; f(&w); return w }
	for name, tc := range map[string]struct {
		w    Watch
		def  *CapabilityDef
		want Code
	}{
		"no horizon":              {mut(func(w *Watch) { w.Until = "" }), read, CodeWatchHorizon},
		"horizon in the past":     {mut(func(w *Watch) { w.Until = "2029-12-31T00:00:00Z" }), read, CodeWatchHorizon},
		"horizon too far":         {mut(func(w *Watch) { w.Until = "2032-01-01T00:00:00Z" }), read, CodeWatchHorizon},
		"period under floor":      {mut(func(w *Watch) { w.EverySeconds = 0 }), read, CodeWatch},
		"unknown operator":        {mut(func(w *Watch) { w.Op = "like" }), read, CodeWatch},
		"value not a number":      {mut(func(w *Watch) { w.Value = json.RawMessage(`"cheap"`) }), read, CodeWatch},
		"an action":               {ok, act, CodeWatch},
		"field not returned":      {mut(func(w *Watch) { w.Field = "stock" }), read, CodeWatch},
		"pure wait with a period": {Watch{EverySeconds: 5, Until: "2030-01-02T00:00:00Z"}, nil, CodeWatch},
	} {
		found := false
		for _, c := range tc.w.issues(tc.def, now) {
			found = found || c == tc.want
		}
		if !found {
			t.Errorf("%s: want %s", name, tc.want)
		}
	}
	if got := (Watch{Until: "2030-01-02T00:00:00Z"}).issues(nil, now); len(got) != 0 {
		t.Errorf("a pure wait to a time in range has issues %v", got)
	}
}
