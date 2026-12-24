// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/robotelos/robotelos/protocol"
)

// optionTime bounds what reading an answer to an open list may cost: it comes before everything else of a turn, and a turn that is not
// read as an answer still has to be handled.
const optionTime = 10 * time.Second

// maxLists is how many open lists the model is asked about for one turn.
const maxLists = 3

// answeredChoice decides whether a message answers one of the open lists. What code can read without knowing a language it decides itself
// (bindChoice). Anything else ("the second one", "je prends le café") is a small question to the chooser model for each list: it copies
// the ref of one option or says none, and code offers it only the options that are open. As with an exact answer, a turn that fits two
// lists binds neither. When the model fails or is slow, the turn is handled as any other.
func (a *Agent) answeredChoice(ctx context.Context, text string, choices []protocol.OpenChoice) (protocol.AnswerEffect, bool, error) {
	eff, fits := bindChoice(text, choices)
	if fits > 0 || a.Chooser == nil || len(choices) > maxLists || strings.TrimSpace(text) == "" {
		return eff, fits == 1, nil
	}
	limited, cancel := context.WithTimeout(ctx, optionTime)
	defer cancel()
	for _, c := range choices {
		labels := make([]string, len(c.Options))
		for i, o := range c.Options {
			labels[i] = o.Label
		}
		i, err := a.Chooser.ChooseOption(limited, text, c.Question, labels)
		if ctx.Err() != nil {
			return protocol.AnswerEffect{}, false, ctx.Err()
		}
		if err != nil {
			a.log().WarnContext(ctx, "goalagent: whether a turn answers an open list could not be read; it is handled as any other", "error", err)
			return protocol.AnswerEffect{}, false, nil
		}
		if i >= 0 {
			eff, fits = answerWith(c, c.Options[i]), fits+1
		}
	}
	if fits != 1 {
		return protocol.AnswerEffect{}, false, nil
	}
	return eff, true, nil
}

// bindChoice finds the options a message is exactly: by label or id, or else by the number in the list, in digits. It reads no word of any
// language, and a wrong binding would act for a person on a guess, so everything else is no option. fits is how many there are, over all
// lists; the message is bound when it is one.
func bindChoice(text string, choices []protocol.OpenChoice) (eff protocol.AnswerEffect, fits int) {
	words := normalize(text)
	if words == "" {
		return eff, 0
	}
	for _, c := range choices {
		named := 0
		for _, o := range c.Options {
			if words == normalize(o.Label) || words == normalize(o.ID) {
				eff, named = answerWith(c, o), named+1
			}
		}
		if n, err := strconv.Atoi(words); named == 0 && err == nil && n >= 1 && n <= len(c.Options) {
			eff, named = answerWith(c, c.Options[n-1]), 1
		}
		fits += named
	}
	if fits != 1 {
		return protocol.AnswerEffect{}, fits
	}
	return eff, 1
}

func answerWith(c protocol.OpenChoice, o protocol.Option) protocol.AnswerEffect {
	return protocol.AnswerEffect{ObligationID: c.ObligationID, Version: c.Version, OptionID: o.ID, Label: o.Label}
}

// normalize gives the letters and digits in lower case, with every run of other characters as one space. A mark belongs to the letter
// before it, as the vowel signs of many scripts do; the ones that only change how a sign looks (variation selectors, the ring of a keycap)
// say nothing.
func normalize(s string) string {
	var b strings.Builder
	letter := false
	for _, r := range strings.ToLower(s) {
		switch {
		case unicode.Is(unicode.Variation_Selector, r) || unicode.Is(unicode.Me, r):
		case unicode.IsLetter(r) || unicode.IsMark(r) && letter:
			letter = true
			b.WriteRune(r)
		case unicode.IsDigit(r):
			letter = false
			b.WriteRune(r)
		default:
			letter = false
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
