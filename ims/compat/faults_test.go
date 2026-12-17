// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package compat

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
)

// fault is the one thing that a wrong server does wrong.
type fault string

const (
	forwardsForeignVia     fault = "forwards a response whose first Via is another server"
	forwardsForeignViaLate fault = "forwards such a response only after the marker"
	forwardsSingleVia      fault = "forwards a response with a single Via"
	comparesOnlyViaPort    fault = "compares only the port of the Via"
	comparesOnlyViaHost    fault = "compares only the host of the Via"
	keepsOwnVia            fault = "keeps its own Via in a response"
	dropsAllVias           fault = "takes every Via off a response"
	forwardsInviteAsBye    fault = "forwards an INVITE as a BYE for another user"
	forwards200As503       fault = "forwards a 200 as a 503"
	changesToTag           fault = "changes the tag in To"
	changesFrom            fault = "changes From"
	changesCallID          fault = "changes Call-ID"
	changesCSeq            fault = "changes CSeq"
	sendsTwice             fault = "sends everything twice"
	forks                  fault = "sends a request to a second destination"
	dropsRequests          fault = "drops requests"
	dropsResponses         fault = "drops responses"
	changesRequestBody     fault = "changes one byte of the body of a request"
	dropsRequestBody       fault = "drops the body of a request"
	changesResponseBody    fault = "changes one byte of the body of a response"
	dropsResponseBody      fault = "drops the body of a response"
	ignoresHopLimit        fault = "forwards at Max-Forwards 0"
	keepsMaxForwards       fault = "does not lower Max-Forwards"
	addsNoMaxForwards      fault = "does not add Max-Forwards"
	addsMaxForwards69      fault = "adds Max-Forwards 69"
	keepsOwnRoute          fault = "keeps its own Route"
	rewritesOwnRoute       fault = "keeps its own Route in another spelling"
	dropsAllRoutes         fault = "drops every Route"
	dropsLastRoute         fault = "drops a later Route"
	reordersRoutes         fault = "changes the order of the later Routes"
	ignoresRoute           fault = "sends to the Request-URI although there is a Route"

	// swallowsMarker breaks the exchange and not a case.
	swallowsMarker fault = "does not answer the first marker"
	// repeatsLastRequest breaks the exchange after the one with the request.
	repeatsLastRequest fault = "forwards a request again during the next exchange"

	// These three copy the deviations of the product.
	answersToCore  fault = "sends its answers to the core"
	respondsToCore fault = "sends responses to the core"
	wantsCoreRoute fault = "refuses a request without a Route to the core"

	// These send to the same place as the product, but something that is wrong there too.
	respondsToCoreWithOwnVia fault = "sends responses to the core and keeps its own Via"
	answersWithWrongCSeq     fault = "answers like the product, but with the CSeq of a BYE"
	answersWithoutToTag      fault = "answers like the product, but without a tag in To"
)

// rehearsal is what a wrong server gave, by case. It proves something about the tests and nothing about the product,
// so it is no telephony.Run, and its field is not exported: written as JSON it is empty.
type rehearsal struct{ observed map[string]string }

// rehearse runs all cases against the reference proxy with this fault.
func rehearse(t *testing.T, f fault) rehearsal {
	t.Helper()
	b := newBench(t)
	startReference(t, b, f)
	r := rehearsal{map[string]string{}}
	for _, c := range cases {
		observation, err := runCase(t.Context(), b, c)
		if err != nil {
			t.Fatal(err)
		}
		if observation != "" {
			r.observed[c.id] = observation
		}
	}
	if err := closingExchange(t.Context(), b, cases[len(cases)-1].id); err != nil {
		t.Fatal(err)
	}
	return r
}

// routedCases have a request that must arrive at the core.
var routedCases = []string{
	"sip-cc-pr-mp-rq-v-005", "sip-cc-pr-mp-rq-v-011", "sip-cc-pr-mp-rq-v-012", "sip-cc-pr-mp-rq-v-013", "sip-cc-pr-mp-rq-v-014",
	"isc-own-route-removed", "isc-routed-by-next-route", "isc-other-routes-kept", "isc-ims-body-kept", "isc-no-fork",
}

// all gives every id the same observation, and adds the others.
func all(ids []string, observation string, others map[string]string) map[string]string {
	result := maps.Clone(others)
	if result == nil {
		result = map[string]string{}
	}
	for _, id := range ids {
		result[id] = observation
	}
	return result
}

