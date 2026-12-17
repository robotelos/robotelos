// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"fmt"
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

func casesOf(catalog telephony.Catalog, profile string) []telephony.CatalogCase {
	return slices.DeleteFunc(slices.Clone(catalog.Cases), func(item telephony.CatalogCase) bool { return item.Profile != profile })
}

func TestProfilesAllowOnlyStandaloneAndOperator(t *testing.T) {
	catalog, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, profile := range catalog.Profiles {
		got = append(got, fmt.Sprintf("%s %v", profile.ID, profile.Environments))
	}
	want := []string{"ims-isc-as-proxy [standalone operator]", "sip-stateless-proxy [standalone operator]"}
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
