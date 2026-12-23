// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
)

func reminderDef() CapabilityDef {
	return CapabilityDef{
		ID: "reminder.create", Version: "1",
		Description: "Creates a reminder for the user at a local date and time.",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"text", "at"},
			"properties": map[string]any{
				"text": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 200.0},
				"at":   map[string]any{"type": "string", "format": "local-date-time"},
			},
		},
		Outputs:   []string{"status", "reminder_id"},
		Outcome:   &Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"created"`)},
		Kind:      KindAction,
		RetrySafe: true,
	}
}

func restaurantDef() CapabilityDef {
	return CapabilityDef{
		ID: "restaurant.book", Version: "2",
		Description: "Books a table.",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"party_size"},
			"properties": map[string]any{"party_size": map[string]any{"type": "integer", "minimum": 1.0, "maximum": 12.0}},
		},
		Outputs: []string{"status", "reservation_id"},
		Outcome: &Outcome{Field: "reservation_id", Op: "exists"},
		Kind:    KindAction,
	}
}

func TestARegistryLooksCapabilitiesUpAndListsThemInOrder(t *testing.T) {
	r, err := NewRegistry(restaurantDef(), reminderDef())
	if err != nil {
		t.Fatal(err)
	}
	if d, ok := r.Lookup("reminder.create"); !ok || d.Version != "1" {
		t.Errorf("lookup: %v %v", d, ok)
	}
	if _, ok := r.Lookup("nothing"); ok {
		t.Error("an unknown id must not be found")
	}
	var ids []string
	for _, d := range r.List() {
		ids = append(ids, d.ID)
	}
	if !slices.Equal(ids, []string{"reminder.create", "restaurant.book"}) {
		t.Errorf("the list must be sorted by id whatever the order of registration: %v", ids)
	}
	// The list is a copy: changing it must not change the registry.
	r.List()[0].ID = "x"
	if r.List()[0].ID != "reminder.create" {
		t.Error("List handed out the registry's own storage")
	}
}

func TestTheDigestDependsOnTheContentAndNotOnTheOrder(t *testing.T) {
	a, _ := NewRegistry(restaurantDef(), reminderDef())
	b, _ := NewRegistry(reminderDef(), restaurantDef())
	if a.Digest() == "" || a.Digest() != b.Digest() || !strings.HasPrefix(a.Digest(), "sha256:") {
		t.Fatalf("the digest must be stable under the order of registration: %q %q", a.Digest(), b.Digest())
	}
	for name, mutate := range map[string]func(*CapabilityDef){
		"description": func(d *CapabilityDef) { d.Description = "Creates a different reminder." },
		"version":     func(d *CapabilityDef) { d.Version = "2" },
		"retry-safe":  func(d *CapabilityDef) { d.RetrySafe = false },
		"kind":        func(d *CapabilityDef) { d.Kind = KindQuery },
		"outcome":     func(d *CapabilityDef) { d.Outcome = &Outcome{Field: "reminder_id", Op: "exists"} },
		"schema": func(d *CapabilityDef) {
			d.InputSchema["properties"].(map[string]any)["text"].(map[string]any)["maxLength"] = 100.0
		},
	} {
		d := reminderDef()
		mutate(&d)
		c, err := NewRegistry(restaurantDef(), d)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if c.Digest() == a.Digest() {
			t.Errorf("a change of the %s must change the digest", name)
		}
	}
}

func TestARegistryRefusesAnEntryThatCouldNotBePlannedWith(t *testing.T) {
	cases := map[string]func(*CapabilityDef){
		"an id with capitals":            func(d *CapabilityDef) { d.ID = "Reminder.Create" },
		"an empty id":                    func(d *CapabilityDef) { d.ID = "" },
		"no version":                     func(d *CapabilityDef) { d.Version = "" },
		"no description":                 func(d *CapabilityDef) { d.Description = "" },
		"a description that is too long": func(d *CapabilityDef) { d.Description = strings.Repeat("x", 301) },
		"no input schema":                func(d *CapabilityDef) { d.InputSchema = nil },
		"a schema outside the profile": func(d *CapabilityDef) {
			d.InputSchema = map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"$ref": "#/x"}}}
		},
		"no outcome":                      func(d *CapabilityDef) { d.Outcome = nil },
		"an outcome on an unknown output": func(d *CapabilityDef) { d.Outcome = &Outcome{Field: "nope", Op: "exists"} },
		"an unknown operator":             func(d *CapabilityDef) { d.Outcome = &Outcome{Field: "status", Op: "greater"} },
		"equals without a value":          func(d *CapabilityDef) { d.Outcome = &Outcome{Field: "status", Op: "equals"} },
		"exists with a value": func(d *CapabilityDef) {
			d.Outcome = &Outcome{Field: "status", Op: "exists", Value: json.RawMessage(`1`)}
		},
		"an invalid outcome value": func(d *CapabilityDef) {
			d.Outcome = &Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`{`)}
		},
		"no kind":         func(d *CapabilityDef) { d.Kind = "" },
		"an unknown kind": func(d *CapabilityDef) { d.Kind = "READ" },
		"no outputs":      func(d *CapabilityDef) { d.Outputs = nil },
	}
	for name, mutate := range cases {
		d := reminderDef()
		mutate(&d)
		_, err := NewRegistry(d)
		if err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
	// The error names the capability, so that its author knows which entry is wrong.
	d := reminderDef()
	d.Description = ""
	if _, err := NewRegistry(d); err == nil || !strings.Contains(err.Error(), "reminder.create") {
		t.Errorf("the error must name the capability: %v", err)
	}
	if _, err := NewRegistry(reminderDef(), reminderDef()); err == nil {
		t.Error("two entries with one id must be refused")
	}
	if _, err := NewRegistry(); err == nil {
		t.Error("an empty registry plans nothing and must be refused")
	}
}

// The registry is the catalog the planner validates against.
func TestARegistryIsACatalog(t *testing.T) {
	r, err := NewRegistry(reminderDef())
	if err != nil {
		t.Fatal(err)
	}
	var _ Catalog = r
}

// Some outputs are for the system, not for the person: an identifier of a row. The catalog entry
// says which, so that they are never shown to the narrator.
func TestInternalOutputsAreMarkedInTheCatalogEntryAndMustBeOutputs(t *testing.T) {
	d := reminderDef()
	d.Internal = []string{"reminder_id"}
	r, err := NewRegistry(d)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := r.Lookup("reminder.create")
	if len(got.Internal) != 1 || got.Internal[0] != "reminder_id" {
		t.Errorf("%+v", got.Internal)
	}
	plain, _ := NewRegistry(reminderDef())
	if plain.Digest() == r.Digest() {
		t.Error("marking an output internal changes the entry and so its digest")
	}
	d.Internal = []string{"nothing"}
	if _, err := NewRegistry(d); err == nil {
		t.Error("an internal output that the capability does not have must be refused")
	}
	d.Internal = []string{"status"}
	if _, err := NewRegistry(d); err == nil {
		t.Error("the output that the outcome reads cannot be internal: the Goal would be judged on what nobody may see")
	}
}

// bookDef and cancelDef are a booking and the capability that cancels it: the cancel takes the id the booking returned.
func bookDef() CapabilityDef {
	d := restaurantDef()
	d.ID = "table.book"
	return d
}

func cancelDef() CapabilityDef {
	return CapabilityDef{
		ID: "table.cancel", Version: "1", Description: "Cancels a table.",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"reservation_id"},
			"properties": map[string]any{"reservation_id": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 100.0}},
		},
		Outputs:    []string{"status", "reservation_id"},
		Outcome:    &Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"cancelled"`)},
		Kind:       KindAction,
		Supersedes: []Supersede{{Capability: "table.book", Field: "reservation_id"}},
	}
}

