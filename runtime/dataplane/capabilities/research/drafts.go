// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/foreign"
)

// DraftWriter writes a message from what it is given (ADR 0057 decision 5). An implementation adapts a language model the operator chose
// (package drafthttp); it is sent the purpose, the recipient in general words, the facts and the person's words, and nothing about the
// account, the person or the run.
type DraftWriter interface {
	Write(ctx context.Context, q DraftQuery) (string, error)
}

// DraftQuery is what a writer is asked.
type DraftQuery struct {
	Purpose  string   `json:"purpose"`
	To       string   `json:"to"`
	Language string   `json:"language"`
	Known    []string `json:"known"`
	Said     []string `json:"said"`
}

// maxDraft bounds a draft, in characters: a message to a service, not a letter of many pages. The person is handed it word for word in one
// message, which holds at most 1000 characters (narrator.MaxTextRunes), with a few words around it.
const maxDraft = 700

// Why a draft is not given.
var (
	errUngrounded = errors.New("research: the draft names a number that nothing it was given holds")
	errDiscloses  = errors.New("research: the draft names a way to reach somebody that the person did not give")
)

// CheckDraft says whether a draft keeps to what it was written from: every word or number with a digit in it (a model, a price, a time, a
// date) is written in the facts or the person's words it was given (not in the purpose or the recipient, which the planner writes freely),
// and a way to reach somebody (a link, a mail address, a telephone number, an account) is one that
// the person gave in their own words. A writer that took a number from anywhere else made it up, and one that adds a contact discloses
// something nobody asked it to. A number written in words is not seen: code reads no language.
func CheckDraft(draft string, q DraftQuery) error {
	given := strings.Join(append(slices.Clone(q.Known), q.Said...), "\n")
	for _, word := range strings.FieldsFunc(draft, func(r rune) bool { return !isAlnum(r) }) {
		if strings.ContainsFunc(word, unicode.IsDigit) && !writtenIn(word, given) {
			return errUngrounded
		}
	}
	if _, hid := foreign.Hide(map[string]any{"outputs": map[string]any{"draft": draft}}, nil, strings.Join(q.Said, "\n")); hid {
		return errDiscloses
	}
	return nil
}

// Drafts is the provider of drafts.write over a DraftWriter.
type Drafts struct {
	writer DraftWriter
	calls  *caller
}

var _ engine.Provider = (*Drafts)(nil)

// NewDrafts builds the provider.
func NewDrafts(w DraftWriter, cfg Config) (*Drafts, error) {
	if w == nil {
		return nil, errors.New("research: drafts.write needs a writer")
	}
	c, err := newCaller(cfg)
	if err != nil {
		return nil, err
	}
	return &Drafts{writer: w, calls: c}, nil
}

// Invoke implements engine.Provider. A draft that names a number nothing it was given holds, or a contact the person did not give, is
// refused, and nothing of it is told.
func (d *Drafts) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	var in DraftQuery
	if err := read(capabilities.DraftsWrite, c, &in); err != nil {
		return nil, err
	}
	q := DraftQuery{Purpose: strings.TrimSpace(in.Purpose), To: strings.TrimSpace(in.To), Language: strings.ToLower(strings.TrimSpace(in.Language))}
	for _, k := range in.Known {
		if k = strings.TrimSpace(k); k != "" {
			q.Known = append(q.Known, k)
		}
	}
	for _, s := range in.Said {
		if s = strings.TrimSpace(s); s != "" {
			q.Said = append(q.Said, s)
		}
	}
	switch {
	case q.Purpose == "" || q.To == "":
		return nil, refuse(errors.New("research: a draft says what it is for and to whom"))
	case len(q.Language) != 2 || strings.ContainsFunc(q.Language, func(r rune) bool { return r < 'a' || r > 'z' }):
		return nil, refuse(errors.New("research: the language of a draft is a two-letter code"))
	case len(q.Known) > capabilities.MaxDraftKnown || len(q.Said) > capabilities.MaxDraftSaid:
		return nil, refuse(errors.New("research: a draft is written from at most twelve facts and six things the person said"))
	}
	var draft string
	if err := d.calls.do(ctx, c, func(ctx context.Context) (err error) {
		draft, err = d.writer.Write(ctx, q)
		return err
	}); err != nil {
		return nil, err
	}
	draft = strings.TrimSpace(draft)
	switch {
	case draft == "" || utf8.RuneCountInString(draft) > maxDraft:
		return nil, refuse(errors.New("research: the writer gave no draft of a message"))
	case strings.ContainsFunc(draft, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }):
		return nil, refuse(errors.New("research: the draft holds hidden characters"))
	}
	if err := CheckDraft(draft, q); err != nil {
		return nil, refuse(err)
	}
	return encode(map[string]any{"draft": draft, "language": q.Language, "source": d.calls.cfg.Source})
}

// Lookup implements engine.Provider: writing a draft has no effect.
func (d *Drafts) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}
