// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol/protocoltest/telephony"
)

const sipProfile = "sip-stateless-proxy"

type picsEntry struct {
	id, printed string
	status      telephony.PICSStatus
	declared    bool
}

// pics is what ETSI TS 102 027-1 V4.1.1 prints for a proxy, and what the
// Application Server declares. Of the items with the same "Oa" status the standard
// asks for at least one. The table of the catalog must be equal to this one.
var pics = []picsEntry{
	{"A.77/1.1", "Oa77.01", telephony.PICSOptional, true},
	{"A.77/1.2", "Oa77.01", telephony.PICSOptional, false},
	{"A.77/1.4", "O", telephony.PICSOptional, false},
	{"A.77/3.1", "Oa77.02", telephony.PICSOptional, true},
	{"A.77/3.2", "Oa77.02", telephony.PICSOptional, false},
	{"A.77/4.1", "Oa77.03", telephony.PICSOptional, true},
	{"A.77/4.2", "Oa77.03", telephony.PICSOptional, false},
	{"A.79/4.14/sending", "O", telephony.PICSOptional, false},
	{"A.79/4.22/sending", "O", telephony.PICSOptional, false},
	{"A.81/4.14/sending", "O", telephony.PICSOptional, false},
	{"A.81/4.17/sending", "O", telephony.PICSOptional, false},
	{"A.81/4.22/sending", "O", telephony.PICSOptional, false},
	{"A.82/4.12/sending", "O", telephony.PICSOptional, false},
	{"A.82/4.14/sending", "O", telephony.PICSOptional, false},
	{"A.82/4.19/sending", "O", telephony.PICSOptional, false},
	{"A.92/1", "M", telephony.PICSMandatory, false},
	{"A.92/3", "M", telephony.PICSMandatory, false},
	{"A.105/1", "M", telephony.PICSMandatory, false},
}

// undecidedItems occur in a status line, but no decision depends on them, so the
// catalog says nothing about them.
var undecidedItems = []string{"A.77/2.1", "A.79/4.18/sending", "A.79/4.24/sending", "A.99/9"}

// misprints maps a purpose to its status line as printed and as meant.
var misprints = map[string][2]string{
	"SIP_CC_PR_TR_SE_TI_007": {"Mandator PICS: A.77/1.2", "PICS: A.77/1.2"},
	"SIP_CC_PR_MP_RS_V_041":  {"PICS: A.77/1.2 AND A.77/1.4ork", "PICS: A.77/1.2 AND A.77/1.4"},
}

var conditionPattern = regexp.MustCompile(`^A\.\d+/\d+(\.\d+)?( Status/Sending)?$`)

// derive returns the decision that follows from a status line, and for an exclusion
// the PICS item that causes it. Whatever it cannot read is an error.
func derive(status string) (decision, item string, err error) {
	switch status {
	case "Void":
		return "void", "", nil
	case "Mandatory":
		return "mandatory", "", nil
	case "Recommended":
		return "recommended", "", nil
	}
	decision = "mandatory"
	if rest, found := strings.CutPrefix(status, "Recommended AND "); found {
		decision, status = "recommended", rest
	}
	condition, found := strings.CutPrefix(status, "PICS: ")
	if !found {
		return "", "", fmt.Errorf("unknown status line %q", status)
	}
	either := strings.Contains(condition, " OR ")
	if either && strings.Contains(condition, " AND ") {
		return "", "", fmt.Errorf("status line %q mixes AND and OR", status)
	}
	separator := " AND "
	if either {
		separator = " OR "
	}
	var answers []string
	for part := range strings.SplitSeq(condition, separator) {
		if !conditionPattern.MatchString(part) {
			return "", "", fmt.Errorf("unknown PICS item %q", part)
		}
		id := strings.Replace(part, " Status/Sending", "/sending", 1)
		at := slices.IndexFunc(pics, func(entry picsEntry) bool { return entry.id == id })
		switch {
		case at < 0 && !slices.Contains(undecidedItems, id):
			return "", "", fmt.Errorf("no answer for PICS item %q", id)
		case at < 0:
			answers = append(answers, "undecided")
		case pics[at].declared:
			answers = append(answers, "declared")
		case pics[at].status == telephony.PICSMandatory:
			answers = append(answers, "gap")
		default:
			answers = append(answers, "optional")
			if item == "" {
				item = id
			}
		}
	}
	switch {
	case either && slices.Contains(answers, "declared"):
		return decision, "", nil
	case !either && item != "":
		return "excluded", item, nil
	case !either && !slices.Contains(answers, "undecided"):
		return decision, "", nil
	}
	return "", "", errors.New("the known PICS items do not decide")
}

