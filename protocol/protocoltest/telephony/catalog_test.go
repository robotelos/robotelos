// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package telephony

import (
	"encoding/json"
	"strings"
	"testing"
)

// testCatalog is synthetic. It has one profile with a case of each level and a
// known deviation, and a second profile.
func testCatalog() Catalog {
	return Catalog{
		Version: 3,
		Sources: []Source{
			{ID: "read-doc", Document: "Example 1", Version: "V1", State: SourceRead},
			{ID: "new-doc", Document: "Example 2", Version: "V2", State: SourceUnverified},
		},
		Profiles: []CatalogProfile{
			{ID: "proxy", Environments: []Environment{Standalone, IMSLab, Operator}},
			{ID: "media", Environments: []Environment{NativeLab}},
		},
		PICS: []PICSItem{
			{ID: "A.77/1.1", Status: PICSOptional, Source: "read-doc", Declared: new(true)},
			{ID: "A.77/1.2", Status: PICSOptional, Source: "read-doc", Declared: new(false)},
			{ID: "A.79/4.14/sending", Status: PICSMandatory, Source: "read-doc", Declared: new(false)},
		},
		Cases: []CatalogCase{
			{ID: "forward", Profile: "proxy", Level: Mandatory, Source: "read-doc", Clause: "16.11", ETSIPurpose: "EX_PR_001", Asserts: "The peer sees the required behavior.", Observer: ObserverNextHop},
			{ID: "reject", Profile: "proxy", Level: Mandatory, Source: "read-doc", Clause: "16.3 item 5", Asserts: "The peer sees the required behavior.", Observer: ObserverSender},
			{ID: "options", Profile: "proxy", Level: Recommended, Source: "read-doc", Clause: "11", Asserts: "The peer sees the required behavior.", Observer: ObserverBoth},
			{ID: "hints", Profile: "proxy", Level: Optional, Source: "read-doc", Clause: "A.2", Asserts: "The peer sees the required behavior.", Observer: ObserverProductLog},
			{ID: "audio", Profile: "media", Level: Mandatory, Source: "read-doc", Clause: "5", Asserts: "The peer sees the required behavior.", Observer: ObserverAddressedPeer},
		},
		Excluded: []ExcludedPurpose{
			{Purpose: "EX_PR_900", Reason: ExcludedVoid, Source: "read-doc"},
			{Purpose: "EX_PR_901", Reason: ExcludedPICS, PICS: "A.77/1.2", Source: "read-doc"},
		},
		Deviations: []Deviation{
			{Case: "reject", Clause: "16.3 item 5", Issue: "example/repo#7", Observation: "passes-on"},
		},
	}
}

func encode(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func wantError(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v, want one with %q", err, want)
	}
}

func TestReadCatalogKeepsAValidCatalog(t *testing.T) {
	want := encode(t, testCatalog())
	got, err := ReadCatalog(strings.NewReader(want))
	if err != nil || encode(t, got) != want {
		t.Fatalf("ReadCatalog = %+v, %v", got, err)
	}
}

