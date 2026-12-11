// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"reflect"
	"testing"
)

// keptQuestion is a question that asks the time, the day and the number of people, in that order, and keeps what given holds.
func keptQuestion(t *testing.T, given string) Obligation {
	t.Helper()
	payload := `{"ask":[` +
		`{"capability":"restaurant.reserve","field":"time","reason":"MISSING","description":"the time"},` +
		`{"capability":"restaurant.reserve","field":"date","reason":"MISSING","description":"the day"},` +
		`{"capability":"restaurant.reserve","field":"party_size","reason":"MISSING","description":"how many"}],` +
		`"zone":"Europe/Berlin",` +
		`"schema":{"type":"object","properties":{"date":{"type":"string","format":"date"},"time":{"type":"string","pattern":"^[0-9]{2}:[0-9]{2}$"},"party_size":{"type":"integer"}}}`
	if given != "" {
		payload += `,"given":` + given
	}
	payload += `}`
	o := Obligation{ID: "obl_k"}
	if err := o.readPayload(payload); err != nil {
		t.Fatal(err)
	}
	return o
}

// Thursday 2026-11-26, 10:00 UTC; 22:59 UTC is a minute before midnight in Berlin.
const keptAt, beforeMidnight = "2026-11-26T10:00:00Z", "2026-11-26T22:59:00Z"

func TestKeptListsTheKeptValuesInContractFormInTheOrderAsked(t *testing.T) {
	o := keptQuestion(t, `{`+
		`"party_size":{"value":"4","at":"`+keptAt+`","trigger":"evt_1"},`+
		`"date":{"value":{"day":{"in_days":1}},"at":"`+beforeMidnight+`","trigger":"evt_1"},`+
		`"time":{"value":"20:00","at":"`+keptAt+`","trigger":"evt_2"}}`)
	want := []KeptField{
		{Field: "time", Description: "the time", Value: "20:00"},
		// "Tomorrow" said a minute before midnight is the day after that evening, not the day after the reading.
		{Field: "date", Description: "the day", Value: "2026-11-27"},
		{Field: "party_size", Description: "how many", Value: "4"},
	}
	if got := o.Kept(); !reflect.DeepEqual(got, want) {
		t.Errorf("kept %+v\nwant %+v", got, want)
	}
}

func TestKeptLeavesOutAValueThatCannotBeComposed(t *testing.T) {
	o := keptQuestion(t, `{`+
		`"date":{"value":{"time":"20:00"},"at":"`+keptAt+`","trigger":"evt_1"},`+
		`"party_size":{"value":{"people":4},"at":"`+keptAt+`","trigger":"evt_1"},`+
		`"time":{"value":"20:00","at":"`+keptAt+`","trigger":"evt_1"}}`)
	want := []KeptField{{Field: "time", Description: "the time", Value: "20:00"}}
	if got := o.Kept(); !reflect.DeepEqual(got, want) {
		t.Errorf("kept %+v, want the time alone and never the day object as it was written", got)
	}
}

func TestKeptIsEmptyWhenNothingIsKept(t *testing.T) {
	if got := keptQuestion(t, "").Kept(); len(got) != 0 {
		t.Errorf("kept %+v", got)
	}
	o := keptQuestion(t, `{"time":{"value":"20:00","at":"`+keptAt+`","trigger":"evt_1"}}`)
	o.Schema = nil // a question that keeps no contract keeps no value, and shows none
	if got := o.Kept(); len(got) != 0 {
		t.Errorf("kept without a contract: %+v", got)
	}
}