// everyForwarded is what all cases with a forwarded message observe when the server makes this change to it.
func everyForwarded(change string) map[string]string {
	return all(routedCases, change+"-at-core", map[string]string{
		"sip-cc-pr-mp-rq-v-006":         change + "-at-other",
		"sip-cc-pr-mp-rs-v-001":         change + "-at-other",
		"sip-cc-pr-mp-rs-v-002":         controlObservation + change + "-at-core",
		"sip-cc-pr-mp-rs-v-004":         controlObservation + change + "-at-core",
		"isc-ims-body-kept-in-response": change + "-at-core",
	})
}

// faultTable lists for each fault exactly the cases that fail, with their observation. Three faults are not
// here: dropsResponses takes away the control of two cases, see TestSilenceWithoutControlIsAnError, and swallowsMarker
// and repeatsLastRequest give an error, see TestExchangeReportsALostMarker and TestClosingExchangeSeesALateCopy.
var faultTable = map[fault]map[string]string{
	forwardsForeignVia:     {"sip-cc-pr-mp-rs-v-002": "forwarded-to-core"},
	forwardsForeignViaLate: {"sip-cc-pr-mp-rs-v-002": "forwarded-to-core"},
	forwardsSingleVia:      {"sip-cc-pr-mp-rs-v-004": "forwarded-to-core"},
	comparesOnlyViaPort:    {"sip-cc-pr-mp-rs-v-002": ownPortOnly + "forwarded-to-core"},
	comparesOnlyViaHost:    {"sip-cc-pr-mp-rs-v-002": ownHostOnly + "forwarded-to-core"},
	keepsOwnVia:            {"sip-cc-pr-mp-rs-v-001": ownViaKept + "other"},
	dropsAllVias:           {"sip-cc-pr-mp-rs-v-001": viaChanged + "other"},
	forwardsInviteAsBye: all(routedCases, "changed-start-line-at-core", map[string]string{
		"sip-cc-pr-mp-rq-v-006": "changed-start-line-at-other",
	}),
	forwards200As503: {
		"sip-cc-pr-mp-rs-v-001":         "changed-start-line-at-other",
		"sip-cc-pr-mp-rs-v-002":         controlObservation + "changed-start-line-at-core",
		"sip-cc-pr-mp-rs-v-004":         controlObservation + "changed-start-line-at-core",
		"isc-ims-body-kept-in-response": "changed-start-line-at-core",
	},
	changesToTag:  everyForwarded("changed-to-header"),
	changesFrom:   everyForwarded("changed-from-header"),
	changesCallID: everyForwarded("changed-call-id-header"),
	changesCSeq:   everyForwarded("changed-cseq-header"),
	sendsTwice: all(routedCases, "forwarded-to-core-and-forwarded-to-core", map[string]string{
		"sip-cc-pr-mp-rq-v-002":         "483-at-sender-and-483-at-sender",
		"sip-cc-pr-mp-rq-v-006":         "forwarded-to-other-and-forwarded-to-other",
		"sip-cc-pr-mp-rs-v-001":         "forwarded-to-other-and-forwarded-to-other",
		"isc-ims-body-kept-in-response": "forwarded-to-core-and-forwarded-to-core",
	}),
	forks:               all(routedCases, "forwarded-to-core-and-forwarded-to-other", nil),
	dropsRequests:       all(routedCases, dropped, map[string]string{"sip-cc-pr-mp-rq-v-006": dropped}),
	changesRequestBody:  {"isc-ims-body-kept": bodyChanged},
	dropsRequestBody:    {"isc-ims-body-kept": bodyDropped},
	changesResponseBody: {"isc-ims-body-kept-in-response": bodyChanged},
	dropsResponseBody:   {"isc-ims-body-kept-in-response": bodyDropped},
	ignoresHopLimit:     {"sip-cc-pr-mp-rq-v-002": "forwarded-to-core"},
	keepsMaxForwards:    {"sip-cc-pr-mp-rq-v-011": "max-forwards-5", "sip-cc-pr-mp-rq-v-012": "max-forwards-1"},
	addsNoMaxForwards:   {"sip-cc-pr-mp-rq-v-013": noMaxForwards, "sip-cc-pr-mp-rq-v-014": noMaxForwards},
	addsMaxForwards69:   {"sip-cc-pr-mp-rq-v-014": "max-forwards-69"},
	keepsOwnRoute:       {"sip-cc-pr-mp-rq-v-005": ownRouteKept, "isc-own-route-removed": ownRouteKept},
	rewritesOwnRoute:    {"sip-cc-pr-mp-rq-v-005": ownRouteKept, "isc-own-route-removed": ownRouteKept},
	dropsAllRoutes: {
		"sip-cc-pr-mp-rq-v-005": laterRouteDropped, "isc-own-route-removed": laterRouteDropped, "isc-other-routes-kept": laterRouteDropped,
	},
	dropsLastRoute: {"isc-other-routes-kept": laterRouteDropped},
	reordersRoutes: {"isc-other-routes-kept": laterRoutesChanged},
	ignoresRoute:   all(routedCases, "forwarded-to-other", nil),
	answersToCore:  {"sip-cc-pr-mp-rq-v-002": "483-at-core"},
	respondsToCore: {"sip-cc-pr-mp-rs-v-001": "forwarded-to-core"},
	wantsCoreRoute: {"sip-cc-pr-mp-rq-v-005": ownRouteOnly + "500-at-core", "sip-cc-pr-mp-rq-v-006": "500-at-core"},

	respondsToCoreWithOwnVia: {"sip-cc-pr-mp-rs-v-001": ownViaKept + "core"},
	answersWithWrongCSeq: {
		"sip-cc-pr-mp-rq-v-002": "changed-cseq-header-at-core",
		"sip-cc-pr-mp-rq-v-005": ownRouteOnly + "changed-cseq-header-at-core",
		"sip-cc-pr-mp-rq-v-006": "changed-cseq-header-at-core",
	},
	answersWithoutToTag: {
		"sip-cc-pr-mp-rq-v-002": "changed-to-header-at-core",
		"sip-cc-pr-mp-rq-v-005": ownRouteOnly + "changed-to-header-at-core",
		"sip-cc-pr-mp-rq-v-006": "changed-to-header-at-core",
	},
}