// Each broken catalog is refused by the reader and by GradeProfile, which can
// get a catalog that no reader has seen.
func TestInvalidCatalogIsRefused(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*Catalog)
		want   string
	}{
		{"no version", func(c *Catalog) { c.Version = 0 }, "version must be a positive number"},
		{"source id", func(c *Catalog) { c.Sources[0].ID = "Read" }, `invalid source id "Read"`},
		{"duplicate source", func(c *Catalog) { c.Sources[1].ID = "read-doc" }, `duplicate source id "read-doc"`},
		{"source state", func(c *Catalog) { c.Sources[0].State = "skimmed" }, `source "read-doc" has the unknown state "skimmed"`},
		{"profile id", func(c *Catalog) { c.Profiles[0].ID = "-proxy" }, `invalid profile id "-proxy"`},
		{"duplicate profile", func(c *Catalog) { c.Profiles[1].ID = "proxy" }, `duplicate profile id "proxy"`},
		{"no environment", func(c *Catalog) { c.Profiles[0].Environments = []Environment{} }, `profile "proxy" allows no environment`},
		{"unknown environment", func(c *Catalog) { c.Profiles[0].Environments[0] = "laptop" }, `profile "proxy" allows the unknown environment "laptop"`},
		{"case id", func(c *Catalog) { c.Cases[0].ID = "for_ward" }, `invalid case id "for_ward"`},
		{"case id with line end", func(c *Catalog) { c.Cases[0].ID = "forward\n" }, `invalid case id "forward\n"`},
		{"case id too long", func(c *Catalog) { c.Cases[0].ID = strings.Repeat("a", 65) }, "invalid case id"},
		{"duplicate case", func(c *Catalog) { c.Cases[1].ID = "forward" }, `duplicate case id "forward"`},
		{"case level", func(c *Catalog) { c.Cases[0].Level = "nice" }, `case "forward" has the unknown level "nice"`},
		{"case profile", func(c *Catalog) { c.Cases[0].Profile = "none" }, `case "forward" names the unknown profile "none"`},
		{"case source", func(c *Catalog) { c.Cases[0].Source = "none" }, `case "forward" names the unknown source "none"`},
		{"case clause", func(c *Catalog) { c.Cases[0].Clause = "§5" }, `case "forward" has the invalid clause "§5"`},
		{"case clause too long", func(c *Catalog) { c.Cases[0].Clause = strings.Repeat("1", 41) }, `case "forward" has the invalid clause`},
		{"purpose too long", func(c *Catalog) { c.Cases[0].ETSIPurpose = strings.Repeat("A", 65) }, "invalid ETSI purpose"},
		{"case purpose", func(c *Catalog) { c.Cases[0].ETSIPurpose = "ex-1" }, `invalid ETSI purpose "ex-1"`},
		{"assertion too short", func(c *Catalog) { c.Cases[0].Asserts = "It works." }, `case "forward" has an invalid assertion`},
		{"assertion too long", func(c *Catalog) { c.Cases[0].Asserts = strings.Repeat("a", 301) }, `case "forward" has an invalid assertion`},
		{"assertion with two lines", func(c *Catalog) { c.Cases[0].Asserts = "The first line.\nThe second line." }, `case "forward" has an invalid assertion`},
		{"case observer", func(c *Catalog) { c.Cases[0].Observer = "tester" }, `case "forward" has the unknown observer "tester"`},
		{"profile without mandatory case", func(c *Catalog) { c.Cases[4].Level = Recommended }, `profile "media" has no mandatory case`},
		{"purpose in two cases", func(c *Catalog) { c.Cases[1].ETSIPurpose = "EX_PR_001" }, `ETSI purpose "EX_PR_001" is used more than once`},
		{"purpose in case and exclusion", func(c *Catalog) { c.Excluded[0].Purpose = "EX_PR_001" }, `ETSI purpose "EX_PR_001" is used more than once`},
		{"purpose excluded twice", func(c *Catalog) { c.Excluded[1].Purpose = "EX_PR_900" }, `ETSI purpose "EX_PR_900" is used more than once`},
		{"excluded purpose", func(c *Catalog) { c.Excluded[0].Purpose = "EX PR" }, `invalid ETSI purpose "EX PR"`},
		{"PICS id in lower case", func(c *Catalog) { c.PICS[0].ID = "a.77/1" }, `invalid PICS item id "a.77/1"`},
		{"PICS id with space", func(c *Catalog) { c.PICS[0].ID = "A.77 1" }, `invalid PICS item id "A.77 1"`},
		{"PICS id after other text", func(c *Catalog) { c.PICS[0].ID = " A.77/1" }, `invalid PICS item id " A.77/1"`},
		{"PICS id with line end", func(c *Catalog) { c.PICS[0].ID = "A.77/1\n" }, `invalid PICS item id "A.77/1\n"`},
		{"PICS id too long", func(c *Catalog) { c.PICS[0].ID = strings.Repeat("A", 65) }, "invalid PICS item id"},
		{"PICS item source", func(c *Catalog) { c.PICS[0].Source = "none" }, `PICS item "A.77/1.1" names the unknown source "none"`},
		{"exclusion source", func(c *Catalog) { c.Excluded[0].Source = "none" }, `excluded ETSI purpose "EX_PR_900" names the unknown source "none"`},
		{"void exclusion with unverified source", func(c *Catalog) { c.Excluded[0].Source = "new-doc" }, `ETSI purpose "EX_PR_900" is excluded, but nobody has read its source "new-doc"`},
		{"PICS exclusion with unverified source", func(c *Catalog) { c.Excluded[1].Source = "new-doc" }, `ETSI purpose "EX_PR_901" is excluded, but nobody has read its source "new-doc"`},
		{"exclusion with unverified PICS item", func(c *Catalog) { c.PICS[1].Source = "new-doc" }, `ETSI purpose "EX_PR_901" is excluded, but nobody has read the source "new-doc" of PICS item "A.77/1.2"`},
		{"duplicate PICS item", func(c *Catalog) { c.PICS[0].ID = "A.77/1.2" }, `duplicate PICS item id "A.77/1.2"`},
		{"PICS item without answer", func(c *Catalog) { c.PICS[1].Declared = nil }, `PICS item "A.77/1.2" does not say whether it is declared`},
		{"PICS status", func(c *Catalog) { c.PICS[1].Status = "conditional" }, `PICS item "A.77/1.2" has the unknown status "conditional"`},
		{"exclusion reason", func(c *Catalog) { c.Excluded[0].Reason = "later" }, `ETSI purpose "EX_PR_900" has the unknown exclusion reason "later"`},
		{"void names PICS item", func(c *Catalog) { c.Excluded[0].PICS = "A.77/1.2" }, `void ETSI purpose "EX_PR_900" must not name a PICS item`},
		{"exclusion without PICS item", func(c *Catalog) { c.Excluded[1].PICS = "" }, `excluded ETSI purpose "EX_PR_901" names the unknown PICS item ""`},
		{"exclusion with unknown PICS item", func(c *Catalog) { c.Excluded[1].PICS = "none" }, `excluded ETSI purpose "EX_PR_901" names the unknown PICS item "none"`},
		{"exclusion with declared PICS item", func(c *Catalog) { c.Excluded[1].PICS = "A.77/1.1" }, `ETSI purpose "EX_PR_901" is excluded, but PICS item "A.77/1.1" is declared`},
		{"exclusion with mandatory PICS item", func(c *Catalog) { c.Excluded[1].PICS = "A.79/4.14/sending" }, `ETSI purpose "EX_PR_901" is excluded, but PICS item "A.79/4.14/sending" is mandatory in the standard`},
		{"deviation of unknown case", func(c *Catalog) { c.Deviations[0].Case = "none" }, `deviation names the unknown case "none"`},
		{"deviation of recommended case", func(c *Catalog) { c.Deviations[0].Case = "options" }, `deviation names case "options", which is not mandatory`},
		{"two deviations", func(c *Catalog) { c.Deviations = append(c.Deviations, c.Deviations[0]) }, `case "reject" has more than one deviation`},
		{"deviation clause", func(c *Catalog) { c.Deviations[0].Clause = "item 5" }, `deviation of case "reject" has the invalid clause "item 5"`},
		{"deviation issue", func(c *Catalog) { c.Deviations[0].Issue = "#7" }, `deviation of case "reject" has the invalid issue "#7"`},
		{"deviation issue zero", func(c *Catalog) { c.Deviations[0].Issue = "example/repo#0" }, `deviation of case "reject" has the invalid issue "example/repo#0"`},
		{"deviation observation", func(c *Catalog) { c.Deviations[0].Observation = "passes on" }, `deviation of case "reject" has the invalid observation "passes on"`},
		{"reserved observation", func(c *Catalog) { c.Deviations[0].Observation = "conflicting-records" }, `deviation of case "reject" uses the reserved observation "conflicting-records"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			catalog := testCatalog()
			test.change(&catalog)
			_, err := ReadCatalog(strings.NewReader(encode(t, catalog)))
			wantError(t, err, test.want)
			_, err = GradeProfile(testRun(), catalog, "proxy")
			wantError(t, err, test.want)
		})
	}
}

// In memory a missing value is an empty string.
func TestGradeProfileRefusesACatalogWithMissingValues(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*Catalog)
		want   string
	}{
		{"document", func(c *Catalog) { c.Sources[0].Document = "" }, `source "read-doc" needs a document and a version`},
		{"version", func(c *Catalog) { c.Sources[0].Version = "" }, `source "read-doc" needs a document and a version`},
		{"assertion", func(c *Catalog) { c.Cases[0].Asserts = "" }, `case "forward" has an invalid assertion`},
		{"observer", func(c *Catalog) { c.Cases[0].Observer = "" }, `case "forward" has the unknown observer ""`},
		{"PICS item source", func(c *Catalog) { c.PICS[0].Source = "" }, `PICS item "A.77/1.1" names the unknown source ""`},
		{"exclusion source", func(c *Catalog) { c.Excluded[0].Source = "" }, `excluded ETSI purpose "EX_PR_900" names the unknown source ""`},
	} {
		t.Run(test.name, func(t *testing.T) {
			catalog := testCatalog()
			test.change(&catalog)
			_, err := GradeProfile(testRun(), catalog, "proxy")
			wantError(t, err, test.want)
		})
	}
}

// Only an exclusion needs a source that somebody has read.
func TestUnusedPICSItemMayHaveAnUnverifiedSource(t *testing.T) {
	catalog := testCatalog()
	catalog.PICS[0].Source = "new-doc"
	if _, err := ReadCatalog(strings.NewReader(encode(t, catalog))); err != nil {
		t.Error(err)
	}
}

func TestThePhonesOfACallAreObservers(t *testing.T) {
	for _, observer := range []Observer{"calling-phone", "called-phone", "both-phones"} {
		catalog := testCatalog()
		catalog.Cases[0].Observer = observer
		if _, err := ReadCatalog(strings.NewReader(encode(t, catalog))); err != nil {
			t.Errorf("%s: %v", observer, err)
		}
	}
}

func TestReadCatalogIsStrict(t *testing.T) {
	valid := encode(t, testCatalog())
	for _, test := range []struct{ name, raw, want string }{
		{"not JSON", "catalog", "read telephony catalog: decode JSON"},
		{"unknown field", strings.Replace(valid, `"level"`, `"applies":false,"level"`, 1), `unknown field "applies"`},
		{"no assertion", strings.Replace(valid, `"asserts":"The peer sees the required behavior.",`, "", 1), `case "forward" has an invalid assertion`},
		{"no observer", strings.Replace(valid, `"observer":"next-hop",`, "", 1), `case "forward" has the unknown observer ""`},
		{"duplicate key", strings.Replace(valid, `"declared":true`, `"declared":true,"Declared":false`, 1), `duplicate key "Declared"`},
		{"null", strings.Replace(valid, `"declared":false`, `"declared":null`, 1), "null and empty strings are not allowed"},
		{"trailing data", valid + " {}", "trailing data after the JSON object"},
		{"too large", valid + strings.Repeat(" ", 1<<20), "input exceeds 1048576 bytes"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := ReadCatalog(strings.NewReader(test.raw))
			wantError(t, err, test.want)
		})
	}
	if _, err := ReadCatalog(strings.NewReader(valid + strings.Repeat(" ", 1<<20-len(valid)))); err != nil {
		t.Errorf("a catalog of exactly 1 MiB is refused: %v", err)
	}
}
