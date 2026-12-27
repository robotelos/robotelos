// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilitycontract_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/domain/capabilitycontract"
)

func TestLookupCalendarBusy(t *testing.T) {
	got, ok := capabilitycontract.Lookup("calendar.busy")
	if !ok {
		t.Fatal("calendar.busy has no contract")
	}
	want := capabilitycontract.Contract{
		ID: "calendar.busy", Version: "1", Kind: capabilitycontract.Read,
		Inputs:        []capabilitycontract.Input{{Name: "from", Required: true}, {Name: "to", Required: true}},
		PlannerInputs: []string{"on"},
		Outputs:       []capabilitycontract.Output{{Name: "busy"}, {Name: "busy.start"}, {Name: "busy.end"}, {Name: "day", Derived: true}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("contract = %+v, want %+v", got, want)
	}
	if !got.HasInput("from") || !got.HasInput("to") || got.HasInput("on") || got.HasInput("day") || !got.HasOutput("busy.start") || got.HasOutput("on") || !got.HasOutput("day") {
		t.Fatalf("field lookup is wrong: %+v", got)
	}
}

func TestLookupUnknownAndCallerCannotChangeTheCatalog(t *testing.T) {
	if _, ok := capabilitycontract.Lookup("mail.send"); ok {
		t.Fatal("an unknown capability has a contract")
	}
	got, _ := capabilitycontract.Lookup("calendar.busy")
	got.Inputs[0].Required = false
	got.Outputs[0].Name = "changed"
	again, _ := capabilitycontract.Lookup("calendar.busy")
	if !again.Inputs[0].Required || again.Outputs[0].Name != "busy" {
		t.Fatalf("a caller changed the catalog: %+v", again)
	}
}

func TestCheckMapping(t *testing.T) {
	c, _ := capabilitycontract.Lookup("calendar.busy")
	good := func() (map[string]string, map[string]string) {
		return map[string]string{"from": "start", "to": "end"},
			map[string]string{"busy": "events", "busy.start": "events.begin", "busy.end": "events.until"}
	}
	in, out := good()
	if err := c.CheckMapping(in, out); err != nil {
		t.Fatalf("a valid mapping was refused: %v", err)
	}
	for name, tc := range map[string]struct {
		change func(in, out map[string]string)
		want   string
	}{
		"required input unmapped":      {func(in, _ map[string]string) { delete(in, "to") }, `"to" is required`},
		"empty tool field":             {func(in, _ map[string]string) { in["to"] = "" }, `"to" is required`},
		"unknown input":                {func(in, _ map[string]string) { in["on"] = "date" }, `no input "on"`},
		"two inputs one field":         {func(in, _ map[string]string) { in["to"] = "start" }, `"start"`},
		"unknown output":               {func(_, out map[string]string) { out["free"] = "x" }, `no output "free"`},
		"derived output mapped":        {func(_, out map[string]string) { out["day"] = "d" }, `"day"`},
		"required output unmapped":     {func(_, out map[string]string) { delete(out, "busy") }, `"busy"`},
		"element field unmapped":       {func(_, out map[string]string) { delete(out, "busy.end") }, `"busy.end"`},
		"two outputs one field":        {func(_, out map[string]string) { out["busy.end"] = "events.begin" }, `"events.begin"`},
		"element not under its parent": {func(_, out map[string]string) { out["busy.start"] = "other.begin" }, `under`},
		"element is the parent":        {func(_, out map[string]string) { out["busy.start"] = "events" }, `under`},
		"element trailing dot":         {func(_, out map[string]string) { out["busy.start"] = "events." }, `empty segment`},
		"element double dot":           {func(_, out map[string]string) { out["busy.start"] = "events..begin" }, `empty segment`},
		"output leading dot":           {func(_, out map[string]string) { out["busy"] = ".events" }, `empty segment`},
		"output trailing dot":          {func(_, out map[string]string) { out["busy"] = "events." }, `empty segment`},
		"input leading dot":            {func(in, _ map[string]string) { in["from"] = ".start" }, `empty segment`},
		"input trailing dot":           {func(in, _ map[string]string) { in["from"] = "start." }, `empty segment`},
		"input double dot":             {func(in, _ map[string]string) { in["from"] = "a..b" }, `empty segment`},
	} {
		in, out := good()
		tc.change(in, out)
		err := c.CheckMapping(in, out)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want one with %q", name, err, tc.want)
		}
	}
}
