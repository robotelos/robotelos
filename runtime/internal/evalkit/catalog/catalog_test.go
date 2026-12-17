// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package catalog_test

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/catalog"
)

// all50 is a manifest that is valid except for what a test changes: S1 to S50, all pending.
func all50(t *testing.T, edit func(es []catalog.Entry) []catalog.Entry) []byte {
	t.Helper()
	var es []catalog.Entry
	for _, id := range catalog.ScenarioIDs() {
		es = append(es, catalog.Entry{ID: id, Mechanism: "walking-skeleton", Status: catalog.Pending})
	}
	if edit != nil {
		es = edit(es)
	}
	raw, err := catalog.Encode(catalog.Catalog{Entries: es})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestAManifestWithEveryScenarioPending(t *testing.T) {
	c, err := catalog.Parse(all50(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Entries) != 50 {
		t.Fatalf("entries: %d", len(c.Entries))
	}
	if got := c.Specs("smoke"); len(got) != 0 {
		t.Fatalf("nothing is built, so nothing is selected: %v", got)
	}
}

func TestAManifestThatBreaksARuleIsRefusedAndSaysWhich(t *testing.T) {
	built := func(e catalog.Entry) func([]catalog.Entry) []catalog.Entry {
		return func(es []catalog.Entry) []catalog.Entry { es[0] = e; return es }
	}
	cases := []struct {
		name string
		edit func([]catalog.Entry) []catalog.Entry
		want string
	}{
		{"missing scenario", func(es []catalog.Entry) []catalog.Entry { return es[1:] }, "S1 is missing"},
		{"duplicate id", func(es []catalog.Entry) []catalog.Entry { return append(es, es[0]) }, "duplicate id S1"},
		{"unknown mechanism", func(es []catalog.Entry) []catalog.Entry { es[0].Mechanism = "magic"; return es }, `mechanism "magic"`},
		{"unknown status", func(es []catalog.Entry) []catalog.Entry { es[0].Status = "done"; return es }, `status "done"`},
		{"built without evidence", built(catalog.Entry{ID: "S1", Mechanism: "walking-skeleton", Status: catalog.Built}), "built, so it needs a go test or a spec"},
		{"pending with a test", built(catalog.Entry{ID: "S1", Mechanism: "walking-skeleton", Status: catalog.Pending, GoTests: []string{"TestX"}}), "pending, so it has no tests or specs"},
		{"pending in a tier", built(catalog.Entry{ID: "S1", Mechanism: "walking-skeleton", Status: catalog.Pending, Tiers: []string{"smoke"}}), "pending, so it is in no tier"},
		{"unknown tier", built(catalog.Entry{ID: "S1", Mechanism: "walking-skeleton", Status: catalog.Built, GoTests: []string{"TestX"}, Tiers: []string{"nightly"}}), `tier "nightly"`},
		{"in process without reason", built(catalog.Entry{ID: "S1", Mechanism: "walking-skeleton", Status: catalog.InProcessOnly, GoTests: []string{"TestX"}}), "needs a reason"},
		{"in process with a spec", built(catalog.Entry{ID: "S1", Mechanism: "walking-skeleton", Status: catalog.InProcessOnly, Reason: "crash", GoTests: []string{"TestX"}, Specs: []string{"a.json"}}), "in process only, so it has no spec"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := catalog.Parse(all50(t, tc.edit))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want an error with %q, got %v", tc.want, err)
			}
		})
	}
}

func TestTheSelectionOfATierIsTheSpecsOfBuiltEntriesInIt(t *testing.T) {
	raw := all50(t, func(es []catalog.Entry) []catalog.Entry {
		es[0] = catalog.Entry{ID: "S1", Mechanism: "walking-skeleton", Status: catalog.Built, Tiers: []string{"smoke", "full"}, Specs: []string{"b.json", "a.json"}}
		es[1] = catalog.Entry{ID: "S2", Mechanism: "goal-lifecycle", Status: catalog.Built, Tiers: []string{"full"}, Specs: []string{"c.json"}}
		es[2] = catalog.Entry{ID: "S3", Mechanism: "goal-lifecycle", Status: catalog.Built, Tiers: []string{"smoke"}, GoTests: []string{"TestS3"}}
		return es
	})
	c, err := catalog.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.Specs("smoke"), ","); got != "a.json,b.json" {
		t.Fatalf("smoke: %q (sorted, only entries with specs)", got)
	}
	if got := strings.Join(c.Specs("full"), ","); got != "a.json,b.json,c.json" {
		t.Fatalf("full: %q", got)
	}
}

// The committed manifest is checked against what exists: every referenced spec decodes, every
// referenced test is a function of the scenario package, every test named for a scenario and every
// spec file is accounted for.
func TestTheCommittedCatalogMatchesTheSpecsAndTestsThatExist(t *testing.T) {
	raw, err := os.ReadFile("testdata/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	c, err := catalog.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if errs := c.Verify(os.DirFS(repo.Path(t, "runtime", "internal"))); len(errs) > 0 {
		for _, e := range errs {
			t.Error(e)
		}
	}
	if len(c.Specs("smoke")) == 0 {
		t.Error("the smoke tier selects no spec")
	}
}

func TestVerifyNamesWhatIsMissing(t *testing.T) {
	raw := all50(t, func(es []catalog.Entry) []catalog.Entry {
		es[0] = catalog.Entry{ID: "S1", Mechanism: "walking-skeleton", Status: catalog.Built, GoTests: []string{"TestNoSuchThing"}, Specs: []string{"evalkit/e2e/testdata/specs/nope.json"}}
		return es
	})
	c, err := catalog.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, e := range c.Verify(os.DirFS(repo.Path(t, "runtime", "internal"))) {
		all = append(all, e.Error())
	}
	joined := strings.Join(all, "\n")
	for _, want := range []string{"TestNoSuchThing", "nope.json", "TestS1_RequestBecomesAnAchievedGoal is not in the catalog", "chat-greeting.json is not in the catalog"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
}

func TestVerifyDoesNotTakeAPersonaForASpec(t *testing.T) {
	root := fstest.MapFS{"evalkit/e2e/testdata/specs/personas/p.json": {Data: []byte(`{"name":"P"}`)}}
	for _, err := range (catalog.Catalog{}).Verify(root) {
		t.Error(err)
	}
}
