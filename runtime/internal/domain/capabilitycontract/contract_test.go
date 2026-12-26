// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilitycontract_test

import (
	"reflect"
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
		Inputs:  []capabilitycontract.Input{{Name: "on", Required: true}},
		Outputs: []capabilitycontract.Output{{Name: "busy"}, {Name: "busy.start"}, {Name: "busy.end"}, {Name: "day"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("contract = %+v, want %+v", got, want)
	}
	if !got.HasInput("on") || got.HasInput("day") || !got.HasOutput("busy.start") || got.HasOutput("on") {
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
