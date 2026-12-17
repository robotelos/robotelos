// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// A spoken answer takes a guessed value, or a part of it, without the person's words showing it (engine.Obligation.UnshownGuesses), only
// when the latest agent message before it that asks to confirm that guess was heard in full (server.HeardInFull; robotelos/robotelos#522,
// part 3b). Otherwise the value is not taken and the question is asked again in full; after maxGuessReplies of the agent's replies to
// spoken messages asked it, the person is told that nothing of it was taken by voice. A typed answer is taken as it always was.

// maxGuessReplies is how many of the agent's replies to spoken messages may ask to confirm one guess before a spoken answer that takes it
// unheard is given up on.
const maxGuessReplies = 2

// guessGaveUpID is the id of the fact that tells that a spoken guess was given up on.
const guessGaveUpID = "v2"

// What came of a guess a spoken answer took without its words showing it, for the count of guesses.
const (
	guessHeard   = "heard"
	guessUnheard = "unheard"
	guessGaveUp  = "gave_up"
)

// guessHearing is what the conversation says about the questions that asked to confirm one guess before the answer: whether the latest
// was heard in full, and how many of the agent's replies to spoken messages asked it.
type guessHearing struct {
	heard bool
	asked int
}

// spokenGuesses judges the guesses one spoken answer takes. It is nil for a typed answer: nothing is judged then.
type spokenGuesses struct {
	a       *Agent
	account string
	answer  protocol.Event
	words   string
	hearing map[string]guessHearing // read once, at the first guess judged
	// withheld are the keys of the guesses not taken and asked again; gaveUp says that one was given up on.
	withheld map[string]bool
	gaveUp   bool
	// unkeyed says that a guess without a key was not taken: it cannot have been asked, and the turn must still reply.
	unkeyed  bool
	outcomes []string
	// hold says that the answer came with a request to hear the question again (robotelos/robotelos#522): it takes no guess its words do
	// not show, typed or spoken, whatever was heard, and nothing is counted or given up on.
	hold bool
	// obligations are the open questions for values, by which a repeat on request is found (hearGuesses).
	obligations []engine.Obligation
}

// spokenGuessesFor is the judge of the guesses of the answer last, or nil when it was typed and holds nothing. With hold (the answer came
// with a request to repeat the question) every guess the words do not show is held, typed or spoken.
func (a *Agent) spokenGuessesFor(account string, last protocol.Event, hold bool, obligations []engine.Obligation) *spokenGuesses {
	if typed(last) && !hold {
		return nil
	}
	return &spokenGuesses{a: a, account: account, answer: last, words: firstText(last), withheld: map[string]bool{}, hold: hold, obligations: obligations}
}

// judge returns the fields of values (the answer to question o and its corrections, by field, as the engine takes them) whose guess is not
// taken. A guess without a key cannot have been asked, and is not taken (fail closed).
func (g *spokenGuesses) judge(ctx context.Context, o engine.Obligation, values map[string]json.RawMessage, at time.Time) (map[string]bool, error) {
	if g == nil || len(values) == 0 {
		return nil, nil
	}
	held := map[string]bool{}
	for _, ask := range o.UnshownGuesses(values, g.words, at) {
		key := engine.ConfirmationKey(o.ID, ask.Field, ask.Assumed)
		if g.hold {
			if key == "" {
				g.unkeyed = true
			} else {
				g.withheld[key] = true
			}
			held[ask.Field] = true
			continue
		}
		if g.hearing == nil {
			hearing, err := g.a.hearGuesses(ctx, g.account, g.answer, g.obligations)
			if err != nil {
				return nil, err
			}
			g.hearing = hearing
		}
		h := g.hearing[key]
		switch {
		case key != "" && h.heard:
			g.outcomes = append(g.outcomes, guessHeard)
			continue
		case h.asked >= maxGuessReplies:
			g.gaveUp = true
			g.outcomes = append(g.outcomes, guessGaveUp)
		default:
			if key == "" {
				g.unkeyed = true
			} else {
				g.withheld[key] = true
			}
			g.outcomes = append(g.outcomes, guessUnheard)
		}
		held[ask.Field] = true
	}
	return held, nil
}

// held says that a guess was not taken, keyed or not: such a turn always replies.
func (g *spokenGuesses) held() bool {
	return g != nil && (len(g.withheld) > 0 || g.gaveUp || g.unkeyed)
}

