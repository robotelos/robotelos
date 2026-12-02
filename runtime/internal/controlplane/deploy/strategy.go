// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/selector"
)

// The strategies of a rollout: how a version reaches an environment that already serves another.
const (
	// StrategyImmediate replaces the stable version at once. It is the default.
	StrategyImmediate = "immediate"
	// StrategyCanary serves the new version to a rising share of the conversations, in steps.
	StrategyCanary = "canary"
	// StrategyBlueGreen serves the new version to the conversations that match, and to nobody
	// else, until it is applied as the stable version.
	StrategyBlueGreen = "blueGreen"
)

// Limits of a strategy.
const (
	// MaxSteps is the most steps of one canary.
	MaxSteps = 20
	// MaxPause is the longest pause of one step.
	MaxPause = 7 * 24 * time.Hour
)

// Step is one step of a canary: the share of matching conversations the candidate serves, how long
// to wait before the next step (zero waits until a person releases it), and an optional match.
type Step struct {
	Percent int
	Pause   time.Duration
	Match   string
}

// Strategy says how a version reaches an environment. The zero value is immediate.
type Strategy struct {
	Type string
	// Steps are the steps of a canary, with strictly rising percentages from 1 to 100.
	Steps []Step
	// Match is the match of a blue/green: a label selector over what the server knows about a
	// conversation. It is required there, because a blue/green with no match is a release.
	Match string
	// AutoPromote lets a blue/green become the stable version once it is ready, without a person.
	AutoPromote bool
}

// Split is the share of conversations the candidate serves right now, and which of them.
type Split struct {
	Percent int
	Match   string
}

func (s Strategy) progressive() bool { return s.Type == StrategyCanary || s.Type == StrategyBlueGreen }

func invalidf(format string, args ...any) error { return core.Errorf(core.ErrInvalid, format, args...) }

func validateMatch(where, match string) error {
	if match == "" {
		return nil
	}
	if _, err := selector.Parse(match); err != nil {
		return invalidf("%s: %v", where, err)
	}
	return nil
}

// normalize checks a strategy and returns it with the type spelled out. paused is checked with it:
// only a rollout that has a candidate can be paused.
func (s Strategy) normalize(paused bool) (Strategy, error) {
	if s.Type == "" {
		s.Type = StrategyImmediate
	}
	switch s.Type {
	case StrategyImmediate:
		if len(s.Steps) > 0 || s.Match != "" || s.AutoPromote {
			return s, invalidf("an immediate strategy takes no steps, match or autoPromote")
		}
		if paused {
			return s, invalidf("paused applies to a canary or a blue/green, not to an immediate rollout")
		}
	case StrategyCanary:
		if s.Match != "" {
			return s, invalidf("a canary takes its match on each step, not on the strategy")
		}
		if s.AutoPromote {
			return s, invalidf("autoPromote applies to a blue/green")
		}
		if len(s.Steps) < 1 || len(s.Steps) > MaxSteps {
			return s, invalidf("a canary has 1 to %d steps, not %d", MaxSteps, len(s.Steps))
		}
		prev := 0
		for i, st := range s.Steps {
			where := fmt.Sprintf("step %d", i+1)
			if st.Percent < 1 || st.Percent > 100 {
				return s, invalidf("%s: percent is between 1 and 100, not %d", where, st.Percent)
			}
			if st.Percent <= prev {
				return s, invalidf("%s: percent %d does not rise above the step before it (%d)", where, st.Percent, prev)
			}
			prev = st.Percent
			if st.Pause < 0 || st.Pause > MaxPause {
				return s, invalidf("%s: pause is between 0 and %s", where, MaxPause)
			}
			if st.Pause%time.Second != 0 {
				return s, invalidf("%s: pause is a whole number of seconds", where)
			}
			if err := validateMatch(where+" match", st.Match); err != nil {
				return s, err
			}
		}
	case StrategyBlueGreen:
		if len(s.Steps) > 0 {
			return s, invalidf("a blue/green takes no steps: its candidate serves every matching conversation")
		}
		if s.Match == "" {
			return s, invalidf("a blue/green needs a match: without one it is a release")
		}
		if err := validateMatch("match", s.Match); err != nil {
			return s, err
		}
	default:
		return s, invalidf("unknown strategy %q: use immediate, canary or blueGreen", s.Type)
	}
	return s, nil
}

