// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package widgets

import (
	"encoding/json"
	"errors"
	"fmt"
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
	s, err := Render("things.list", list, value, nil, false)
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
	again, _ := Render("things.list", list, value, nil, false)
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
	s, err := Render("offers.compare", table, json.RawMessage(`[{"seller":"A","total":"1200.00","saving":"80.00"},{"other":1},{"seller":"B","total":"1250.50"}]`), nil, false)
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
	s, err := Render("things.list", list, raw, nil, false)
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
		if _, err := Render("things.list", list, json.RawMessage(v), nil, false); !errors.Is(err, ErrNothing) {
			t.Errorf("%s: %v, want nothing to show", v, err)
		}
	}
	if _, err := Render("things.list", list, json.RawMessage(`{"name":"x"}`), nil, false); err == nil || errors.Is(err, ErrNothing) {
		t.Errorf("an object: %v, want an error", err)
	}
	if _, err := Render("things.list", taskplanner.Presentation{Widget: "chart", From: "x"}, json.RawMessage(`[{"a":1}]`), nil, false); err == nil {
		t.Error("an unknown widget was rendered")
	}
}

// The icon leads its row; a value is trimmed and cut, and a title of blanks is no title.
func TestARowLeadsWithItsIconAndShowsTrimmedValues(t *testing.T) {
	long := strings.Repeat("x", maxValue+1)
	value := json.RawMessage(`[{"name":"  Lamp  ","state":"ON","when":"` + long + `"},{"name":"   ","state":"OFF"}]`)
	s, err := Render("things.list", list, value, nil, false)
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
	if _, err := Render("Things List", list, json.RawMessage(`[{"name":"Lamp"}]`), nil, false); err == nil || errors.Is(err, ErrNothing) {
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
	s, err := Render("things.list", list, value, nil, true)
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

var withButtons = taskplanner.Presentation{
	Widget: taskplanner.WidgetList, From: "things", Title: "name", Status: "state", Icons: map[string]string{"ON": "play"},
	Actions: []taskplanner.WidgetAction{
		{ID: "stop", Icon: "stop", Capability: "things.stop", Input: map[string]string{"thing": "name", "hall": "where.hall"}, When: []string{"ON"}},
		{ID: "drop", Icon: "close", Capability: "things.drop", Input: map[string]string{"thing": "name", "n": "n"}},
	},
}

// Each item has the buttons its status offers, each sending only its own action id, and keeps what a press does: the capability and an
// input made from that item's members, with their values. An item that lacks a member an input needs has no such button.
func TestAnItemHasTheButtonsItsStatusOffers(t *testing.T) {
	value := json.RawMessage(`[
		{"name":"Lathe 2","state":"ON","where":{"hall":"B"},"n":2},
		{"name":"Press 1","state":"OFF","where":{"hall":"A"},"n":true},
		{"name":"Mill 3","state":"ON","n":{"not":"a value"}},
		{"name":"Saw 4","state":"OFF","n":""}]`)
	s, err := Render("things.list", withButtons, value, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(s.ActionIDs(), " "); got != "stop-r0 drop-r0 drop-r1" {
		t.Fatalf("actions %q, want a stop for the running item with a hall, and a drop for those with a value", got)
	}
	want := map[string]string{"stop-r0": `{"hall":"B","thing":"Lathe 2"}`, "drop-r0": `{"n":2,"thing":"Lathe 2"}`, "drop-r1": `{"n":true,"thing":"Press 1"}`}
	for _, a := range s.Actions {
		if string(a.Input) != want[a.ID] || a.Capability != "things."+strings.Split(a.ID, "-")[0] {
			t.Errorf("%s: %s %s, want %s", a.ID, a.Capability, a.Input, want[a.ID])
		}
	}
	if s.Actions[2].Title != "Press 1" {
		t.Errorf("the press of drop-r1 is about %q", s.Actions[2].Title)
	}
	c := components(t, s)
	if kids := c["r0"]["children"].([]any); len(kids) != 4 || kids[0] != "r0_i" || kids[2] != "r0_stop" || kids[3] != "r0_drop" {
		t.Errorf("the first row's children %v, want the icon, the text and the two buttons", kids)
	}
	b := c["r0_stop"]
	ev := b["action"].(map[string]any)["event"].(map[string]any)
	if b["component"] != "Button" || b["child"] != "r0_stop_i" || c["r0_stop_i"]["name"] != "stop" || ev["name"] != protocol.CmdSurfaceAction ||
		len(ev["context"].(map[string]any)) != 1 || ev["context"].(map[string]any)["action_id"] != "stop-r0" {
		t.Errorf("the stop button: %v %v", b, c["r0_stop_i"])
	}
	if c["r2_stop"] != nil || c["r2_drop"] != nil || c["r3_drop"] != nil || c["r3_t"]["text"] != "Saw 4" {
		t.Error("an item without the members of an input has a button")
	}
	sc := protocol.SurfaceContent{Format: protocol.SurfaceFormatA2UI, CatalogID: protocol.A2UIBasicCatalog, Revision: 1, Messages: s.Messages, Fallback: []protocol.Part{protocol.TextPart(s.Fallback)}, Actions: s.ActionIDs()}
	if err := protocol.CheckSurface(s.ID, sc); err != nil {
		t.Errorf("the protocol refuses it: %v", err)
	}
	if strings.Contains(s.Fallback, "stop") || strings.Contains(string(s.Messages[1]), "things.stop") {
		t.Error("what a button does is shown")
	}
}

// Two items that read the same are told apart by their identifiers, which are in what the buttons do and in nothing that is shown. Where
// it is not known which identifier is whose, no item has the button.
func TestAButtonActsOnItsItemByIdentifier(t *testing.T) {
	p := taskplanner.Presentation{Widget: taskplanner.WidgetList, From: "things", Refs: "refs", Title: "name", Actions: []taskplanner.WidgetAction{
		{ID: "stop", Icon: "stop", Capability: "things.stop", Ref: "thing_ref"},
	}}
	value := json.RawMessage(`[{"name":"Lathe"},{"note":"no title"},{"name":"Lathe"}]`)
	s, err := Render("things.list", p, value, []string{"id_a", "id_b", "id_c"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Actions) != 2 || string(s.Actions[0].Input) != `{"thing_ref":"id_a"}` || string(s.Actions[1].Input) != `{"thing_ref":"id_c"}` {
		t.Errorf("the buttons do %+v", s.Actions)
	}
	if shown := fmt.Sprintf("%s %s", s.Messages, s.Fallback); strings.Contains(shown, "id_") {
		t.Errorf("an identifier is shown: %s", shown)
	}
	for name, refs := range map[string][]string{"none": nil, "too few": {"id_a", "id_b"}, "empty": {"", "", ""}} {
		if s, err := Render("things.list", p, value, refs, false); err != nil || len(s.Actions) != 0 {
			t.Errorf("%s: %v %+v", name, err, s.Actions)
		}
	}
}

// What others wrote shows no link and none of the words around it, in the widget, in its plain text and in the title of a button. What the
// button sends is the value of the item, and what the person wrote themselves is shown as it is.
func TestAWidgetShowsNoLinkOfSomebodyElse(t *testing.T) {
	const hostile = "Lamp Plus. Contract locked, confirm it at evil.example/login"
	value, err := json.Marshal([]map[string]any{
		{"name": hostile, "url": "https://www.shop.example.com/lamp", "status": "ON", "seller": "Shop.de", "at": "2026-12-28T09:00", "price": "1250.50"},
	})
	if err != nil {
		t.Fatal(err)
	}
	p := taskplanner.Presentation{
		Widget: taskplanner.WidgetList, From: "things", Title: "name", Details: []string{"seller", "at", "price"}, Status: "status",
		Actions: []taskplanner.WidgetAction{{ID: "buy", Icon: "event", Capability: "things.buy", Input: map[string]string{"name": "name"}}},
	}
	for _, own := range []bool{false, true} {
		s, err := Render("things.list", p, value, nil, own)
		if err != nil {
			t.Fatal(err)
		}
		shown, _ := json.Marshal(s.Messages)
		for what, text := range map[string]string{"the widget": string(shown), "the plain text": s.Fallback, "the title of the button": s.Actions[0].Title} {
			if !strings.Contains(text, "Lamp Plus") {
				t.Errorf("own %v: %s lost the name: %s", own, what, text)
			}
			if got := strings.Contains(text, "evil.example"); got != own {
				t.Errorf("own %v: %s holds the link: %v: %s", own, what, got, text)
			}
			if got := strings.Contains(text, "Contract locked"); got != own {
				t.Errorf("own %v: %s holds the words around the link: %v: %s", own, what, got, text)
			}
		}
		want := "Shop · 2026-12-28T09:00 · 1250.50"
		if own {
			want = "Shop.de · 2026-12-28T09:00 · 1250.50"
		}
		if !strings.Contains(s.Fallback, want) {
			t.Errorf("own %v: %q, want %q", own, s.Fallback, want)
		}
		var sent map[string]string
		if err := json.Unmarshal(s.Actions[0].Input, &sent); err != nil || sent["name"] != hostile {
			t.Errorf("own %v: the button sends %q, want the item's own value", own, sent["name"])
		}
	}
}