// mustAsk are the keys of the guesses not taken that the question asked again after the answer (n1) carries a ref for: the reply must
// ask each of them again, and state it.
func (g *spokenGuesses) mustAsk(partialKeys map[string]string) []string {
	if g == nil {
		return nil
	}
	var out []string
	for _, k := range partialKeys {
		if g.withheld[k] && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// count records what came of each guess judged.
func (g *spokenGuesses) count(ctx context.Context) {
	if g == nil {
		return
	}
	for _, o := range g.outcomes {
		count(ctx, g.a.instruments().guesses, obs.KeyOutcome.String(o))
	}
}

// hearGuesses reads, in one view of the conversation, for every guess key an agent message before the answer asks to confirm: whether
// the latest such message was heard in full by the person who answered, and how many of the agent's replies to spoken messages asked it.
// A reply is an agent message related to the message it answers (protocol.RelReply); the engine's own reports relate to none, and a
// reply to a typed message does not count. Two messages the agent posts as its own are found only by their ids, derived from the
// answerer's own messages before the answer and never from the questions open (obligations gives only the keys): a repeat on request
// (repeatGuesses, by run and request) and a reply that asked a withheld guess again without stating it (Reply, by the answer it replied
// to). Such a message that does not list an open guess is the latest question of that guess and was not heard for it, so a late marker
// of an earlier question cannot make the guess heard; the second also counts as a reply to a spoken message when its answer was spoken.
// An answer that is not in the conversation is an error.
func (a *Agent) hearGuesses(ctx context.Context, account string, answer protocol.Event, obligations []engine.Obligation) (map[string]guessHearing, error) {
	out := map[string]guessHearing{}
	err := a.Conversations.View(store.WithAccount(ctx, account), answer.ConversationID, func(r store.Reader) error {
		y, ok := r.Event(answer.EventID)
		if !ok {
			return fmt.Errorf("the answer %s is not in the conversation", answer.EventID)
		}
		var msgs []protocol.Event
		if y.Seq > 0 {
			msgs = r.Messages(y.Seq - 1)
		}
		// The ids the agent's own messages that ask guesses again would have, by the answerer's messages before the answer (stable: the
		// run and the request, or the answer, never the questions open), with the open keys each is about.
		type posted struct {
			keys    []string
			counted bool // a reply to a spoken answer, counted toward maxGuessReplies
		}
		own := map[string]posted{}
		sets := guessQuestions(obligations, answer.Sender)
		var all []string
		for _, set := range sets {
			all = append(all, guessKeys(set)...)
		}
		for _, m := range msgs {
			if m.Sender != answer.Sender {
				continue
			}
			for run, set := range sets {
				own[guessRepeatEventID(run, m.EventID)] = posted{keys: guessKeys(set)}
			}
			own[guessReaskEventID(m.EventID)] = posted{keys: all, counted: !typed(m)}
		}
		latest := map[string]string{} // "" for such a message that did not list the key
		for _, e := range slices.Backward(msgs) {
			var mc protocol.MessageContent
			decoded := json.Unmarshal(e.Content, &mc) == nil
			if p, ok := own[e.EventID]; ok {
				for _, k := range p.keys {
					if _, seen := latest[k]; !seen && (!decoded || !slices.Contains(mc.AsksConfirmation, k)) {
						latest[k] = ""
					}
					if p.counted {
						h := out[k]
						h.asked++
						out[k] = h
					}
				}
			}
			if !decoded || mc.Agent == nil || len(mc.AsksConfirmation) == 0 {
				continue
			}
			spoken := false
			for _, rel := range e.Relations {
				if rel.RelType != protocol.RelReply {
					continue
				}
				if to, ok := r.Event(rel.EventID); ok && to.Event.Type == protocol.TypeMessage && !typed(to.Event) {
					spoken = true
				}
			}
			for _, k := range mc.AsksConfirmation {
				if _, ok := latest[k]; !ok {
					latest[k] = e.EventID
				}
				if spoken {
					h := out[k]
					h.asked++
					out[k] = h
				}
			}
		}
		for k, q := range latest {
			h := out[k]
			h.heard = q != "" && server.HeardInFull(r, q, answer.EventID, answer.Sender)
			out[k] = h
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("goalagent: read what was heard of the guesses asked: %w", err)
	}
	return out, nil
}
