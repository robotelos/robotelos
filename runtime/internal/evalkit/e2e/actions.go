// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// errNeedsCall is returned for a hang-up or a return when the run has no call.
var errNeedsCall = errors.New("e2e: the step needs a call")

// stepper carries out the steps of the simulated customer: it speaks, types, taps, pauses,
// hangs up, calls again, or does several of these at once. It looks before it taps: a tap names an
// option of the choice that is open, by id, label or position, and is resolved against what the
// conversation shows at that moment.
type stepper struct {
	ctx        context.Context
	conv       *robotelos.Conversation
	side       UserSide // nil: no call, the customer writes
	choiceWait time.Duration
	// cannotRender: the customer's client reported that it cannot draw a widget, so it has none to tap.
	cannotRender bool
	// looked is called each time the customer looks at the conversation to decide.
	looked func()
	// pause waits out a pause; nil waits on the clock (Options.Pause).
	pause func(ctx context.Context, d time.Duration) error
}

// stepOut is what a step did.
type stepOut struct {
	text     string   // the transcript entry of the user
	said     Said     // what the channel measured
	heardFor string   // the words to compare with what the system heard; empty if none were spoken
	entities []string // of them, what must arrive right
	findings []evals.Finding
	// atMS is the moment on the call's timeline at which something was typed over the agent.
	atMS *float64
}

func (st *stepper) do(u evals.Utterance) (stepOut, error) {
	act, err := u.Action()
	if err != nil {
		return stepOut{}, fmt.Errorf("e2e: %w", err)
	}
	switch act {
	case evals.ActRace:
		return st.race(u)
	case evals.ActHangup:
		h, ok := st.side.(Hangupper)
		if !ok {
			return stepOut{}, errNeedsCall
		}
		if err := h.Hangup(st.ctx); err != nil {
			return stepOut{}, fmt.Errorf("hang up: %w", err)
		}
		return stepOut{text: "[hang up]"}, nil
	case evals.ActRejoin:
		r, ok := st.side.(Rejoiner)
		if !ok {
			return stepOut{}, errNeedsCall
		}
		if err := r.Rejoin(st.ctx); err != nil {
			return stepOut{}, fmt.Errorf("call again: %w", err)
		}
		return stepOut{text: "[call again]"}, nil
	case evals.ActPause:
		d := time.Duration(u.PauseMS) * time.Millisecond
		if st.pause != nil {
			if err := st.pause(st.ctx, d); err != nil {
				return stepOut{}, fmt.Errorf("pause: %w", err)
			}
			return stepOut{text: fmt.Sprintf("[pause %d ms]", u.PauseMS)}, nil
		}
		select {
		case <-time.After(d):
		case <-st.ctx.Done():
			return stepOut{}, fmt.Errorf("pause: %w", st.ctx.Err())
		}
		return stepOut{text: fmt.Sprintf("[pause %d ms]", u.PauseMS)}, nil
	case evals.ActNoise:
		// Without a call there is nothing to hear a noise, so nothing is done.
		if st.side != nil {
			if _, err := st.side.Say(st.ctx, evals.Utterance{NoiseMS: u.NoiseMS, Over: u.Over}); err != nil {
				return stepOut{}, fmt.Errorf("make a noise: %w", err)
			}
		}
		return stepOut{text: fmt.Sprintf("[noise %d ms]", u.NoiseMS)}, nil
	}
	return st.one(act, u.Say, u.Type, u.Tap, u.Language, u, false)
}

// one carries out a step that does a single thing: say, type or tap.
func (st *stepper) one(act, say, typed string, tap *evals.Tap, language string, u evals.Utterance, inRace bool) (stepOut, error) {
	switch act {
	case evals.ActSay:
		if st.side == nil {
			if err := st.conv.Send(st.ctx, say); err != nil {
				return stepOut{}, fmt.Errorf("send: %w", err)
			}
			return stepOut{text: say}, nil
		}
		// Who speaks goes to the call; whether the line is meant for the agent (Unaddressed) does not: the system must tell it itself.
		said, err := st.side.Say(st.ctx, evals.Utterance{Say: say, Language: language, Intent: u.Intent, Over: u.Over, NoListen: u.NoListen, By: u.By})
		if err != nil {
			return stepOut{}, fmt.Errorf("speak: %w", err)
		}
		return stepOut{text: say, said: said, heardFor: say, entities: u.Entities}, nil
	case evals.ActType:
		var at *float64
		if u.Over != nil && st.side != nil {
			m, ok := st.side.(Marker)
			if !ok {
				return stepOut{}, errNeedsCall
			}
			ms, err := m.Mark(st.ctx, u.Over.AfterMS)
			if err != nil {
				return stepOut{}, fmt.Errorf("mark: %w", err)
			}
			at = &ms
		}
		if err := st.conv.Send(st.ctx, typed); err != nil {
			return stepOut{}, fmt.Errorf("type: %w", err)
		}
		return stepOut{text: typed, atMS: at}, nil
	default: // tap
		return st.tap(tap, inRace)
	}
}

