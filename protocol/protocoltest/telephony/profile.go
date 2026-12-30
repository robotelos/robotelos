// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package telephony

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Status is the overall result of a graded profile.
type Status string

const (
	StatusPass       Status = "pass"
	StatusIncomplete Status = "incomplete"
	StatusFailed     Status = "failed"
)

// IncompleteReason says what keeps a verdict from passing although nothing failed.
type IncompleteReason string

const (
	IncompleteOpen       IncompleteReason = "open"
	IncompleteBlocked    IncompleteReason = "blocked"
	IncompleteMissing    IncompleteReason = "missing"
	IncompleteUnverified IncompleteReason = "unverified"
)

// incompleteReasons is the order in a verdict.
var incompleteReasons = []IncompleteReason{IncompleteOpen, IncompleteBlocked, IncompleteMissing, IncompleteUnverified}

// Declared is what the producer of the run says about it. Nobody has checked it
// here. The CI job that makes the run has to set these values and compare them.
type Declared struct {
	Environment Environment `json:"environment"`
	RunInfo
	IMSRun *IMSRun `json:"ims_run,omitempty"`
}

// ProfileVerdict is the result of one profile for one run. Each case of the
// profile is in exactly one of the lists Pass, Fail, Open, Blocked and Missing.
// Its JSON also has the status and, following from it, passed.
type ProfileVerdict struct {
	Profile string `json:"profile"`
	// Restricted is true for every environment except an operator's.
	Restricted bool     `json:"restricted"`
	Declared   Declared `json:"declared"`
	// IncompleteBecause is set only with the status incomplete. A recommended or optional
	// case that is missing or blocked is in its list and is no reason.
	IncompleteBecause []IncompleteReason `json:"incomplete_because,omitempty"`
	// FullProfileBlockedBy lists the failures that only a restricted verdict tolerates.
	FullProfileBlockedBy []Deviation `json:"full_profile_blocked_by,omitempty"`
	Pass                 []string    `json:"pass,omitempty"`
	Fail                 []string    `json:"fail,omitempty"`
	Open                 []string    `json:"open,omitempty"`
	Blocked              []string    `json:"blocked,omitempty"`
	Missing              []string    `json:"missing,omitempty"`
	// StaleDeviations lists the cases that pass although the catalog lists a deviation.
	StaleDeviations []string `json:"stale_deviations,omitempty"`
	// Unverified lists the cases whose source nobody has read. They keep the
	// verdict from passing at every level.
	Unverified []string `json:"unverified,omitempty"`

	status Status
}

// Status returns the overall result. A verdict that GradeProfile did not make is
// incomplete.
func (v ProfileVerdict) Status() Status {
	if v.status == "" {
		return StatusIncomplete
	}
	return v.status
}

// Passed says whether the status is pass.
func (v ProfileVerdict) Passed() bool {
	return v.Status() == StatusPass
}

// verdictLists has the exported fields of a verdict and not its methods.
type verdictLists ProfileVerdict

// MarshalJSON writes the status and passed before the other fields.
func (v ProfileVerdict) MarshalJSON() ([]byte, error) {
	data, err := json.Marshal(struct {
		Status Status `json:"status"`
		Passed bool   `json:"passed"`
		verdictLists
	}{v.Status(), v.Passed(), verdictLists(v)})
	if err != nil {
		return nil, fmt.Errorf("encode telephony verdict: %w", err)
	}
	return data, nil
}

// UnmarshalJSON always fails and empties v. A verdict comes only from GradeProfile,
// so a file that says "pass" cannot become one.
func (v *ProfileVerdict) UnmarshalJSON([]byte) error {
	*v = ProfileVerdict{}
	return errors.New("a telephony verdict cannot be read back: grade the run again")
}

