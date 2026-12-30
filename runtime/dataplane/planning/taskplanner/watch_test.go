// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"fmt"
	"strings"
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
		"a read that costs":       {ok, &CapabilityDef{Kind: KindQuery, NoWatch: true, Outputs: []string{"price"}}, CodeWatch},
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
		"skip with none allowed":   {Watch{Until: until, OnMiss: WatchMissSkip}, false}, // a wake-up is never exactly on time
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

// A reading is believed only when it is plausible: Plausible conditions, in the same language as the condition, must all hold on it.
// A reading that is not plausible is a reading that cannot be read, never an answer of yes. Two unrelated sources: a price and a stock.
func TestAReadingIsBelievedOnlyWhenItIsPlausible(t *testing.T) {
	price := Watch{
		Field: "price", Op: WatchLT, Value: json.RawMessage(`800`),
		Plausible: []Cond{{Field: "price", Op: WatchGT, Value: json.RawMessage(`0`)}},
	}
	stock := Watch{
		Field: "left", Op: WatchGTE, Value: json.RawMessage(`1`),
		Plausible: []Cond{{Field: "left", Op: WatchLTE, Value: json.RawMessage(`10000`)}, {Field: "sku", Op: WatchExists}},
	}
	for _, c := range []struct {
		name   string
		w      Watch
		result string
		holds  bool
		fails  bool
	}{
		{"a price below the threshold and above zero", price, `{"price":790}`, true, false},
		{"a price of zero is not a price", price, `{"price":0}`, false, true},
		{"a negative price is not a price", price, `{"price":-5}`, false, true},
		{"a price above the threshold is plausible and not yet", price, `{"price":900}`, false, false},
		{"stock within bounds and with its key", stock, `{"left":3,"sku":"a"}`, true, false},
		{"stock that is absurd", stock, `{"left":99999999,"sku":"a"}`, false, true},
		{"stock without the key that makes it a reading", stock, `{"left":3}`, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.w.Holds(json.RawMessage(c.result), nil)
			if (err != nil) != c.fails || got != c.holds {
				t.Fatalf("Holds = %v, %v; want %v, failure %v", got, err, c.holds, c.fails)
			}
		})
	}
}

// Confirm, FrozenAfter and Plausible are checked, and a pure wait carries none of them.
func TestTheGuardsOfAWatchAreValidated(t *testing.T) {
	def := &CapabilityDef{Kind: KindQuery, Outputs: []string{"price"}}
	base := func() Watch {
		return Watch{EverySeconds: 1, Until: "2030-01-01T00:00:00Z", Field: "price", Op: WatchLT, Value: json.RawMessage(`800`)}
	}
	now := time.Date(2029, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		mut  func(*Watch)
		ok   bool
	}{
		{"none", func(*Watch) {}, true},
		{"confirm 3", func(w *Watch) { w.Confirm = 3 }, true},
		{"confirm negative", func(w *Watch) { w.Confirm = -1 }, false},
		{"confirm beyond the bound", func(w *Watch) { w.Confirm = MaxWatchCount + 1 }, false},
		{"frozen after 5", func(w *Watch) { w.FrozenAfter = 5 }, true},
		{"confirm that frozen would cut short", func(w *Watch) { w.Confirm, w.FrozenAfter = 5, 3 }, false},
		{"confirm within what frozen allows", func(w *Watch) { w.Confirm, w.FrozenAfter = 3, 3 }, true},
		{"frozen after 1 says nothing", func(w *Watch) { w.FrozenAfter = 1 }, false},
		{"frozen negative", func(w *Watch) { w.FrozenAfter = -2 }, false},
		{"plausible on a declared field", func(w *Watch) { w.Plausible = []Cond{{Field: "price", Op: WatchGT, Value: json.RawMessage(`0`)}} }, true},
		{"plausible on an undeclared field", func(w *Watch) { w.Plausible = []Cond{{Field: "cost", Op: WatchGT, Value: json.RawMessage(`0`)}} }, false},
		{"plausible with a bad operator", func(w *Watch) { w.Plausible = []Cond{{Field: "price", Op: "near", Value: json.RawMessage(`0`)}} }, false},
		{"one key", func(w *Watch) { w.Keys = []string{"price/camera"} }, true},
		{"keys and a gap", func(w *Watch) { w.Keys, w.GapSeconds = []string{"a", "b"}, 5 }, true},
		{"an empty key", func(w *Watch) { w.Keys = []string{""} }, false},
		{"a key with a NUL", func(w *Watch) { w.Keys = []string{"a\x00b"} }, false},
		{"a key twice", func(w *Watch) { w.Keys = []string{"a", "a"} }, false},
		{"a key that is too long", func(w *Watch) { w.Keys = []string{strings.Repeat("k", MaxKeyLength+1)} }, false},
		{"too many keys", func(w *Watch) {
			for i := 0; i <= MaxWatchKeys; i++ {
				w.Keys = append(w.Keys, fmt.Sprintf("k%d", i))
			}
		}, false},
		{"a negative gap", func(w *Watch) { w.GapSeconds = -1 }, false},
		{"a gap beyond an hour", func(w *Watch) { w.GapSeconds = 3601 }, false},
		{"plausible with changed, which needs a first reading", func(w *Watch) { w.Plausible = []Cond{{Field: "price", Op: WatchChanged}} }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := base()
			c.mut(&w)
			if got := len(w.issues(def, now)) == 0; got != c.ok {
				t.Fatalf("valid = %v, want %v (%v)", got, c.ok, w.issues(def, now))
			}
		})
	}
	wait := Watch{Until: "2030-01-01T00:00:00Z", Confirm: 2}
	if len(wait.issues(nil, now)) == 0 {
		t.Fatal("a pure wait with a guard was accepted")
	}
	if len((Watch{Until: "2030-01-01T00:00:00Z", Keys: []string{"a"}}).issues(nil, now)) == 0 {
		t.Fatal("a pure wait with keys was accepted: it reads nothing that an event could bring forward")
	}
}

// Believed says whether a reading passes every plausible condition: the question the engine asks before it takes a reading as the
// first one that "changed" is measured against.
func TestAReadingIsBelievedOrNot(t *testing.T) {
	w := Watch{Field: "price", Op: WatchChanged, Plausible: []Cond{{Field: "price", Op: WatchGT, Value: json.RawMessage(`0`)}}}
	if !w.Believed(json.RawMessage(`{"price":5}`)) || w.Believed(json.RawMessage(`{"price":0}`)) || w.Believed(json.RawMessage(`{"cost":5}`)) {
		t.Fatal("Believed does not follow the plausible conditions")
	}
	if !(Watch{Field: "price", Op: WatchChanged}).Believed(json.RawMessage(`{"anything":1}`)) {
		t.Fatal("a watch with no plausible condition believes every reading")
	}
}
