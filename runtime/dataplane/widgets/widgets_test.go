// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package widgets

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// components returns the components of the rendered surface by id.
func components(t *testing.T, s Surface) map[string]map[string]any {
	t.Helper()
	var m struct {
		UpdateComponents struct {
			Components []map[string]any `json:"components"`
		} `json:"updateComponents"`
	}
	if err := json.Unmarshal(s.Messages[1], &m); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for _, c := range m.UpdateComponents.Components {
		out[c["id"].(string)] = c
	}
	return out
}

var list = taskplanner.Presentation{
	Widget: taskplanner.WidgetList, From: "things", Title: "name", Details: []string{"when", "last.at", "count"},
	Status: "state", Icons: map[string]string{"ON": "play", "OFF": "pause"},
}

// A list shows each item's title, its details below it and an icon for its status; an item without a title is left out, and so is a
// detail without a value. Every value is the result's own: no label is written.
func TestAListShowsTheResultsOwnValues(t *testing.T) {
	value := json.RawMessage(`[
		{"name":"Water the plants","when":"2027-01-02 08:00","last":{"at":"2027-01-01 08:00"},"count":3,"state":"ON"},
		{"name":"","when":"never shown"},
		{"name":"Read the meter","state":"OFF","when":["not","text"]},
		{"name":"Unknown state","state":"MAYBE"}]`)
	s, err := Render("things.list", list, value)
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != "srf_list:things.list" {
		t.Errorf("id %q", s.ID)
	}
	c := components(t, s)
	if c["r0_t"]["text"] != "Water the plants" || c["r0_d"]["text"] != "2027-01-02 08:00 · 2027-01-01 08:00 · 3" || c["r0_i"]["name"] != "play" {
		t.Errorf("first item: %v %v %v", c["r0_t"], c["r0_d"], c["r0_i"])
	}
	if c["r1_t"]["text"] != "Read the meter" || c["r1_i"]["name"] != "pause" || c["r1_d"] != nil {
		t.Errorf("an item with no detail value: %v %v %v", c["r1_t"], c["r1_i"], c["r1_d"])
	}
	if c["r2_i"] != nil || c["r2_t"]["text"] != "Unknown state" {
		t.Errorf("a status without an icon: %v", c["r2_i"])
	}
	if rows := c["rows"]["children"].([]any); len(rows) != 3 {
		t.Errorf("%d rows, want 3: the item without a title is left out", len(rows))
	}
	want := "1. Water the plants · 2027-01-02 08:00 · 2027-01-01 08:00 · 3\n2. Read the meter\n3. Unknown state"
	if s.Fallback != want {
		t.Errorf("fallback %q, want %q", s.Fallback, want)
	}
	again, _ := Render("things.list", list, value)
	if string(again.Messages[1]) != string(s.Messages[1]) {
		t.Error("the same result rendered twice differs")
	}
	sc := protocol.SurfaceContent{Format: protocol.SurfaceFormatA2UI, CatalogID: protocol.A2UIBasicCatalog, Revision: 1, Messages: s.Messages, Fallback: []protocol.Part{protocol.TextPart(s.Fallback)}}
	if err := protocol.CheckSurface(s.ID, sc); err != nil {
		t.Errorf("the protocol refuses it: %v", err)
	}
}

// A table shows the same members of each item in columns; a row with no value at all is left out.
func TestATableShowsTheSameMembersOfEachItem(t *testing.T) {
	table := taskplanner.Presentation{Widget: taskplanner.WidgetTable, From: "offers", Details: []string{"seller", "total", "saving"}}
	s, err := Render("offers.compare", table, json.RawMessage(`[{"seller":"A","total":"1200.00","saving":"80.00"},{"other":1},{"seller":"B","total":"1250.50"}]`))
	if err != nil {
		t.Fatal(err)
	}
	c := components(t, s)
	if c["r0_0"]["text"] != "A" || c["r0_1"]["text"] != "1200.00" || c["r0_2"]["text"] != "80.00" {
		t.Errorf("first row: %v %v %v", c["r0_0"], c["r0_1"], c["r0_2"])
	}
	if c["r1_0"]["text"] != "B" || c["r1_2"]["text"] != "" || c["r2_0"] != nil {
		t.Errorf("an empty row is left out and an empty cell stays: %v %v %v", c["r1_0"], c["r1_2"], c["r2_0"])
	}
	if s.Fallback != "1. A · 1200.00 · 80.00\n2. B · 1250.50" {
		t.Errorf("fallback %q", s.Fallback)
	}
}