func TestDeriveRefusesWhatItCannotRead(t *testing.T) {
	for _, status := range []string{
		"", "Mandator PICS: A.77/1.2", "Optional", "PICS: A.77/1.4ork", "PICS: A.77/1.2 AND A.77/1.4ork",
		"PICS: A.77/9", "PICS: A.99/9", "PICS: A.77/1.2 OR A.77/1.4", "PICS: A.77/1.1 AND A.77/1.2 OR A.77/1.4",
	} {
		decision, _, err := derive(status)
		if err == nil {
			t.Errorf("%q gives %q", status, decision)
		}
	}
}

// tableRows reads a tab-separated file of testdata.
func tableRows(t *testing.T, name string, columns int) [][]string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var rows [][]string
	for line := range strings.Lines(strings.ReplaceAll(string(data), "\r\n", "\n")) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		row := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		if len(row) != columns {
			t.Fatalf("%s: line %q has %d columns", name, line, len(row))
		}
		rows = append(rows, row)
	}
	return rows
}

// The counts are those of the document. A purpose that is lost or whose status line
// is changed moves one of them.
func TestPurposesHaveTheStatusLinesOfTheStandard(t *testing.T) {
	got := make(map[string]int)
	seen := make(map[string]bool)
	for _, row := range tableRows(t, "ts-102-027-2-proxy.txt", 4) {
		got[row[2]]++
		if seen[row[0]] {
			t.Errorf("%s is listed twice", row[0])
		}
		seen[row[0]] = true
	}
	want := map[string]int{
		"Mandatory":                                          90,
		"Recommended":                                        13,
		"Void":                                               5,
		"PICS: A.77/1.2":                                     42,
		"PICS: A.77/1.2 AND A.77/1.4":                        22,
		"PICS: A.77/3.2":                                     11,
		"PICS: A.77/1.4":                                     3,
		"PICS: A.92/1":                                       3,
		"PICS: A.105/1":                                      3,
		"PICS: A.77/3.2 AND A.99/9":                          1,
		"PICS: A.79/4.14 Status/Sending":                     1,
		"PICS: A.79/4.22 Status/Sending":                     1,
		"PICS: A.81/4.14 Status/Sending":                     1,
		"PICS: A.81/4.17 Status/Sending":                     1,
		"PICS: A.81/4.22 Status/Sending":                     1,
		"PICS: A.82/4.12 Status/Sending":                     1,
		"PICS: A.82/4.14 Status/Sending":                     1,
		"PICS: A.82/4.19 Status/Sending":                     1,
		"PICS: A.77/1.2 AND A.79/4.18 Status/Sending":        1,
		"PICS: A.77/1.2 AND A.79/4.24 Status/Sending":        3,
		"PICS: A.77/1.1 OR A.77/2.1 OR A.77/3.1 OR A.77/4.1": 1,
		"Recommended AND PICS: A.77/1.2":                     10,
		"Recommended AND PICS: A.77/1.2 AND A.77/1.4":        13,
		"Recommended AND PICS: A.77/3.2":                     3,
		"Mandator PICS: A.77/1.2":                            1,
		"PICS: A.77/1.2 AND A.77/1.4ork":                     1,
	}
	for status, count := range want {
		if got[status] != count {
			t.Errorf("%q: %d purposes, want %d", status, got[status], count)
		}
		delete(got, status)
	}
	if len(want) != 26 || len(got) != 0 || len(seen) != 234 {
		t.Errorf("%d groups, unexpected %v, %d purposes", len(want), got, len(seen))
	}
}

