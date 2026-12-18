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
		got, err := tc.w.Holds(json.RawMessage(tc.result), nil)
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

func TestWhatALateWakeUpMeansIsAskedOnlyOfAWaitAndOnlyInWordsThatAreBuilt(t *testing.T) {
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	until := now.Add(time.Hour).Format(time.RFC3339)
	read := &CapabilityDef{Kind: KindQuery, Outputs: []string{"price"}}
	poll := Watch{Until: until, EverySeconds: 5, Field: "price", Op: WatchLT, Value: json.RawMessage("800")}
	for name, tc := range map[string]struct {
		w    Watch
		want bool // valid
	}{
		"act":                      {Watch{Until: until, OnMiss: WatchMissAct}, true},
		"skip with a lateness":     {Watch{Until: until, OnMiss: WatchMissSkip, LateAfterSeconds: 30}, true},
		"skip with none allowed":   {Watch{Until: until, OnMiss: WatchMissSkip}, true},
		"nothing said":             {Watch{Until: until}, true},
		"ask is not built":         {Watch{Until: until, OnMiss: "ask"}, false},
		"an unknown word":          {Watch{Until: until, OnMiss: "later"}, false},
		"lateness without skip":    {Watch{Until: until, LateAfterSeconds: 30}, false},
		"lateness with act":        {Watch{Until: until, OnMiss: WatchMissAct, LateAfterSeconds: 30}, false},
		"negative lateness":        {Watch{Until: until, OnMiss: WatchMissSkip, LateAfterSeconds: -1}, false},
		"on a watch that reads":    {withMiss(poll, WatchMissSkip), false},
		"a watch that reads as is": {poll, true},
	} {
		got := len(tc.w.issues(read, now)) == 0
		if got != tc.want {
			t.Errorf("%s: valid %v, want %v (%v)", name, got, tc.want, tc.w.issues(read, now))
		}
	}
}

func withMiss(w Watch, onMiss string) Watch { w.OnMiss = onMiss; return w }

// A watch is not about prices. It asks of any typed field of any read: a number, a flag, a word, a member of a list, a thing that
// appears or goes, a value that is no longer what it was.
func TestAWatchConditionIsGenericOverPathsPresenceListsChoicesAndChange(t *testing.T) {
	w := func(field, op, value string) Watch {
		out := Watch{Field: field, Op: op}
		if value != "" {
			out.Value = json.RawMessage(value)
		}
		return out
	}
	shirt := `{"colours":["blue","red"],"stock":{"red":{"available":true,"left":3},"blue":{"available":false,"left":0}},"status":"open","note":null}`
	for _, tc := range []struct {
		name   string
		w      Watch
		result string
		first  string
		want   bool
		err    bool
	}{
		{"a nested flag", w("stock.red.available", WatchEQ, "true"), shirt, "", true, false},
		{"a nested flag that is off", w("stock.blue.available", WatchEQ, "true"), shirt, "", false, false},
		{"a nested number", w("stock.red.left", WatchGTE, "3"), shirt, "", true, false},
		{"an element of a list", w("colours", WatchContains, `"red"`), shirt, "", true, false},
		{"an element that is not in the list", w("colours", WatchContains, `"green"`), shirt, "", false, false},
		{"a word within a word", w("status", WatchContains, `"pen"`), shirt, "", true, false},
		{"one of several", w("status", WatchIn, `["open","available"]`), shirt, "", true, false},
		{"none of several", w("status", WatchIn, `["closed","sold"]`), shirt, "", false, false},
		{"a thing that appears", w("stock.red", WatchExists, ""), shirt, "", true, false},
		{"a thing that is not there", w("stock.green", WatchExists, ""), shirt, "", false, false},
		{"null is not there", w("note", WatchExists, ""), shirt, "", false, false},
		{"a thing that went", w("stock.green", WatchAbsent, ""), shirt, "", true, false},
		{"an index into a list", w("colours.1", WatchEQ, `"red"`), shirt, "", true, false},
		{"changed from the first reading", w("status", WatchChanged, ""), `{"status":"sold"}`, `{"status":"open"}`, true, false},
		{"not changed from the first reading", w("status", WatchChanged, ""), `{"status":"open"}`, `{"status":"open"}`, false, false},
		{"the first reading has nothing to change from", w("status", WatchChanged, ""), `{"status":"open"}`, "", false, false},
		{"a path into a number is unreadable", w("status.x", WatchEQ, `"a"`), shirt, "", false, true},
		{"a missing path is unreadable, not a no", w("stock.green.available", WatchEQ, "true"), shirt, "", false, true},
		{"contains on a number is unreadable", w("stock.red.left", WatchContains, `3`), shirt, "", false, true},
	} {
		var first json.RawMessage
		if tc.first != "" {
			first = json.RawMessage(tc.first)
		}
		got, err := tc.w.Holds(json.RawMessage(tc.result), first)
		if (err != nil) != tc.err || got != tc.want {
			t.Errorf("%s: got %v, %v; want %v, error %v", tc.name, got, err, tc.want, tc.err)
		}
	}
}

func TestAWatchConditionIsValidatedPerOperator(t *testing.T) {
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	until := now.Add(time.Hour).Format(time.RFC3339)
	read := &CapabilityDef{Kind: KindQuery, Outputs: []string{"stock", "colours", "status"}}
	mk := func(field, op, value string) Watch {
		w := Watch{Until: until, EverySeconds: 5, Field: field, Op: op}
		if value != "" {
			w.Value = json.RawMessage(value)
		}
		return w
	}
	for name, tc := range map[string]struct {
		w    Watch
		want bool
	}{
		"a path under a declared output":      {mk("stock.red.available", WatchEQ, "true"), true},
		"a path under an output not declared": {mk("secret.x", WatchEQ, "true"), false},
		"an empty segment":                    {mk("stock..x", WatchEQ, "true"), false},
		"exists needs no value":               {mk("stock.red", WatchExists, ""), true},
		"exists with a value":                 {mk("stock.red", WatchExists, "1"), false},
		"absent needs no value":               {mk("stock.red", WatchAbsent, ""), true},
		"changed needs no value":              {mk("status", WatchChanged, ""), true},
		"changed with a value":                {mk("status", WatchChanged, `"x"`), false},
		"contains a scalar":                   {mk("colours", WatchContains, `"red"`), true},
		"contains an object":                  {mk("colours", WatchContains, `{"a":1}`), false},
		"contains with no value":              {mk("colours", WatchContains, ""), false},
		"in a list":                           {mk("status", WatchIn, `["a","b"]`), true},
		"in a scalar":                         {mk("status", WatchIn, `"a"`), false},
		"in an empty list":                    {mk("status", WatchIn, `[]`), false},
		"an unknown operator":                 {mk("status", "like", `"a"`), false},
	} {
		got := len(tc.w.issues(read, now)) == 0
		if got != tc.want {
			t.Errorf("%s: valid %v, want %v (%v)", name, got, tc.want, tc.w.issues(read, now))
		}
	}
}