func TestReferencePassesEveryCase(t *testing.T) {
	t.Parallel()
	if got := rehearse(t, "").observed; len(got) != 0 {
		t.Errorf("failed cases: %v", got)
	}
}

func TestEachFaultFailsExactlyItsCases(t *testing.T) {
	t.Parallel()
	for f, want := range faultTable {
		t.Run(string(f), func(t *testing.T) {
			t.Parallel()
			if got := rehearse(t, f).observed; !maps.Equal(got, want) {
				t.Errorf("failed cases:\ngot  %v\nwant %v", got, want)
			}
		})
	}
}

// A case that no fault fails would prove nothing when it passes.
func TestFaultsCoverEveryCase(t *testing.T) {
	covered := map[string]bool{}
	for _, failed := range faultTable {
		for id := range failed {
			covered[id] = true
		}
	}
	want := caseIDs()
	slices.Sort(want)
	if got := slices.Sorted(maps.Keys(covered)); !slices.Equal(got, want) {
		t.Errorf("covered cases:\ngot  %v\nwant %v", got, want)
	}
}

// Each known failure of the product must also be shown by the one wrong server that copies it. Another fault with the
// same observation could hide behind the deviation.
func TestOnlyACopyOfTheProductMatchesADeviation(t *testing.T) {
	for _, d := range loadCatalog(t).Deviations {
		var matching []fault
		for f, failed := range faultTable {
			if failed[d.Case] == d.Observation {
				matching = append(matching, f)
			}
		}
		if len(matching) != 1 || !slices.Contains([]fault{answersToCore, respondsToCore, wantsCoreRoute}, matching[0]) {
			t.Errorf("%s with %s is shown by %q, want one copy of the product", d.Case, d.Observation, matching)
		}
	}
}

// A server that forwards no response at all must not pass the cases that expect silence.
func TestSilenceWithoutControlIsAnError(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	startReference(t, b, dropsResponses)
	for _, c := range cases {
		if c.id != "sip-cc-pr-mp-rs-v-002" && c.id != "sip-cc-pr-mp-rs-v-004" {
			continue
		}
		observation, err := runCase(t.Context(), b, c)
		if err == nil || !strings.Contains(err.Error(), "the control did not arrive") {
			t.Errorf("%s gave the result %q, error %v", c.id, observation, err)
		}
	}
}

// The last case passes, because the copy comes only after its exchange.
func TestClosingExchangeSeesALateCopy(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	startReference(t, b, repeatsLastRequest)
	last := cases[len(cases)-1]
	if observation, err := runCase(t.Context(), b, last); observation != "" || err != nil {
		t.Fatalf("%s gave the result %q, error %v", last.id, observation, err)
	}
	err := closingExchange(t.Context(), b, last.id)
	if err == nil || !strings.Contains(err.Error(), "after "+last.id) || !strings.Contains(err.Error(), "does not belong") {
		t.Errorf("error %v", err)
	}
}

func TestARehearsalCannotBeWritten(t *testing.T) {
	data, err := json.Marshal(rehearsal{map[string]string{"case": dropped}}) //nolint:staticcheck // that nothing is written is the point
	if err != nil || string(data) != "{}" {
		t.Errorf("written as %s, %v", data, err)
	}
}