// splitAt is the effective split at a step.
func (s Strategy) splitAt(step int) *Split {
	switch s.Type {
	case StrategyCanary:
		if step < 0 || step >= len(s.Steps) {
			return nil
		}
		return &Split{Percent: s.Steps[step].Percent, Match: s.Steps[step].Match}
	case StrategyBlueGreen:
		return &Split{Percent: 100, Match: s.Match}
	}
	return nil
}

func (s Strategy) kind() string {
	if s.Type == StrategyBlueGreen {
		return "blue-green"
	}
	return "canary"
}

type stepDoc struct {
	Percent      int    `json:"percent"`
	PauseSeconds int64  `json:"pauseSeconds,omitempty"`
	Match        string `json:"match,omitempty"`
}

type strategyDoc struct {
	Type        string    `json:"type"`
	Steps       []stepDoc `json:"steps,omitempty"`
	Match       string    `json:"match,omitempty"`
	AutoPromote bool      `json:"autoPromote,omitempty"`
	Paused      bool      `json:"paused,omitempty"`
}

func stepsJSON(steps []Step) []byte {
	docs := make([]stepDoc, 0, len(steps))
	for _, st := range steps {
		docs = append(docs, stepDoc{Percent: st.Percent, PauseSeconds: int64(st.Pause / time.Second), Match: st.Match})
	}
	raw, _ := json.Marshal(docs) //nolint:errchkjson // plain structs cannot fail
	return raw
}

func stepsFromJSON(raw []byte) ([]Step, error) {
	var docs []stepDoc
	if err := json.Unmarshal(raw, &docs); err != nil {
		return nil, fmt.Errorf("read steps: %w", err)
	}
	var out []Step
	for _, d := range docs {
		out = append(out, Step{Percent: d.Percent, Pause: time.Duration(d.PauseSeconds) * time.Second, Match: d.Match})
	}
	return out, nil
}

// encode stores a strategy with its paused flag, as a promotion request carries it.
func encodeStrategy(s Strategy, paused bool) []byte {
	var steps []stepDoc
	if len(s.Steps) > 0 {
		_ = json.Unmarshal(stepsJSON(s.Steps), &steps)
	}
	raw, _ := json.Marshal(strategyDoc{Type: s.Type, Steps: steps, Match: s.Match, AutoPromote: s.AutoPromote, Paused: paused}) //nolint:errchkjson // plain structs cannot fail
	return raw
}

func decodeStrategy(raw []byte) (Strategy, bool, error) {
	var d strategyDoc
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &d); err != nil {
			return Strategy{}, false, fmt.Errorf("read strategy: %w", err)
		}
	}
	s := Strategy{Type: d.Type, Match: d.Match, AutoPromote: d.AutoPromote}
	if s.Type == "" {
		s.Type = StrategyImmediate
	}
	for _, st := range d.Steps {
		s.Steps = append(s.Steps, Step{Percent: st.Percent, Pause: time.Duration(st.PauseSeconds) * time.Second, Match: st.Match})
	}
	return s, d.Paused, nil
}

// sameStrategy reports whether two normalized strategies and paused flags ask for the same thing.
func sameStrategy(a Strategy, ap bool, b Strategy, bp bool) bool {
	return ap == bp && bytes.Equal(encodeStrategy(a, false), encodeStrategy(b, false))
}

// SplitPercentSQL and SplitMatchSQL are the share and the match a candidate is served at, read from a
// row of agent_rollouts aliased a: the same answer as Strategy.splitAt, for the queries that must
// compute it where the row is (the fleet snapshot and the settling of a deployment). A rollout without
// a candidate has no split.
const (
	SplitPercentSQL = `CASE a.strategy WHEN 'blueGreen' THEN 100 WHEN 'canary' THEN COALESCE((a.steps -> a.current_step ->> 'percent')::int, 0) END`
	SplitMatchSQL   = `CASE a.strategy WHEN 'blueGreen' THEN a.match WHEN 'canary' THEN COALESCE(a.steps -> a.current_step ->> 'match', '') END`
)