// A capability that declares what it supersedes is accepted when the declaration can be read: the superseded capability is in the
// registry, and the field is an input of the superseding one and an output of the superseded one.
func TestARegistryAcceptsAWellFormedSupersedeDeclarationAndFindsTheSuperseders(t *testing.T) {
	r, err := NewRegistry(bookDef(), cancelDef(), reminderDef())
	if err != nil {
		t.Fatal(err)
	}
	got := Superseders(r, "table.book")
	if len(got) != 1 || got[0].ID != "table.cancel" {
		t.Errorf("superseders of table.book = %v, want table.cancel", got)
	}
	if got := Superseders(r, "reminder.create"); len(got) != 0 {
		t.Errorf("nothing supersedes a reminder: %v", got)
	}
	// No declaration, no change of the digest: a catalog that declares nothing digests as it did before the field existed.
	plain, _ := NewRegistry(bookDef())
	if d, _ := plain.Lookup("table.book"); len(d.Supersedes) != 0 {
		t.Errorf("a capability that declares nothing has no supersedes: %v", d.Supersedes)
	}
}

func TestARegistryRefusesASupersedeDeclarationThatCannotBeRead(t *testing.T) {
	with := func(s ...Supersede) CapabilityDef { d := cancelDef(); d.Supersedes = s; return d }
	selfLoop := with(Supersede{Capability: "table.cancel", Field: "reservation_id"})
	noInputField := with(Supersede{Capability: "table.book", Field: "missing_field"})
	emptyField := with(Supersede{Capability: "table.book", Field: ""})
	notAnOutput := func() CapabilityDef { b := bookDef(); b.Outputs = []string{"status"}; return b }()
	cases := map[string][]CapabilityDef{
		"an unknown capability": {with(Supersede{Capability: "table.nowhere", Field: "reservation_id"})},
		"itself":                {selfLoop, bookDef()},
		"an empty field":        {emptyField, bookDef()},
		"a field that is no input of the superseding capability": {noInputField, bookDef()},
		"a field that is no output of the superseded capability": {cancelDef(), notAnOutput},
		"a cycle": {cancelDef(), func() CapabilityDef {
			b := bookDef()
			b.InputSchema = map[string]any{
				"type": "object", "additionalProperties": false,
				"properties": map[string]any{"reservation_id": map[string]any{"type": "string", "maxLength": 10.0}},
			}
			b.Supersedes = []Supersede{{Capability: "table.cancel", Field: "reservation_id"}}
			return b
		}()},
	}
	for name, defs := range cases {
		if _, err := NewRegistry(defs...); err == nil {
			t.Errorf("%s: the registry accepted the declaration", name)
		}
	}
}