// GradeProfile grades one profile. It validates both values again, because they
// can come from memory and not from a reader. Results for cases of other profiles
// are ignored.
func GradeProfile(run Run, catalog Catalog, profileID string) (ProfileVerdict, error) {
	if err := run.validate(); err != nil {
		return ProfileVerdict{}, err
	}
	if err := catalog.validate(); err != nil {
		return ProfileVerdict{}, err
	}
	if err := checkMatch(run, catalog, profileID); err != nil {
		return ProfileVerdict{}, fmt.Errorf("grade telephony profile: %w", err)
	}
	verdict := ProfileVerdict{
		Profile:    profileID,
		Restricted: run.Environment != Operator,
		Declared:   Declared{Environment: run.Environment, RunInfo: run.Info, IMSRun: run.IMSRun},
	}
	sources := catalog.sourceStates()
	deviations := make(map[string]Deviation)
	for _, deviation := range catalog.Deviations {
		deviations[deviation.Case] = deviation
	}
	cases := slices.Clone(catalog.Cases)
	slices.SortFunc(cases, func(a, b CatalogCase) int { return strings.Compare(a.ID, b.ID) })

	var failed bool
	incomplete := make(map[IncompleteReason]bool)
	for _, item := range cases {
		if item.Profile != profileID {
			continue
		}
		mandatory := item.Level == Mandatory
		if sources[item.Source] != SourceRead {
			verdict.Unverified = append(verdict.Unverified, item.ID)
			incomplete[IncompleteUnverified] = true
		}
		deviation, listed := deviations[item.ID]
		result, recorded := run.Cases[item.ID]
		if !recorded {
			verdict.Missing = append(verdict.Missing, item.ID)
			if mandatory {
				incomplete[IncompleteMissing] = true
			}
			continue
		}
		switch result.Outcome {
		case Pass:
			verdict.Pass = append(verdict.Pass, item.ID)
			if listed {
				verdict.StaleDeviations = append(verdict.StaleDeviations, item.ID)
				failed = true
			}
		case Fail:
			verdict.Fail = append(verdict.Fail, item.ID)
			if verdict.Restricted && listed && result.Observation == deviation.Observation {
				verdict.FullProfileBlockedBy = append(verdict.FullProfileBlockedBy, deviation)
			} else {
				failed = true
			}
		case Open:
			verdict.Open = append(verdict.Open, item.ID)
			incomplete[IncompleteOpen] = true
		case Blocked:
			verdict.Blocked = append(verdict.Blocked, item.ID)
			if mandatory {
				incomplete[IncompleteBlocked] = true
			}
		default:
			return ProfileVerdict{}, fmt.Errorf("grade telephony profile: case %q has the unknown outcome %q", item.ID, result.Outcome)
		}
	}
	switch {
	case failed:
		verdict.status = StatusFailed
	case len(incomplete) > 0:
		verdict.status = StatusIncomplete
		for _, reason := range incompleteReasons {
			if incomplete[reason] {
				verdict.IncompleteBecause = append(verdict.IncompleteBecause, reason)
			}
		}
	default:
		verdict.status = StatusPass
	}
	return verdict, nil
}

// checkMatch refuses a run that does not belong to the catalog or the profile.
func checkMatch(run Run, catalog Catalog, profileID string) error {
	if run.Catalog != catalog.Version {
		return fmt.Errorf("run is for catalog version %d, not %d", run.Catalog, catalog.Version)
	}
	index := slices.IndexFunc(catalog.Profiles, func(p CatalogProfile) bool { return p.ID == profileID })
	if index < 0 {
		return fmt.Errorf("unknown profile %q", profileID)
	}
	if !slices.Contains(catalog.Profiles[index].Environments, run.Environment) {
		return fmt.Errorf("profile %q does not allow the environment %q", profileID, run.Environment)
	}
	known := make(map[string]bool)
	for _, item := range catalog.Cases {
		known[item.ID] = true
	}
	for _, id := range slices.Sorted(maps.Keys(run.Cases)) {
		if !known[id] {
			return fmt.Errorf("run has the unknown case %q", id)
		}
	}
	return nil
}
