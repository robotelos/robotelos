// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/robotelos/robotelos/protocol/protocoltest/telephony"
)

// A case must not change its meaning or disappear unnoticed, because a profile
// would then ask for less.
func TestCatalogHasExactlyTheseCases(t *testing.T) {
	catalog, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Version != 1 {
		t.Errorf("version = %d", catalog.Version)
	}
	var got []string
	cases := casesOf(catalog, "ims-isc-as-proxy")
	for _, source := range catalog.Sources {
		if slices.ContainsFunc(cases, func(item telephony.CatalogCase) bool { return item.Source == source.ID }) {
			got = append(got, fmt.Sprintf("%s: %s, %s, %s", source.ID, source.Document, source.Version, source.State))
		}
	}
	for _, item := range cases {
		got = append(got, fmt.Sprintf("%s %s %s %s %s %s: %s", item.ID, item.Profile, item.Level, item.Observer, item.Source, item.Clause, item.Asserts))
	}
	want := []string{
		"ts-24-229: ETSI TS 124 229 (3GPP TS 24.229), V19.7.0 (2026-08), read",
		"rfc-3261: RFC 3261, June 2002, read",
		"isc-own-route-removed ims-isc-as-proxy mandatory next-hop ts-24-229 5.7.4: The forwarded request no longer has the entry of the Application Server at the top of Route.",
		"isc-routed-by-next-route ims-isc-as-proxy mandatory next-hop ts-24-229 5.7.4: The request goes to the server in the Route entry that follows the entry of the Application Server.",
		"isc-other-routes-kept ims-isc-as-proxy mandatory next-hop rfc-3261 16.6 item 1: If the next Route entry has the lr parameter, the entries after the entry of the Application Server arrive unchanged and in the same order.",
		"isc-no-fork ims-isc-as-proxy mandatory next-hop ts-24-229 5.7.4: A request with no-fork in Request-Disposition leaves the Application Server for one destination only.",
		"isc-ims-body-kept ims-isc-as-proxy mandatory next-hop ts-24-229 5.7.4: The IMS XML body of a received request is in the forwarded request, with the same content.",
		"isc-ims-body-kept-in-response ims-isc-as-proxy mandatory sender ts-24-229 5.7.4: The IMS XML body of a received response is in the forwarded response, with the same content.",
		"isc-request-orig-ioi-replaced ims-isc-as-proxy mandatory next-hop ts-24-229 5.7.4: The forwarded request has a type 3 orig-ioi that names the provider of the Application Server, and the received orig-ioi is gone.",
		"isc-request-orig-ioi-without-received ims-isc-as-proxy mandatory next-hop ts-24-229 5.7.4: A request that arrives without an orig-ioi leaves with a type 3 orig-ioi that names the provider of the Application Server.",
		"isc-request-no-term-ioi ims-isc-as-proxy mandatory next-hop ts-24-229 5.7.4: The forwarded request has no type 3 term-ioi.",
		"isc-response-orig-ioi-restored ims-isc-as-proxy mandatory sender ts-24-229 5.7.4: A forwarded 180, 200 and 486 have the orig-ioi that came with the request, whatever orig-ioi the response had.",
		"isc-response-term-ioi-own ims-isc-as-proxy mandatory sender ts-24-229 5.7.4: A forwarded 180, 200 and 486 have a type 3 term-ioi that names the provider of the Application Server, and a received term-ioi is gone.",
		"isc-response-without-received-ioi ims-isc-as-proxy mandatory sender ts-24-229 5.7.4: If the request had no orig-ioi, a forwarded 180, 200 and 486 have none either, and still have the type 3 term-ioi of the Application Server's provider.",
		"isc-charging-id-kept ims-isc-as-proxy mandatory both ts-24-229 5.7.1.2: The icid-value of an initial or standalone request is in the forwarded request and in the forwarded 180, 200 and 486.",
		"isc-charging-addresses-kept ims-isc-as-proxy mandatory next-hop ts-24-229 5.7.1.2: The P-Charging-Function-Addresses of an initial or standalone request are in the forwarded request.",
		"isc-fe-identifier ims-isc-as-proxy optional next-hop ts-24-229 5.7.4: If local policy asks for it, P-Charging-Vector of the forwarded request has an fe-identifier with the address or identifier and the application identifier of the Application Server.",
		"isc-logme ims-isc-as-proxy optional product-log ts-24-229 5.7.4: If local policy asks for it, the Application Server logs a request when Session-ID of the request or of its response has the logme parameter.",
	}
	if !slices.Equal(got, want) {
		t.Errorf("catalog:\ngot  %q\nwant %q", got, want)
	}
}