// A span is declared by the capability's owner: on an output the capability has, that the person may see, with a start, and an end
// apart from it or none (a point in time).
func TestSpansMustNameAVisibleOutputWithAStart(t *testing.T) {
	d := reminderDef()
	for _, good := range []Span{{Start: "from", End: "to"}, {Start: "due"}, {Start: "when.from", End: "when.to", Label: "what", Holder: "machine"}} {
		d.Spans = map[string]Span{"status": good}
		if _, err := NewRegistry(d); err != nil {
			t.Fatalf("a good span %+v is taken: %v", good, err)
		}
	}
	for name, sp := range map[string]map[string]Span{
		"not an output": {"nothing": {Start: "from", End: "to"}},
		"no start":      {"status": {End: "to"}},
		"one member":    {"status": {Start: "at", End: "at"}},
	} {
		d.Spans = sp
		if _, err := NewRegistry(d); err == nil {
			t.Errorf("%s: taken, want it refused", name)
		}
	}
	d.Spans = map[string]Span{"reminder_id": {Start: "from", End: "to"}}
	d.Internal = []string{"reminder_id"}
	if _, err := NewRegistry(d); err == nil {
		t.Error("an internal span is refused: the person is told about it")
	}
}

// News names visible outputs and the members that make an entry the same.
func TestNewsNamesVisibleOutputsAndTheMembersOfAnEntry(t *testing.T) {
	d := reminderDef()
	d.Outputs = append(d.Outputs, "items", "hidden")
	d.Internal = append(d.Internal, "hidden")
	d.News = &News{Outputs: []string{"items"}, Key: []string{"title", "when.day"}}
	if _, err := NewRegistry(d); err != nil {
		t.Fatalf("good news is refused: %v", err)
	}
	for name, n := range map[string]News{
		"not an output":  {Outputs: []string{"nothing"}, Key: []string{"title"}},
		"internal":       {Outputs: []string{"hidden"}, Key: []string{"title"}},
		"no outputs":     {Key: []string{"title"}},
		"no key":         {Outputs: []string{"items"}},
		"an empty key":   {Outputs: []string{"items"}, Key: []string{" "}},
		"too many parts": {Outputs: []string{"items"}, Key: []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m"}},
	} {
		d.News = &n
		if _, err := NewRegistry(d); err == nil {
			t.Errorf("%s: taken, want it refused", name)
		}
	}
}

// A presentation names a widget there is, shows an output the person may see, and says what fills it.
func TestAPresentationNamesAWidgetAndAVisibleOutput(t *testing.T) {
	d := reminderDef()
	d.Outputs = append(d.Outputs, "items", "hidden")
	d.Internal = append(d.Internal, "hidden")
	for _, good := range []Presentation{
		{Widget: WidgetList, From: "items", Title: "name"},
		{Widget: WidgetList, From: "items", Title: "name", Details: []string{"when"}, Status: "state", Icons: map[string]string{"ON": "play"}},
		{Widget: WidgetTable, From: "items", Details: []string{"a", "b"}},
	} {
		d.Presents = &good
		if _, err := NewRegistry(d); err != nil {
			t.Fatalf("a good presentation %+v is refused: %v", good, err)
		}
	}
	for name, p := range map[string]Presentation{
		"items named by nothing":  {Widget: WidgetList, From: "items", Title: "name", Refs: "nothing"},
		"shown identifiers":       {Widget: WidgetList, From: "items", Title: "name", Refs: "items"},
		"a button by no refs":     {Widget: WidgetList, From: "items", Title: "name", Actions: []WidgetAction{{ID: "stop", Icon: "stop", Capability: "x", Ref: "id"}}},
		"a ref made twice":        {Widget: WidgetList, From: "items", Title: "name", Refs: "hidden", Actions: []WidgetAction{{ID: "stop", Icon: "stop", Capability: "x", Ref: "id", Input: map[string]string{"id": "name"}}}},
		"an unknown widget":       {Widget: "chart", From: "items", Title: "name"},
		"not an output":           {Widget: WidgetList, From: "nothing", Title: "name"},
		"an internal output":      {Widget: WidgetList, From: "hidden", Title: "name"},
		"a list without a title":  {Widget: WidgetList, From: "items", Details: []string{"when"}},
		"a table without columns": {Widget: WidgetTable, From: "items"},
		"a table with a title":    {Widget: WidgetTable, From: "items", Title: "name", Details: []string{"a"}},
		"a table with a status":   {Widget: WidgetTable, From: "items", Status: "state", Details: []string{"a"}},
		"icons without a status":  {Widget: WidgetList, From: "items", Title: "name", Icons: map[string]string{"ON": "play"}},
		"an unknown icon":         {Widget: WidgetList, From: "items", Title: "name", Status: "state", Icons: map[string]string{"ON": "rocket"}},
		"an icon for no status":   {Widget: WidgetList, From: "items", Title: "name", Status: "state", Icons: map[string]string{"": "play"}},
		"too many details":        {Widget: WidgetTable, From: "items", Details: []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}},
		"too many icons": {Widget: WidgetList, From: "items", Title: "name", Status: "state", Icons: map[string]string{
			"a": "play", "b": "play", "c": "play", "d": "play", "e": "play", "f": "play", "g": "play", "h": "play", "i": "play",
			"j": "play", "k": "play", "l": "play", "m": "play", "n": "play", "o": "play", "p": "play", "q": "play",
		}},
	} {
		d.Presents = &p
		if _, err := NewRegistry(d); err == nil {
			t.Errorf("%s: taken, want it refused", name)
		}
	}
	// A capability whose id is too long for a surface id has no widget.
	d.ID = "reminder." + strings.Repeat("x", 90)
	d.Presents = &Presentation{Widget: WidgetList, From: "items", Title: "name"}
	if _, err := NewRegistry(d); err == nil {
		t.Error("a presentation whose surface id the protocol refuses is taken")
	}
	d.Presents = &Presentation{Widget: WidgetTable, From: "items", Details: []string{"a", "b", "c", "d", "e", "f", "g", "h"}}
	d.ID = "reminder.set"
	if _, err := NewRegistry(d); err != nil {
		t.Errorf("eight details: %v", err)
	}
}

