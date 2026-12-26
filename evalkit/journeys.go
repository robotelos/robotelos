// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit

import (
	"bufio"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
)

// JourneyRun is one run of a journey spec against a real model, as the live lane of the scenarios records it (robotelos/robotelos#974).
// It measures usefulness next to the scripted tests: it is never a gate and never counts as verified coverage.
type JourneyRun struct {
	Spec       string            `json:"spec"`
	Model      string            `json:"model"`
	JudgeModel string            `json:"judge_model,omitempty"`
	Prompts    map[string]string `json:"prompts"` // the version of each prompt by its id
	// Criteria is the number of the spec's criteria for the live profile, Failed the ones that did not hold, as "kind value key: detail".
	Criteria int      `json:"criteria"`
	Failed   []string `json:"failed,omitempty"`
	// Judged is the judge's answer to each rubric.
	Judged  []JourneyVerdict `json:"judged,omitempty"`
	Calls   map[string]int   `json:"calls"` // the model calls by role
	Turns   int              `json:"turns"` // the person's messages
	Replies int              `json:"replies"`
	Seconds float64          `json:"seconds"`
	// Error is a run that could not be played to its end, such as a model server that cannot be reached.
	Error string `json:"error,omitempty"`
}

// JourneyVerdict is the judge's answer to one rubric about one run.
type JourneyVerdict struct {
	Rubric  string `json:"rubric"`
	Verdict string `json:"verdict"`
	Reason  string `json:"reason,omitempty"`
}

// Passed says that every live criterion of the spec held and the run ended.
func (r JourneyRun) Passed() bool { return r.Error == "" && len(r.Failed) == 0 }

// ReadJourneyRuns reads one JourneyRun per line; empty lines are skipped.
func ReadJourneyRuns(in io.Reader) ([]JourneyRun, error) {
	var out []JourneyRun
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var r JourneyRun
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			return nil, fmt.Errorf("line %d: %w", n, err)
		}
		out = append(out, r)
	}
	return out, sc.Err()
}

// SummarizeJourneys writes a Markdown report: one table per model and prompt versions, one row per spec, with the share of runs whose
// criteria held, the judge's PASS share per rubric (of the runs it judged), the mean model calls and the mean time.
func SummarizeJourneys(w io.Writer, runs []JourneyRun) error {
	type group struct {
		model, prompts string
		runs           []JourneyRun
	}
	groups := map[string]*group{}
	for _, r := range runs {
		p := promptLine(r.Prompts)
		key := r.Model + "\x00" + p
		if groups[key] == nil {
			groups[key] = &group{model: r.Model, prompts: p}
		}
		groups[key].runs = append(groups[key].runs, r)
	}
	var b strings.Builder
	for _, key := range slices.Sorted(maps.Keys(groups)) {
		g := groups[key]
		rubrics := map[string]bool{}
		for _, r := range g.runs {
			for _, v := range r.Judged {
				rubrics[v.Rubric] = true
			}
		}
		names := slices.Sorted(maps.Keys(rubrics))
		fmt.Fprintf(&b, "## %s\n\nPrompts: %s\n\n| spec | runs | criteria held |", cmp.Or(g.model, "(no model)"), g.prompts)
		for _, n := range names {
			fmt.Fprintf(&b, " %s |", n)
		}
		b.WriteString(" model calls | seconds |\n|---|---|---|")
		for range names {
			b.WriteString("---|")
		}
		b.WriteString("---|---|\n")
		bySpec := map[string][]JourneyRun{}
		for _, r := range g.runs {
			bySpec[r.Spec] = append(bySpec[r.Spec], r)
		}
		held, total := 0, 0
		for _, spec := range slices.Sorted(maps.Keys(bySpec)) {
			rs := bySpec[spec]
			ok, calls, secs := 0, 0, 0.0
			for _, r := range rs {
				if r.Passed() {
					ok++
				}
				for _, n := range r.Calls {
					calls += n
				}
				secs += r.Seconds
			}
			held, total = held+ok, total+len(rs)
			fmt.Fprintf(&b, "| %s | %d | %d/%d |", spec, len(rs), ok, len(rs))
			for _, n := range names {
				pass, judged := 0, 0
				for _, r := range rs {
					for _, v := range r.Judged {
						if v.Rubric != n || (v.Verdict != "PASS" && v.Verdict != "FAIL") {
							continue
						}
						judged++
						if v.Verdict == "PASS" {
							pass++
						}
					}
				}
				if judged == 0 {
					b.WriteString(" not judged |")
				} else {
					fmt.Fprintf(&b, " %d/%d |", pass, judged)
				}
			}
			fmt.Fprintf(&b, " %.1f | %.0f |\n", float64(calls)/float64(len(rs)), secs/float64(len(rs)))
		}
		fmt.Fprintf(&b, "\nCriteria held in %d of %d runs.\n\n", held, total)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// promptLine names the prompt versions in a stable order, such as "narrator@51 planner@21".
func promptLine(p map[string]string) string {
	var parts []string
	for _, id := range slices.Sorted(maps.Keys(p)) {
		parts = append(parts, id+"@"+p[id])
	}
	return cmp.Or(strings.Join(parts, " "), "(unknown)")
}
