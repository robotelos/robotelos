// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"cmp"
	"fmt"
	"slices"
)

// Timeline is what was heard on a call, in ms from a common start. Settled says that the call had come to rest when it was read:
// before that the agent may still have more to say, and nothing is judged.
type Timeline struct {
	Settled bool      `json:"settled"`
	Agent   []Stretch `json:"agent"`
	Sounds  []Sound   `json:"sounds"`
}

// Stretch is a time in which the agent spoke without a pause.
type Stretch struct {
	StartMS float64 `json:"start_ms"`
	EndMS   float64 `json:"end_ms"`
}

// Sound is something the person said, a noise they made or a moment at which they typed; Over says it was made over the agent.
type Sound struct {
	StartMS float64 `json:"start_ms"`
	EndMS   float64 `json:"end_ms"`
	Over    bool    `json:"over"`
	Typed   bool    `json:"typed"`
}

// QuietAfter is how long the agent went on speaking after atMS: to the end of the stretch that holds it. It is not measured on a
// timeline that is not settled, or when no stretch holds atMS.
func (t Timeline) QuietAfter(atMS float64) (float64, bool) {
	if !t.Settled {
		return 0, false
	}
	i := slices.IndexFunc(t.Agent, func(s Stretch) bool { return s.holds(atMS) })
	if i < 0 {
		return 0, false
	}
	return t.Agent[i].EndMS - atMS, true
}

func (s Stretch) holds(ms float64) bool { return s.StartMS <= ms && ms <= s.EndMS }

// judgeTimeline judges the criteria about the timeline of a call. Without a settled timeline and a sound over the agent nothing
// shows what the agent did, so neither passes.
func judgeTimeline(c Criterion, tl *Timeline) (bool, string) {
	switch {
	case tl == nil:
		return false, "there is no timeline of the call"
	case !tl.Settled:
		return false, "the timeline of the call was not settled"
	}
	agent := slices.Clone(tl.Agent)
	slices.SortFunc(agent, func(a, b Stretch) int { return cmp.Compare(a.StartMS, b.StartMS) })
	var over []Sound
	for _, s := range tl.Sounds {
		if s.Over {
			over = append(over, s)
		}
	}
	if len(over) == 0 {
		return false, "no sound was over the agent"
	}
	slices.SortFunc(over, func(a, b Sound) int { return cmp.Compare(a.StartMS, b.StartMS) })
	speakingAt := func(ms float64) int {
		return slices.IndexFunc(agent, func(s Stretch) bool { return s.holds(ms) })
	}
	notSpeaking := func(s Sound) (bool, string) {
		return false, fmt.Sprintf("the agent was not speaking when the sound at %.0f ms began", s.StartMS)
	}
	if c.Kind == CritAgentSpokeAtLeastMS {
		i := speakingAt(over[0].StartMS)
		if i < 0 {
			return notSpeaking(over[0])
		}
		var spoke float64
		for _, s := range agent[i:] {
			spoke += s.EndMS - s.StartMS
		}
		if spoke < float64(c.N) {
			return false, fmt.Sprintf("the agent spoke %.0f ms from what it was saying at the sound at %.0f ms, want at least %d", spoke, over[0].StartMS, c.N)
		}
		return true, ""
	}
	for _, sound := range over {
		i := speakingAt(sound.StartMS)
		if i < 0 {
			return notSpeaking(sound)
		}
		end := agent[i].EndMS
		if c.Kind == CritAgentNotPaused {
			if went := end - sound.StartMS; went < float64(c.N) {
				return false, fmt.Sprintf("the agent stopped %.0f ms after the sound at %.0f ms began, want at least %d", went, sound.StartMS, c.N)
			}
			continue
		}
		if paused := end - sound.StartMS; paused > float64(c.N) {
			return false, fmt.Sprintf("the agent paused %.0f ms after the sound at %.0f ms began, want at most %d", paused, sound.StartMS, c.N)
		}
		if !slices.ContainsFunc(agent[i+1:], func(s Stretch) bool { return s.StartMS >= end }) {
			return false, fmt.Sprintf("the agent did not speak again after it paused at %.0f ms for the sound at %.0f ms", end, sound.StartMS)
		}
	}
	return true, ""
}