func (st *stepper) race(u evals.Utterance) (stepOut, error) {
	var (
		mu    sync.Mutex
		out   stepOut
		first error
		parts = make([]string, len(u.Race))
		wg    sync.WaitGroup
	)
	for i, rs := range u.Race {
		wg.Go(func() {
			if rs.AfterMS > 0 {
				select {
				case <-time.After(time.Duration(rs.AfterMS) * time.Millisecond):
				case <-st.ctx.Done():
					return
				}
			}
			act, _ := rs.Action()
			r, err := st.one(act, rs.Say, rs.Type, rs.Tap, rs.Language, evals.Utterance{Intent: u.Intent, NoListen: u.NoListen}, true)
			mu.Lock()
			defer mu.Unlock()
			if err != nil && first == nil {
				first = fmt.Errorf("race step %d: %w", i+1, err)
			}
			parts[i] = r.text
			out.findings = append(out.findings, r.findings...)
			if r.heardFor != "" && out.heardFor == "" {
				out.heardFor, out.said = r.heardFor, r.said
			}
		})
	}
	wg.Wait()
	if first != nil {
		return stepOut{}, first
	}
	out.text = "[race] " + strings.Join(parts, " | ")
	return out, nil
}

// talksOver says whether a step of the spec talks over the agent. Its other steps then must not listen for the spoken
// answer: it would be over before the person talks over it.
func talksOver(s evals.Spec) bool {
	return slices.ContainsFunc(s.Branches, func(b evals.Branch) bool { return b.Then.Over != nil })
}

var tapCriterion = evals.Criterion{Kind: "tap"}

// tap answers an open choice. A tap that cannot be done is a finding about the system under test
// (it showed no choice, or none with that option), not a technical error. In a race a choice that
// is answered already is what a race is for: the second answer loses and nothing is wrong.
func (st *stepper) tap(t *evals.Tap, inRace bool) (stepOut, error) {
	finding := func(format string, a ...any) (stepOut, error) {
		return stepOut{text: "[tap failed]", findings: []evals.Finding{{Criterion: tapCriterion, Detail: fmt.Sprintf(format, a...)}}}, nil
	}
	if st.cannotRender {
		return finding("the customer's client cannot render widgets, so it cannot tap one")
	}
	open := st.awaitChoice()
	if len(open) == 0 {
		if inRace && answeredChoice(st.conv) {
			return stepOut{text: "tap: (the choice was answered already)"}, nil
		}
		return finding("no choice is open to tap (waited %v)", st.choiceWait)
	}
	var (
		chosen client.Obligation
		opt    string
		names  []string
	)
	for _, ob := range open { // already sorted by id
		for _, o := range ob.Options {
			names = append(names, o.ID)
		}
		if id, ok := pickOption(ob.Options, *t); ok && chosen.ID == "" {
			chosen, opt = ob, id
		}
	}
	if chosen.ID == "" {
		if t.Position > 0 {
			return finding("the choice has no position %d (options: %s)", t.Position, strings.Join(names, ", "))
		}
		return finding("the choice has no option %q (options: %s)", t.Option, strings.Join(names, ", "))
	}
	if err := st.conv.Choose(st.ctx, chosen.ID, opt); err != nil {
		if robotelos.IsStale(err) {
			if inRace {
				return stepOut{text: "tap: " + opt + " (lost the race)"}, nil
			}
			return finding("the choice was answered already (stale)")
		}
		return stepOut{}, fmt.Errorf("tap %s: %w", opt, err)
	}
	return stepOut{text: "tap: " + opt}, nil
}

