// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package interaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// Which piece of work (docs/architecture/robotelos-agent/DESIGN-MULTI-GOAL.md, section 6). When a wish (a stop, a wait, a go-on, a change) is
// about one piece of work and the conversation has several open, the main interpreter is left as it is: a second, small question picks
// one. The model copies a ref from a closed list that is made for this request, or says "none", and the code checks that the ref is one it
// was offered. The code reads no word of the person's language.

// None is the answer of the chooser that names no piece of work: the person is asked which.
const None = "none"

// ChooserPrompt is the version of the prompt of the chooser.
var ChooserPrompt = prompts.WorkChooser().Ref()

// Candidate is one piece of work the person might mean.
type Candidate struct {
	Ref       string // g1, g2: what the model copies
	Objective string // in the words of the work
	Status    string // ACTIVE, SUSPENDED, PLANNING or PAUSED
	Number    int    `json:",omitempty"` // its place in the list, from 1; Choose sets it
}

// ChooseRequest is what the chooser model is asked.
type ChooseRequest struct {
	PromptVersion string        `json:"promptVersion"`
	SystemPrompt  string        `json:"systemPrompt"`
	TurnText      string        `json:"turnText"`
	History       []HistoryItem `json:"history,omitempty"`
	Act           string        `json:"act"` // the act the interpreter found: CANCEL_WORK, SUSPEND_WORK, RESUME_WORK or AMEND_WORK
	Candidates    []Candidate   `json:"candidates"`
	Question      string        `json:"question,omitempty"` // with ActAnswerChoice: what the candidates are the options of
}

// ChooserModel is one structured inference. Its answer is {"ref": "g1"} or {"ref": "none"}; the schema it is held to lists the refs of the
// request (ChooseRefs).
type ChooserModel interface {
	Choose(ctx context.Context, req ChooseRequest) (json.RawMessage, error)
}

// Chooser picks the piece of work a wish is about.
type Chooser struct {
	Model      ChooserModel
	MaxHistory int // default 4
}

// ChooseRefs is the closed set of answers for the candidates: their refs and None. It is the enum of the schema the model is held to.
func ChooseRefs(candidates []Candidate) []string {
	out := make([]string, 0, len(candidates)+1)
	for _, c := range candidates {
		out = append(out, c.Ref)
	}
	return append(out, None)
}

// Choose returns the ref of the piece of work the turn is about, or "" when the model names none. A small model takes the first of the list
// when the turn names no work ("yes, please"), so a choice counts only when the model makes it again with the list in another order and
// the refs given anew. The number of a work stays, so that "the second one" is the same work both times. An answer that is not one of the refs it was offered is no answer, and is asked for once more. With fewer than two candidates there is nothing to choose and it is an error to ask.
func (c Chooser) Choose(ctx context.Context, turnText string, history []HistoryItem, act string, candidates []Candidate) (string, error) {
	if len(candidates) < 2 {
		return "", errors.New("interaction: a choice needs at least two pieces of work")
	}
	maxHist := c.MaxHistory
	if maxHist <= 0 {
		maxHist = 4
	}
	if len(history) > maxHist {
		history = history[len(history)-maxHist:]
	}
	bounded := make([]HistoryItem, len(history))
	for i, h := range history {
		bounded[i] = HistoryItem{FromUser: h.FromUser, Text: truncate(h.Text, 500)}
	}
	req := ChooseRequest{PromptVersion: ChooserPrompt, SystemPrompt: prompts.WorkChooser().Text, TurnText: truncate(turnText, 2048), History: bounded, Act: act, Candidates: slices.Clone(candidates)}
	for i := range req.Candidates {
		req.Candidates[i].Number = i + 1
	}
	first, err := c.ask(ctx, req)
	if err != nil || first == "" {
		return "", err
	}
	half := len(candidates) / 2 // turned by half, no work keeps its place: the middle of three would when reversed
	req.Candidates = append(slices.Clone(req.Candidates[half:]), req.Candidates[:half]...)
	for i := range req.Candidates {
		req.Candidates[i].Ref = candidates[i].Ref
	}
	again, err := c.ask(ctx, req)
	if err != nil {
		return "", err
	}
	for _, w := range req.Candidates {
		if w.Ref == again && candidates[w.Number-1].Ref == first {
			return first, nil
		}
	}
	return "", nil
}