// At most MaxItems items are shown, and a long value is cut.
func TestAWidgetIsBounded(t *testing.T) {
	items := make([]map[string]any, MaxItems+5)
	for i := range items {
		items[i] = map[string]any{"name": strings.Repeat("x", 500)}
	}
	raw, _ := json.Marshal(items)
	s, err := Render("things.list", list, raw)
	if err != nil {
		t.Fatal(err)
	}
	c := components(t, s)
	if rows := c["rows"]["children"].([]any); len(rows) != MaxItems {
		t.Errorf("%d rows, want %d", len(rows), MaxItems)
	}
	if n := len([]rune(c["r0_t"]["text"].(string))); n != maxValue {
		t.Errorf("a value of %d characters, want %d", n, maxValue)
	}
}

// A result with nothing to show has no widget, and one that is not a list is an error.
func TestAResultWithNothingToShowHasNoWidget(t *testing.T) {
	for _, v := range []string{`[]`, `[{"name":""},{"other":1}]`} {
		if _, err := Render("things.list", list, json.RawMessage(v)); !errors.Is(err, ErrNothing) {
			t.Errorf("%s: %v, want nothing to show", v, err)
		}
	}
	if _, err := Render("things.list", list, json.RawMessage(`{"name":"x"}`)); err == nil || errors.Is(err, ErrNothing) {
		t.Errorf("an object: %v, want an error", err)
	}
	if _, err := Render("things.list", taskplanner.Presentation{Widget: "chart", From: "x"}, json.RawMessage(`[{"a":1}]`)); err == nil {
		t.Error("an unknown widget was rendered")
	}
}

// The icon leads its row; a value is trimmed and cut, and a title of blanks is no title.
func TestARowLeadsWithItsIconAndShowsTrimmedValues(t *testing.T) {
	long := strings.Repeat("x", maxValue+1)
	value := json.RawMessage(`[{"name":"  Lamp  ","state":"ON","when":"` + long + `"},{"name":"   ","state":"OFF"}]`)
	s, err := Render("things.list", list, value)
	if err != nil {
		t.Fatal(err)
	}
	c := components(t, s)
	if kids := c["r0"]["children"].([]any); len(kids) != 2 || kids[0] != "r0_i" || kids[1] != "r0_c" {
		t.Errorf("the row's children %v, want the icon first", kids)
	}
	if c["r0_t"]["text"] != "Lamp" {
		t.Errorf("title %q, want it trimmed", c["r0_t"]["text"])
	}
	if d := []rune(c["r0_d"]["text"].(string)); len(d) != maxValue || d[len(d)-1] != '…' {
		t.Errorf("a long value is %d characters, want it cut to %d", len(d), maxValue)
	}
	if c["r1"] != nil {
		t.Error("an item whose title is blanks is shown")
	}
}

// A capability whose name makes no surface id has no widget: the protocol's own check refuses it.
func TestTheProtocolsCheckRefusesWhatItWouldRefuseOnTheWire(t *testing.T) {
	if _, err := Render("Things List", list, json.RawMessage(`[{"name":"Lamp"}]`)); err == nil || errors.Is(err, ErrNothing) {
		t.Errorf("rendered under an id the protocol refuses: %v", err)
	}
}

// A value is shown as it is: what would be Markdown in it (emphasis, a link, a heading, HTML, a list) is escaped, and it stays on one
// line. Numbers, dates and times are left as they are. The fallback, which is plain text, is not escaped.
func TestAValueNeverBecomesMarkup(t *testing.T) {
	value := json.RawMessage(`[
		{"name":"[Win](https://x.example) **now**","when":"2027-01-02 08:00"},
		{"name":"# Big <b>bold</b>\nsecond line","when":"-3.50"},
		{"name":"1. first","when":"- item"},
		{"name":"12.50","when":"1200.00"}]`)
	s, err := Render("things.list", list, value)
	if err != nil {
		t.Fatal(err)
	}
	c := components(t, s)
	for id, want := range map[string]string{
		"r0_t": `\[Win\](https://x.example) \*\*now\*\*`, "r0_d": "2027-01-02 08:00",
		"r1_t": `\# Big \<b\>bold\</b\> second line`, "r1_d": "-3.50",
		"r2_t": `1\. first`, "r2_d": `\- item`,
		"r3_t": "12.50", "r3_d": "1200.00",
	} {
		if got := c[id]["text"]; got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
	if c["r0_t"]["variant"] != nil || c["r0_d"]["variant"] != "caption" {
		t.Errorf("variants %v %v, want the basic catalog's body and caption", c["r0_t"]["variant"], c["r0_d"]["variant"])
	}
	if !strings.HasPrefix(s.Fallback, "1. [Win](https://x.example) **now**") || !strings.Contains(s.Fallback, "\n2. # Big <b>bold</b> second line ·") {
		t.Errorf("the fallback %q is escaped", s.Fallback)
	}
}