// One case for each call of the IMS lab except its control: 18 that it judges and 2 that stay open.
func TestOrdinaryCallsAreExactlyTheseCases(t *testing.T) {
	catalog, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, item := range casesOf(catalog, "ims-ordinary-calls") {
		got = append(got, fmt.Sprintf("%s %s %s: %s", item.ID, item.Source, item.Clause, item.Asserts))
		if item.Level != telephony.Mandatory || item.Observer != telephony.ObserverBothPhones {
			t.Errorf("%s is %s and seen at %s", item.ID, item.Level, item.Observer)
		}
	}
	want := []string{
		"call-busy-originating ts-24-229 5.4.3.2 item 5: An INVITE by a subscriber with a rule for the Application Server reaches the callee once, the server passes it on for the side of the caller, and the caller receives the 486 of the callee.",
		"call-busy-terminating ts-24-229 5.4.3.3 item 4: An INVITE to a subscriber with a rule for the Application Server reaches the callee once, the server passes it on for the side of the callee, and the caller receives the 486 of the callee.",
		"call-busy-no-rule ts-24-229 5.4.3.2 item 7: An INVITE that no rule matches reaches the callee once and without the Via entry of the Application Server, the server counts no call setup, and the caller receives the 486 of the callee.",
		"call-as-stopped-originating ts-24-229 5.4.3.2: The core sends the stopped Application Server an INVITE by a subscriber whose rule lets the call continue, and it still reaches the callee once and without the server's Via entry, and the caller receives the 486 of the callee.",
		"call-as-refusing-originating ts-24-229 5.4.3.2: The Application Server answers 500 to an INVITE by a subscriber whose rule lets the call continue, and it still reaches the callee once and without the server's Via entry, and the caller receives the 486 of the callee.",
		"call-answered-originating-caller-hangs-up rfc-3261 16.6 item 4: The caller hangs up an answered call by a subscriber: the callee receives one INVITE, the Application Server passes on only the INVITE and its answers, and the ACK and the BYE arrive without its Via entry, as our decision D2 wants.",
		"call-answered-originating-callee-hangs-up rfc-3261 16.6 item 4: The callee hangs up an answered call by a subscriber: the callee receives one INVITE, the Application Server passes on only the INVITE and its answers, and the ACK and the BYE arrive without its Via entry, as our decision D2 wants.",
		"call-answered-terminating-caller-hangs-up rfc-3261 16.6 item 4: The caller hangs up an answered call to a subscriber: the callee receives one INVITE, the Application Server passes on only the INVITE and its answers, and the ACK and the BYE arrive without its Via entry, as our decision D2 wants.",
		"call-answered-terminating-callee-hangs-up rfc-3261 16.6 item 4: The callee hangs up an answered call to a subscriber: the callee receives one INVITE, the Application Server passes on only the INVITE and its answers, and the ACK and the BYE arrive without its Via entry, as our decision D2 wants.",
		"call-answered-both-subscribers-caller-hangs-up rfc-3261 16.6 item 4: The caller hangs up an answered call between two subscribers: the callee receives one INVITE, which the Application Server passed on once for each side, and the ACK and the BYE arrive without its Via entry, as our decision D2 wants.",
		"call-cancelled-while-ringing rfc-3261 16.11: The caller cancels a call by a subscriber while the phone rings: the Application Server passes the CANCEL on, the callee receives it, and the caller receives 487.",
		"call-as-refusing-terminating ts-24-229 5.4.3.3: The Application Server answers 500 to an INVITE to a subscriber whose rule lets the call continue, and it still reaches the callee once and without the server's Via entry, and the caller receives the 486 of the callee.",
		"call-as-stopped-terminating ts-24-229 5.4.3.3: The core sends the stopped Application Server an INVITE to a subscriber whose rule lets the call continue, and it still reaches the callee once and without the server's Via entry, and the caller receives the 486 of the callee.",
		"call-as-paused-originating ts-24-229 5.4.3.2: The core sends the paused Application Server an INVITE by a subscriber whose rule lets the call continue, and it still reaches the callee once and without the server's Via entry, and the caller receives the 486 of the callee.",
		"call-as-paused-terminating ts-24-229 5.4.3.3: The core sends the paused Application Server an INVITE to a subscriber whose rule lets the call continue, and it still reaches the callee once and without the server's Via entry, and the caller receives the 486 of the callee.",
		"call-next-service-originating ts-24-229 5.4.3.2 item 5: An INVITE by a subscriber with a later rule for a second service reaches the callee once, through the Application Server first and the second service after it, and the caller receives the 486 of the callee.",
		"call-next-service-terminating ts-24-229 5.4.3.3 item 4: An INVITE to a subscriber with a later rule for a second service reaches the callee once, through the Application Server first and the second service after it, and the caller receives the 486 of the callee.",
		"call-next-service-only ts-24-229 5.4.3.2 item 5: An INVITE by a subscriber whose only rule for calls by it names the second service reaches the callee once and through that service, the Application Server counts no call setup, and the caller receives the 486 of the callee.",
		"call-callee-answers-503 ts-24-229 5.4.3.2: Recorded, not judged yet: how many INVITEs a callee that answers 503 receives, which of them came through the Application Server, and which final status the caller receives.",
		"call-as-restarted-while-ringing rfc-3261 16.11: Recorded, not judged yet: whether a call is connected when the Application Server is killed and started again while the phone rings, and which final status the caller receives.",
	}
	if !slices.Equal(got, want) {
		t.Errorf("cases:\ngot  %q\nwant %q", got, want)
	}
}