// The buttons of a list are checked with it: a form of id, an icon of the catalog, an input made from members, a status that picks
// them, and, where the registry holds the capability a button calls, inputs that it takes. A button is never the capability that reads
// the widget.
func TestAWidgetsButtonsAreChecked(t *testing.T) {
	list := reminderDef()
	list.ID, list.Outputs = "reminder.list", append(list.Outputs, "items")
	act := reminderDef()
	act.ID = "reminder.drop"
	act.InputSchema = map[string]any{"type": "object", "additionalProperties": false, "required": []any{"which"}, "properties": map[string]any{"which": map[string]any{"type": "string"}, "note": map[string]any{"type": "string"}}}
	button := func(tune func(*WidgetAction)) *Presentation {
		a := WidgetAction{ID: "drop", Icon: "close", Capability: "reminder.drop", Input: map[string]string{"which": "name"}, When: []string{"ON"}}
		if tune != nil {
			tune(&a)
		}
		return &Presentation{Widget: WidgetList, From: "items", Title: "name", Status: "state", Actions: []WidgetAction{a}}
	}
	list.Presents = button(nil)
	if _, err := NewRegistry(list, act); err != nil {
		t.Fatalf("a good button is refused: %v", err)
	}
	if _, err := NewRegistry(list); err != nil {
		t.Errorf("a registry without the button's capability refuses the widget: %v", err)
	}
	silent := act
	silent.Outcome = nil
	if _, err := NewRegistry(list, silent); err == nil {
		t.Error("a button whose capability promises no outcome is taken")
	}
	for name, p := range map[string]*Presentation{
		"an id of upper case":        button(func(a *WidgetAction) { a.ID = "Drop" }),
		"an id with a dash":          button(func(a *WidgetAction) { a.ID = "drop-it" }),
		"an unknown icon":            button(func(a *WidgetAction) { a.Icon = "rocket" }),
		"no capability":              button(func(a *WidgetAction) { a.Capability = "" }),
		"no input":                   button(func(a *WidgetAction) { a.Input = nil }),
		"an input from nothing":      button(func(a *WidgetAction) { a.Input = map[string]string{"which": ""} }),
		"an input it does not take":  button(func(a *WidgetAction) { a.Input = map[string]string{"what": "name"} }),
		"without an input it needs":  button(func(a *WidgetAction) { a.Input = map[string]string{"note": "name"} }),
		"an empty status":            button(func(a *WidgetAction) { a.When = []string{""} }),
		"the widget's own reader":    button(func(a *WidgetAction) { a.Capability, a.Input = "reminder.list", map[string]string{"text": "name"} }),
		"a status that is not named": func() *Presentation { p := button(nil); p.Status = ""; return p }(),
		"buttons of a table": func() *Presentation {
			p := button(nil)
			p.Widget, p.Title, p.Status, p.Details, p.Actions[0].When = WidgetTable, "", "", []string{"name"}, nil
			return p
		}(),
		"an id twice": func() *Presentation { p := button(nil); p.Actions = append(p.Actions, p.Actions[0]); return p }(),
		"four buttons": func() *Presentation {
			p := button(nil)
			for _, id := range []string{"a", "b", "c"} {
				a := p.Actions[0]
				a.ID = id
				p.Actions = append(p.Actions, a)
			}
			return p
		}(),
	} {
		list.Presents = p
		if _, err := NewRegistry(list, act); err == nil {
			t.Errorf("%s: taken, want it refused", name)
		}
	}
}

