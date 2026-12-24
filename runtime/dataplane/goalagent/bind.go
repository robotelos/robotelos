// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"strconv"
	"strings"
	"unicode"

	"github.com/robotelos/robotelos/protocol"
)

// answeredChoice decides whether a message answers one of the open choices. What code can read without knowing a language it decides itself
// (bindChoice). Anything else ("the second one", "je prends le café") is a small question to the chooser model, which copies the ref of
// one option or says none; code offers it only the options that are open. With more than one open choice the model is not asked: a turn
// that fits two choices must bind neither, and the normal turn handling follows. So it does when the model fails.
func (a *Agent) answeredChoice(ctx context.Context, text string, choices []protocol.OpenChoice) (protocol.AnswerEffect, bool, error) {
	if eff, ok := bindChoice(text, choices); ok {
		return eff, true, nil
	}
	if a.Chooser == nil || len(choices) != 1 || strings.TrimSpace(text) == "" {
		return protocol.AnswerEffect{}, false, nil
	}
	c := choices[0]
	if len(c.Options) < 2 {
		return protocol.AnswerEffect{}, false, nil
	}
	labels := make([]string, len(c.Options))
	for i, o := range c.Options {
		labels[i] = o.Label
	}
	i, err := a.Chooser.ChooseOption(ctx, text, c.Question, labels)
	if ctx.Err() != nil {
		return protocol.AnswerEffect{}, false, ctx.Err()
	}
	if err != nil {
		a.log().WarnContext(ctx, "goalagent: whether a turn answers an open choice could not be read; it is handled as any other", "error", err)
		return protocol.AnswerEffect{}, false, nil
	}
	if i < 0 {
		return protocol.AnswerEffect{}, false, nil
	}
	return answerWith(c, c.Options[i]), true, nil
}

// bindChoice binds a message that is exactly one option of one open choice: its label, its id, or its number in digits. It reads no word
// of any language, and a wrong binding would act for a person on a guess, so everything else is not bound. With two open choices that
// both match, nothing binds.
func bindChoice(text string, choices []protocol.OpenChoice) (protocol.AnswerEffect, bool) {
	words := normalize(text)
	if words == "" {
		return protocol.AnswerEffect{}, false
	}
	var found []protocol.AnswerEffect
	for _, c := range choices {
		var hits []protocol.Option
		for i, o := range c.Options {
			if words == normalize(o.Label) || words == normalize(o.ID) || words == strconv.Itoa(i+1) {
				hits = append(hits, o)
			}
		}
		if len(hits) == 1 {
			found = append(found, answerWith(c, hits[0]))
		}
	}
	if len(found) != 1 {
		return protocol.AnswerEffect{}, false
	}
	return found[0], true
}

func answerWith(c protocol.OpenChoice, o protocol.Option) protocol.AnswerEffect {
	return protocol.AnswerEffect{ObligationID: c.ObligationID, Version: c.Version, OptionID: o.ID, Label: o.Label}
}

// normalize lowercases and turns everything but letters, their marks and digits into single spaces.
func normalize(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r)
	}), " ")
}