// The lab keeps its own list of the cases, in scripts/robotelos_ims_lab_result.py. Its test makes this file from that
// list and compares every byte, so the list, the form of the file and the catalog cannot drift apart.
func TestTheFileOfTheLabHoldsExactlyTheCasesOfTheCatalog(t *testing.T) {
	catalog, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Open("../../../scripts/testdata/ims-lab/telephony-run.json")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	run, err := telephony.ReadRun(file)
	if err != nil {
		t.Fatal(err)
	}
	if run.Catalog != catalog.Version {
		t.Errorf("the file is for catalog version %d, not %d", run.Catalog, catalog.Version)
	}
	open := []string{"call-as-restarted-while-ringing", "call-callee-answers-503"}
	var judged []string
	for _, item := range casesOf(catalog, "ims-ordinary-calls") {
		if !slices.Contains(open, item.ID) {
			judged = append(judged, item.ID)
		}
	}
	slices.Sort(judged)
	if len(run.Cases) != len(judged)+len(open) {
		t.Errorf("the file has %d cases, the catalog has %d", len(run.Cases), len(judged)+len(open))
	}
	verdict, err := telephony.GradeProfile(run, catalog, "ims-ordinary-calls")
	if err != nil {
		t.Fatal(err)
	}
	if verdict.Status() != telephony.StatusIncomplete ||
		!slices.Equal(verdict.IncompleteBecause, []telephony.IncompleteReason{telephony.IncompleteOpen}) {
		t.Errorf("status = %s because of %v", verdict.Status(), verdict.IncompleteBecause)
	}
	if !slices.Equal(verdict.Pass, judged) || !slices.Equal(verdict.Open, open) {
		t.Errorf("pass = %q, open = %q\nwant %q and %q", verdict.Pass, verdict.Open, judged, open)
	}
}

func casesOf(catalog telephony.Catalog, profile string) []telephony.CatalogCase {
	return slices.DeleteFunc(slices.Clone(catalog.Cases), func(item telephony.CatalogCase) bool { return item.Profile != profile })
}

// Each profile belongs to the place that can show it: a wire test cannot stand for a call over a core, and the other
// way round.
func TestProfilesAllowOnlyTheseEnvironments(t *testing.T) {
	catalog, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, profile := range catalog.Profiles {
		got = append(got, fmt.Sprintf("%s %v", profile.ID, profile.Environments))
	}
	want := []string{"ims-isc-as-proxy [standalone operator]", "sip-stateless-proxy [standalone operator]", "ims-ordinary-calls [ims-lab]"}
	if !slices.Equal(got, want) {
		t.Errorf("profiles = %q, want %q", got, want)
	}
}

// A deviation makes a restricted verdict tolerate a failure. It comes only
// together with the test that has shown the failure: TestProduct in ims/compat.
func TestExactlyTheseDeviationsAreListed(t *testing.T) {
	catalog, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	const issue = "robotelos/robotelos#620"
	want := []telephony.Deviation{
		{Case: "sip-cc-pr-mp-rq-v-002", Clause: "5.3.3.1.1.1", Issue: issue, Observation: "483-at-core"},
		{Case: "sip-cc-pr-mp-rq-v-005", Clause: "5.3.3.1.1.1", Issue: issue, Observation: "own-route-only-500-at-core"},
		{Case: "sip-cc-pr-mp-rq-v-006", Clause: "5.3.3.1.1.1", Issue: issue, Observation: "500-at-core"},
		{Case: "sip-cc-pr-mp-rs-v-001", Clause: "5.3.3.1.2.1", Issue: issue, Observation: "forwarded-to-core"},
	}
	if !slices.Equal(catalog.Deviations, want) {
		t.Errorf("deviations:\ngot  %+v\nwant %+v", catalog.Deviations, want)
	}
}