// An input that only the system fills is optional and asked of nobody; the model's schema and what is told of a step leave it out; and only
// a button's identifier fills it.
func TestAnInternalInputIsForTheSystemOnly(t *testing.T) {
	stop := reminderDef()
	stop.ID, stop.InternalInputs = "things.stop", []string{"ref"}
	stop.InputSchema = map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
		"name": map[string]any{"type": "string"}, "ref": map[string]any{"type": "string"},
	}}
	list := reminderDef()
	list.ID, list.Kind, list.Outputs, list.Internal = "things.list", KindQuery, []string{"status", "items", "refs"}, []string{"refs"}
	button := func(a WidgetAction) *Presentation {
		a.ID, a.Icon, a.Capability = "stop", "stop", "things.stop"
		return &Presentation{Widget: WidgetList, From: "items", Refs: "refs", Title: "name", Actions: []WidgetAction{a}}
	}
	list.Presents = button(WidgetAction{Ref: "ref"})
	if _, err := NewRegistry(stop, list); err != nil {
		t.Fatal(err)
	}
	if props := ModelInputSchema(stop)["properties"].(map[string]any); props["ref"] != nil || props["name"] == nil {
		t.Errorf("the model is shown %v", props)
	}
	if stop.InputSchema["properties"].(map[string]any)["ref"] == nil {
		t.Error("the capability's own schema was changed")
	}
	if got := string(stop.ShownInput(json.RawMessage(`{"name":"Lathe","ref":"id_1"}`))); got != `{"name":"Lathe"}` {
		t.Errorf("a person is told %s", got)
	}
	for name, a := range map[string]WidgetAction{
		"an identifier for an ordinary input": {Ref: "name"},
		"an internal input from a member":     {Input: map[string]string{"ref": "name"}},
	} {
		list.Presents = button(a)
		if _, err := NewRegistry(stop, list); err == nil {
			t.Errorf("%s is taken", name)
		}
	}
	for name, change := range map[string]func(*CapabilityDef){
		"no input": func(d *CapabilityDef) { d.InternalInputs = []string{"nothing"} },
		"required": func(d *CapabilityDef) {
			d.InputSchema = maps.Clone(d.InputSchema)
			d.InputSchema["required"] = []any{"ref"}
		},
		"one asked for": func(d *CapabilityDef) { d.Askable = []string{"ref"} },
	} {
		d := stop
		change(&d)
		if _, err := NewRegistry(d); err == nil {
			t.Errorf("an internal input that is %s is taken", name)
		}
	}
}

// An output may be optional only when nothing rests on it: neither the outcome nor the type of another step's input.
func TestAnOptionalOutputIsOneThatNothingRestsOn(t *testing.T) {
	d := reminderDef()
	d.Outputs = append(slices.Clone(d.Outputs), "note")
	d.OptionalOutputs = []string{"note"}
	if _, err := NewRegistry(d); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*CapabilityDef){
		"no output":             func(d *CapabilityDef) { d.OptionalOutputs = []string{"nothing"} },
		"read by the outcome":   func(d *CapabilityDef) { d.OptionalOutputs = []string{d.Outcome.Field} },
		"the type of something": func(d *CapabilityDef) { d.OutputTypes = map[string]PortType{"note": {Type: "note"}} },
	} {
		bad := d
		change(&bad)
		if _, err := NewRegistry(bad); err == nil || !strings.Contains(err.Error(), "optional output") {
			t.Errorf("an optional output that is %s: %v", name, err)
		}
	}
}