// pickOption finds the option a tap names: by id or label (the whole of it, in any case), or by
// position counted from 1 as the plain-text fallback numbers them.
func pickOption(options []protocol.Option, t evals.Tap) (string, bool) {
	if t.Position > 0 {
		if t.Position <= len(options) {
			return options[t.Position-1].ID, true
		}
		return "", false
	}
	if t.Option == "" {
		return "", false
	}
	for _, o := range options {
		if strings.EqualFold(o.ID, t.Option) || strings.EqualFold(o.Label, t.Option) {
			return o.ID, true
		}
	}
	return "", false
}

// awaitChoice returns the open choices, waiting up to choiceWait for one to be shown.
func (st *stepper) awaitChoice() []client.Obligation {
	deadline := time.Now().Add(st.choiceWait)
	for {
		if st.looked != nil {
			st.looked()
		}
		if cs := st.conv.Choices(); len(cs) > 0 {
			sort.Slice(cs, func(i, j int) bool { return cs[i].ID < cs[j].ID })
			return cs
		}
		if time.Now().After(deadline) || st.ctx.Err() != nil {
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func answeredChoice(c *robotelos.Conversation) bool {
	for _, o := range c.Projection().Obligations {
		if o.Kind == "choice" && o.Status == "answered" {
			return true
		}
	}
	return false
}

var componentPattern = regexp.MustCompile(`"component"\s*:\s*"([A-Za-z]+)"`)

// shown remembers what was on the customer's screen. A surface is revised when its question is
// answered (the buttons go), so what was shown is gathered each time the customer looks, and
// kept: the criterion "surface shown" is about what the customer could use.
type shown struct {
	mu       sync.Mutex // the steps of a race look at the same time
	surfaces map[string]evals.SurfaceFact
	order    []string
}

func (sh *shown) look(p client.Conversation) {
	sh.mu.Lock()
	defer sh.mu.Unlock()
	if sh.surfaces == nil {
		sh.surfaces = map[string]evals.SurfaceFact{}
	}
	for _, f := range surfacesOf(p) {
		key := f.ObligationID + "/" + f.ID
		cur, ok := sh.surfaces[key]
		if !ok {
			sh.order = append(sh.order, key)
			cur = f
		} else {
			for _, c := range f.Components {
				if !slices.Contains(cur.Components, c) {
					cur.Components = append(cur.Components, c)
				}
			}
		}
		sh.surfaces[key] = cur
	}
}

func (sh *shown) list() []evals.SurfaceFact {
	sh.mu.Lock()
	defer sh.mu.Unlock()
	var out []evals.SurfaceFact
	for _, k := range sh.order {
		out = append(out, sh.surfaces[k])
	}
	return out
}

func surfacesOf(p client.Conversation) []evals.SurfaceFact {
	var out []evals.SurfaceFact
	for _, s := range p.Surfaces {
		sf := evals.SurfaceFact{ID: s.ID, ObligationID: s.ObligationID, Fallback: s.Fallback}
		seen := map[string]bool{}
		for _, m := range s.Messages {
			for _, c := range componentPattern.FindAllStringSubmatch(string(m), -1) {
				if !seen[c[1]] {
					seen[c[1]] = true
					sf.Components = append(sf.Components, c[1])
				}
			}
		}
		out = append(out, sf)
	}
	return out
}

// factsOf reduces a conversation's projection to what criteria judge; the surfaces are those the
// customer was shown.
func factsOf(p client.Conversation, sh *shown) evals.Facts {
	sh.look(p)
	var f evals.Facts
	for _, o := range p.Obligations {
		f.Obligations = append(f.Obligations, obligationFact(o))
	}
	f.Surfaces = sh.list()
	return f
}

// obligationFact is one obligation as the criteria and the simulated user see it.
func obligationFact(o client.Obligation) evals.ObligationFact {
	of := evals.ObligationFact{ID: o.ID, Kind: o.Kind, Status: o.Status, Selected: o.Selected, Source: o.Source}
	if of.Kind == "" {
		of.Kind = "approval"
	}
	for _, op := range o.Options {
		of.Options = append(of.Options, evals.OptionFact{ID: op.ID, Label: op.Label})
	}
	return of
}
