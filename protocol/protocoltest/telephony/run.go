// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package telephony

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
)

const (
	runVersion = 2
	runLimit   = 64 << 10

	// Reserved values for a case with records that differ. No catalog can list
	// the observation as a known deviation.
	conflictingObservation = "conflicting-records"
	conflictingReason      = "conflicting records"
)

var (
	reasonPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9 -]{0,199}$`)
	commitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
	digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

// Outcome is the result of one case. A case without a record is missing.
type Outcome string

const (
	// Pass means that the required behavior was observed.
	Pass Outcome = "pass"
	// Fail means that another behavior was observed.
	Fail Outcome = "fail"
	// Open means that the case ran and nobody can explain the result yet.
	Open Outcome = "open"
	// Blocked means that the case could not run.
	Blocked Outcome = "blocked"
)

// worstFirst orders the outcomes for records that differ.
var worstFirst = []Outcome{Fail, Open, Blocked, Pass}

// Result is the recorded result of one case. Only Fail has an observation, only
// Open and Blocked have a reason.
type Result struct {
	Outcome     Outcome `json:"outcome"`
	Observation string  `json:"observation,omitempty"`
	Reason      string  `json:"reason,omitempty"`
}

// RunInfo names what was tested and with which tools.
type RunInfo struct {
	Commit        string `json:"commit"`
	ProgramSHA256 string `json:"program_sha256"`
	Driver        string `json:"driver"`
	Fixture       string `json:"fixture"`
}

// IMSRun names the phone core of an IMS lab and the sources that the lab was built from.
type IMSRun struct {
	Core string `json:"core"`
	// CoreCommit is a full commit, because a tag or "latest" can name another core tomorrow.
	CoreCommit       string `json:"core_commit"`
	LabSourcesSHA256 string `json:"lab_sources_sha256"`
}

// Run is version 2 of the test evidence. It holds the results of one run against
// one version of the catalog.
type Run struct {
	Version     int         `json:"version"`
	Catalog     int         `json:"catalog"`
	Environment Environment `json:"environment"`
	Info        RunInfo     `json:"run"`
	// IMSRun is required in the IMS lab, optional at an operator and refused elsewhere.
	IMSRun *IMSRun           `json:"ims_run,omitempty"`
	Cases  map[string]Result `json:"cases"`
}

// NewRun returns a run without results.
func NewRun(catalog int, environment Environment, info RunInfo) Run {
	return Run{
		Version: runVersion, Catalog: catalog, Environment: environment, Info: info,
		Cases: make(map[string]Result),
	}
}

// ReadRun decodes and validates one run.
func ReadRun(r io.Reader) (Run, error) {
	var run Run
	if err := readStrict(r, runLimit, &run); err != nil {
		return Run{}, fmt.Errorf("read telephony run: %w", err)
	}
	if err := run.validate(); err != nil {
		return Run{}, err
	}
	return run, nil
}

// Record adds the result of one case. Records that differ never improve a case:
// the worse outcome stays and is marked as conflicting.
func (r *Run) Record(id string, result Result) error {
	if err := checkResult(id, result); err != nil {
		return fmt.Errorf("record telephony result: %w", err)
	}
	if previous, ok := r.Cases[id]; ok {
		if err := checkResult(id, previous); err != nil {
			return fmt.Errorf("stored telephony result: %w", err)
		}
		result = merge(previous, result)
	}
	if r.Cases == nil {
		r.Cases = make(map[string]Result)
	}
	r.Cases[id] = result
	return nil
}

func merge(a, b Result) Result {
	if a == b {
		return a
	}
	worse := a
	if slices.Index(worstFirst, b.Outcome) < slices.Index(worstFirst, a.Outcome) {
		worse = b
	}
	switch {
	case worse.Outcome == Fail:
		worse.Observation = conflictingObservation
	case a.Outcome == b.Outcome:
		worse.Reason = conflictingReason
	}
	return worse
}

func (r Run) validate() error {
	if err := r.check(); err != nil {
		return fmt.Errorf("invalid telephony run: %w", err)
	}
	return nil
}

func (r Run) check() error {
	switch {
	case r.Version != runVersion:
		return fmt.Errorf("unsupported version %d", r.Version)
	case r.Catalog < 1:
		return errors.New("catalog version must be a positive number")
	case !slices.Contains(environments, r.Environment):
		return fmt.Errorf("unknown environment %q", r.Environment)
	case !commitPattern.MatchString(r.Info.Commit):
		return fmt.Errorf("invalid commit %q", r.Info.Commit)
	case !digestPattern.MatchString(r.Info.ProgramSHA256):
		return fmt.Errorf("invalid program_sha256 %q", r.Info.ProgramSHA256)
	case !idPattern.MatchString(r.Info.Driver):
		return fmt.Errorf("invalid driver %q", r.Info.Driver)
	case !idPattern.MatchString(r.Info.Fixture):
		return fmt.Errorf("invalid fixture %q", r.Info.Fixture)
	case r.Cases == nil:
		return errors.New("cases are missing")
	}
	if err := r.checkIMSRun(); err != nil {
		return err
	}
	for _, id := range slices.Sorted(maps.Keys(r.Cases)) {
		if err := checkResult(id, r.Cases[id]); err != nil {
			return err
		}
	}
	return nil
}

func (r Run) checkIMSRun() error {
	ims := r.IMSRun
	if ims == nil {
		if r.Environment == IMSLab {
			return fmt.Errorf("environment %q needs ims_run", r.Environment)
		}
		return nil
	}
	switch {
	case r.Environment != IMSLab && r.Environment != Operator:
		return fmt.Errorf("environment %q must not have ims_run", r.Environment)
	case !idPattern.MatchString(ims.Core):
		return fmt.Errorf("invalid ims_run core %q", ims.Core)
	case !commitPattern.MatchString(ims.CoreCommit):
		return fmt.Errorf("invalid ims_run core_commit %q", ims.CoreCommit)
	case !digestPattern.MatchString(ims.LabSourcesSHA256):
		return fmt.Errorf("invalid ims_run lab_sources_sha256 %q", ims.LabSourcesSHA256)
	}
	return nil
}

func checkResult(id string, result Result) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("invalid case id %q", id)
	}
	var wantObservation, wantReason bool
	switch result.Outcome {
	case Pass:
	case Fail:
		wantObservation = true
	case Open, Blocked:
		wantReason = true
	default:
		return fmt.Errorf("case %q has the unknown outcome %q", id, result.Outcome)
	}
	switch {
	case !wantObservation && result.Observation != "":
		return fmt.Errorf("case %q has the outcome %q and must not have an observation", id, result.Outcome)
	case !wantReason && result.Reason != "":
		return fmt.Errorf("case %q has the outcome %q and must not have a reason", id, result.Outcome)
	case wantObservation && !idPattern.MatchString(result.Observation):
		return fmt.Errorf("case %q has the invalid observation %q", id, result.Observation)
	case wantReason && !reasonPattern.MatchString(result.Reason):
		return fmt.Errorf("case %q has the invalid reason %q", id, result.Reason)
	}
	return nil
}