// Each purpose is exactly one case or one exclusion, as its status line and the PICS
// table say. A wrong exclusion would hide a requirement.
func TestEachPurposeIsACaseOrAnExclusion(t *testing.T) {
	catalog, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	cases := make(map[string]telephony.CatalogCase)
	for _, item := range casesOf(catalog, sipProfile) {
		cases[item.ETSIPurpose] = item
	}
	if len(cases) != len(casesOf(catalog, sipProfile)) {
		t.Errorf("%d cases name %d purposes", len(casesOf(catalog, sipProfile)), len(cases))
	}
	excluded := make(map[string]telephony.ExcludedPurpose)
	for _, exclusion := range catalog.Excluded {
		excluded[exclusion.Purpose] = exclusion
	}
	decisions := make(map[string]int)
	for _, row := range tableRows(t, "ts-102-027-2-proxy.txt", 4) {
		purpose, clause, status, stored := row[0], row[1], row[2], row[3]
		meant := status
		if misprint, found := misprints[purpose]; found {
			if status != misprint[0] {
				t.Errorf("%s: status line %q, the standard prints %q", purpose, status, misprint[0])
			}
			meant = misprint[1]
		}
		decision, cause, err := derive(meant)
		if err != nil {
			t.Errorf("%s: %v", purpose, err)
			continue
		}
		decisions[decision]++
		if stored != decision {
			t.Errorf("%s: the list says %q, its status line %q", purpose, stored, decision)
		}
		item, isCase := cases[purpose]
		exclusion, isExcluded := excluded[purpose]
		delete(cases, purpose)
		delete(excluded, purpose)
		if isCase == isExcluded {
			t.Errorf("%s: case %t, exclusion %t, want exactly one", purpose, isCase, isExcluded)
			continue
		}
		var got, want string
		if isCase {
			got = fmt.Sprintf("%s %s %s %s", item.ID, item.Level, item.Source, item.Clause)
			want = fmt.Sprintf("%s %s ts-102-027-2 %s", strings.ReplaceAll(strings.ToLower(purpose), "_", "-"), decision, clause)
		} else {
			got = fmt.Sprintf("%s by %q from %s", exclusion.Reason, exclusion.PICS, exclusion.Source)
			reason := telephony.ExcludedPICS
			if decision == "void" {
				reason = telephony.ExcludedVoid
			} else if decision != "excluded" {
				t.Errorf("%s is excluded, but its status line says %s", purpose, decision)
			}
			want = fmt.Sprintf("%s by %q from ts-102-027-2", reason, cause)
		}
		if got != want {
			t.Errorf("%s: got %s, want %s", purpose, got, want)
		}
	}
	if len(cases) != 0 || len(excluded) != 0 {
		t.Errorf("purposes that the standard does not have: cases %v, exclusions %v", cases, excluded)
	}
	want := map[string]int{"mandatory": 97, "recommended": 13, "excluded": 119, "void": 5}
	if fmt.Sprint(decisions) != fmt.Sprint(want) {
		t.Errorf("decisions = %v, want %v", decisions, want)
	}
}

func TestCatalogHasExactlyTheseETSISourcesAndPICSItems(t *testing.T) {
	catalog, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, source := range catalog.Sources {
		if strings.HasPrefix(source.ID, "ts-102-027-") {
			got = append(got, fmt.Sprintf("%s: %s, %s, %s", source.ID, source.Document, source.Version, source.State))
		}
	}
	want := []string{
		"ts-102-027-1: ETSI TS 102 027-1, V4.1.1 (2006-07), read",
		"ts-102-027-2: ETSI TS 102 027-2, V4.1.1 (2006-07), read",
	}
	for _, item := range catalog.PICS {
		got = append(got, fmt.Sprintf("%s %s %s %t", item.ID, item.Status, item.Source, *item.Declared))
	}
	atLeastOne := make(map[string]bool)
	for _, item := range pics {
		want = append(want, fmt.Sprintf("%s %s ts-102-027-1 %t", item.id, item.status, item.declared))
		if (item.printed == "M") != (item.status == telephony.PICSMandatory) {
			t.Errorf("%s is printed %q, but listed %q", item.id, item.printed, item.status)
		}
		if strings.HasPrefix(item.printed, "Oa") {
			atLeastOne[item.printed] = atLeastOne[item.printed] || item.declared
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("ETSI sources and PICS items:\ngot  %q\nwant %q", got, want)
	}
	for status, declared := range atLeastOne {
		if !declared {
			t.Errorf("no item with the status %s is declared, the standard asks for at least one", status)
		}
	}
}

// Like the list of the other profile: a case must not change its meaning unnoticed.
func TestSIPProfileHasExactlyTheseCases(t *testing.T) {
	catalog, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	cases := casesOf(catalog, sipProfile)
	rows := tableRows(t, "sip-stateless-proxy-cases.txt", 4)
	if len(cases) != len(rows) {
		t.Fatalf("%d cases, want %d", len(cases), len(rows))
	}
	for i, item := range cases {
		if got := []string{item.ETSIPurpose, string(item.Level), string(item.Observer), item.Asserts}; !slices.Equal(got, rows[i]) {
			t.Errorf("case %d:\ngot  %q\nwant %q", i, got, rows[i])
		}
	}
}

// The text of the standard is not copied. And what a test has to see depends on the
// standard, not on where the Application Server is configured to send.
func TestAssertionsAreOurOwnWords(t *testing.T) {
	catalog, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range catalog.Cases {
		forbidden := []string{"IUT", "Ensure that"}
		if item.Profile == sipProfile {
			forbidden = append(forbidden, "next hop", "core")
		}
		for _, text := range forbidden {
			if strings.Contains(item.Asserts, text) {
				t.Errorf("%s contains %q: %s", item.ID, text, item.Asserts)
			}
		}
	}
}
