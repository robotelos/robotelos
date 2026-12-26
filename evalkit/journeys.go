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
	"strconv"
	"strings"
)

// JourneyRun is one run of a journey spec against a real model, as the live lane of the scenarios records it (robotelos/robotelos#974).
// It measures usefulness next to the scripted tests: it is never a gate and never counts as verified coverage.
type JourneyRun struct {
	Spec       string            `json:"spec"`
	Lane       string            `json:"lane,omitempty"` // evals.ProfileScripted or evals.ProfileLive; empty is live (records before #975)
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
	// Measures are the success measures of the run (robotelos/robotelos#975); nil in a record that predates them.
	Measures *JourneyMeasures `json:"measures,omitempty"`
}

// JourneyMeasures are the success measures of one run, read from the ledger and what the person saw, the same for every journey
// (robotelos/robotelos#975). They are baselines: no target is set by this code.
type JourneyMeasures struct {
	// GoalHeld: every goal criterion of the spec held at the end (the verified outcome).
	GoalHeld bool `json:"goal_held"`
	// Questions is how often the person was asked for a value, Approvals how often for a yes; both are effort of the person.
	Questions int `json:"questions"`
	Approvals int `json:"approvals"`
	// Notified is the notifications sent or possibly sent, Suppressed the ones held back as not needed (the person reads along, read it
	// elsewhere, or it went into a digest), Duplicates the messages the person saw a second time with the same words.
	Notified   int `json:"notified"`
	Suppressed int `json:"suppressed"`
	Duplicates int `json:"duplicates"`
	// Reads is the successful calls of QUERY capabilities (they read a source); a run with reads counts for research accuracy.
	Reads int `json:"reads"`
	// Rejoined: the person left the conversation and came back during the run (continuity across clients).
	Rejoined bool `json:"rejoined"`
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

// lane is the lane of a run; a record without one is from the live lane, which wrote records first.
func (r JourneyRun) lane() string { return cmp.Or(r.Lane, "live") }

// SummarizeBaselines writes the success measures of the runs as one Markdown table, one column per lane (robotelos/robotelos#975):
//
//   - verified outcome: share of runs whose goal criteria held;
//   - effort: mean messages of the person, questions for a value and questions for a yes per run;
//   - proactive updates: notifications sent, held back as not needed, and messages seen twice, in total;
//   - research accuracy: share of runs with a read of a source (a QUERY capability) whose criteria all held;
//   - continuity: share of runs where the person left and came back whose criteria all held;
//   - cost: mean model calls and mean seconds per run.
//
// Runs without measures are left out.
func SummarizeBaselines(w io.Writer, runs []JourneyRun) error {
	type acc struct {
		runs, goal, turns, questions, approvals, notified, suppressed, duplicates int
		research, researchHeld, rejoin, rejoinHeld, calls                         int
		secs                                                                      float64
	}
	lanes := map[string]*acc{}
	for _, r := range runs {
		m := r.Measures
		if m == nil {
			continue
		}
		a := lanes[r.lane()]
		if a == nil {
			a = &acc{}
			lanes[r.lane()] = a
		}
		a.runs++
		if m.GoalHeld {
			a.goal++
		}
		a.turns += r.Turns
		a.questions += m.Questions
		a.approvals += m.Approvals
		a.notified += m.Notified
		a.suppressed += m.Suppressed
		a.duplicates += m.Duplicates
		if m.Reads > 0 {
			a.research++
			if r.Passed() {
				a.researchHeld++
			}
		}
		if m.Rejoined {
			a.rejoin++
			if r.Passed() {
				a.rejoinHeld++
			}
		}
		for _, n := range r.Calls {
			a.calls += n
		}
		a.secs += r.Seconds
	}
	names := slices.Sorted(maps.Keys(lanes))
	var b strings.Builder
	b.WriteString("| measure |")
	for _, n := range names {
		fmt.Fprintf(&b, " %s |", n)
	}
	b.WriteString("\n|---|")
	for range names {
		b.WriteString("---|")
	}
	b.WriteString("\n")
	row := func(name string, cell func(a *acc) string) {
		fmt.Fprintf(&b, "| %s |", name)
		for _, n := range names {
			fmt.Fprintf(&b, " %s |", cell(lanes[n]))
		}
		b.WriteString("\n")
	}
	share := func(k, n int) string {
		if n == 0 {
			return "none"
		}
		return fmt.Sprintf("%d/%d (%.0f%%)", k, n, 100*float64(k)/float64(n))
	}
	mean := func(v float64, n int) string { return fmt.Sprintf("%.2f", v/float64(max(n, 1))) }
	row("runs", func(a *acc) string { return strconv.Itoa(a.runs) })
	row("verified outcome", func(a *acc) string { return share(a.goal, a.runs) })
	row("messages of the person per run", func(a *acc) string { return mean(float64(a.turns), a.runs) })
	row("questions for a value per run", func(a *acc) string { return mean(float64(a.questions), a.runs) })
	row("questions for a yes per run", func(a *acc) string { return mean(float64(a.approvals), a.runs) })
	row("notifications sent", func(a *acc) string { return strconv.Itoa(a.notified) })
	row("notifications held back as not needed", func(a *acc) string { return strconv.Itoa(a.suppressed) })
	row("messages seen twice", func(a *acc) string { return strconv.Itoa(a.duplicates) })
	row("research accuracy (runs that read a source)", func(a *acc) string { return share(a.researchHeld, a.research) })
	row("continuity after leaving", func(a *acc) string { return share(a.rejoinHeld, a.rejoin) })
	row("model calls per run", func(a *acc) string { return mean(float64(a.calls), a.runs) })
	row("seconds per run", func(a *acc) string { return mean(a.secs, a.runs) })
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