// ActAnswerChoice marks a request that picks an option of an open choice, not a piece of work.
const ActAnswerChoice = "ANSWER_CHOICE"

// OptionPrompt is the version of the prompt that reads which option a turn picks.
var OptionPrompt = prompts.OptionChooser().Ref()

// ChooseOption returns the index of the option the turn picks, or -1 when it picks none of them or more than one. The options are told in
// their order, so that an answer by position can be read in any language.
func (c Chooser) ChooseOption(ctx context.Context, turnText, question string, labels []string) (int, error) {
	options := make([]Candidate, len(labels))
	for i, l := range labels {
		options[i] = Candidate{Ref: fmt.Sprintf("o%d", i+1), Objective: truncate(l, 200)}
	}
	ref, err := c.ask(ctx, ChooseRequest{
		PromptVersion: OptionPrompt, SystemPrompt: prompts.OptionChooser().Text, TurnText: truncate(turnText, 2048),
		Act: ActAnswerChoice, Question: truncate(question, 500), Candidates: options,
	})
	if err != nil || ref == "" {
		return -1, err
	}
	return slices.IndexFunc(options, func(o Candidate) bool { return o.Ref == ref }), nil
}

// ask puts the request to the model, at most twice, and holds its answer to the refs of the candidates.
func (c Chooser) ask(ctx context.Context, req ChooseRequest) (string, error) {
	allowed := ChooseRefs(req.Candidates)
	var last error
	for range 2 {
		raw, err := c.Model.Choose(ctx, req)
		if err != nil {
			last = fmt.Errorf("%w: %w", ErrUnavailable, err)
			continue
		}
		var out struct {
			Ref string `json:"ref"`
		}
		if err := json.Unmarshal(raw, &out); err != nil || !slices.Contains(allowed, out.Ref) {
			last = fmt.Errorf("%w: %q is not one of %v", ErrBadOutput, strings.TrimSpace(string(raw)), allowed)
			continue
		}
		if out.Ref == None {
			return "", nil
		}
		return out.Ref, nil
	}
	return "", last
}

// RenderChoose is what the model reads, all of it as data (escaped): the question and its options for an open choice; else the history, the works and the turn as data (escaped), and the act that was found.
func RenderChoose(req ChooseRequest) string {
	var b strings.Builder
	if req.Act == ActAnswerChoice {
		fmt.Fprintf(&b, "<question>%s</question>\n<options>\n", escape(req.Question))
		for i, c := range req.Candidates {
			fmt.Fprintf(&b, "<option ref=\"%s\" number=\"%d\">%s</option>\n", escapeAttr(c.Ref), i+1, escape(c.Objective))
		}
		fmt.Fprintf(&b, "</options>\n<input>%s</input>", escape(req.TurnText))
		return b.String()
	}
	if len(req.History) > 0 {
		b.WriteString("<conversation>\n")
		for _, h := range req.History {
			role := "assistant"
			if h.FromUser {
				role = "user"
			}
			fmt.Fprintf(&b, "<message role=%q>%s</message>\n", role, escape(h.Text))
		}
		b.WriteString("</conversation>\n")
	}
	b.WriteString("<works>\n")
	for _, c := range req.Candidates {
		fmt.Fprintf(&b, "<work ref=\"%s\" number=\"%d\" status=\"%s\">%s</work>\n", escapeAttr(c.Ref), c.Number, strings.ToLower(escapeAttr(c.Status)), escape(c.Objective))
	}
	b.WriteString("</works>\n")
	fmt.Fprintf(&b, "<act>%s</act>\n", escape(req.Act))
	fmt.Fprintf(&b, "<input>%s</input>", escape(req.TurnText))
	return b.String()
}
