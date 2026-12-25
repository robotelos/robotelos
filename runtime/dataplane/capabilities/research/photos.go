// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// PhotoReader reads facts from one photo (ADR 0057 decision 2). An implementation adapts a vision model the operator chose (package
// photohttp); it is sent the photo and the names of the facts, and nothing about the account, the person or the run.
type PhotoReader interface {
	Read(ctx context.Context, q PhotoQuery) ([]PhotoFact, error)
}

// PhotoQuery is what a photo reader is asked.
type PhotoQuery struct {
	MediaType string   `json:"media_type"`
	Image     []byte   `json:"image"`
	Facts     []string `json:"facts"`
}

// How a fact was obtained.
const (
	// HowLabel is text the reader read on the item; Text holds it, and the value is written in it.
	HowLabel = "label"
	// HowSeen is what the reader saw without text that says it: a guess the person confirms before it is used.
	HowSeen = "seen"
)

// PhotoFact is one fact as a reader states it, and as it is told after the checks.
type PhotoFact struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	How   string `json:"how"`
	Text  string `json:"text,omitempty"`
}

// The bounds of what is told of a fact.
const (
	maxFactValue = 120
	maxFactText  = 300
)

// CheckFacts keeps of what a reader answered only the facts asked for, at most one per name: a label fact only when its value is written
// in its text, and otherwise as seen, without the text. A label fact wins over a seen one of the same name. It returns the kept facts in
// the order asked and the names that were not read.
func CheckFacts(asked []string, got []PhotoFact) (kept []PhotoFact, unread []string) {
	byName := map[string]PhotoFact{}
	for _, f := range got {
		name := factName(f.Name, asked)
		value := strings.TrimSpace(f.Value)
		if name == "" || value == "" || len([]rune(value)) > maxFactValue || (f.How != HowLabel && f.How != HowSeen) {
			continue
		}
		fact := PhotoFact{Name: name, Value: value, How: HowSeen}
		if text := strings.TrimSpace(f.Text); f.How == HowLabel && len([]rune(text)) <= maxFactText && writtenIn(value, text) {
			fact.How, fact.Text = HowLabel, text
		}
		if old, ok := byName[name]; ok && (old.How == HowLabel || fact.How == HowSeen) {
			continue
		}
		byName[name] = fact
	}
	for _, name := range asked {
		if f, ok := byName[name]; ok {
			kept = append(kept, f)
		} else {
			unread = append(unread, name)
		}
	}
	return kept, unread
}

// factName is the asked name a reader's name stands for, compared without case and spaces; empty when none was asked.
func factName(name string, asked []string) string {
	for _, a := range asked {
		if squeeze(a) == squeeze(name) && squeeze(a) != "" {
			return a
		}
	}
	return ""
}

// writtenIn says whether value is written in text, compared without case, spaces, dashes and dots: a type label writes "SMV 4HTX 24E" as
// well as "SMV4HTX24E".
func writtenIn(value, text string) bool {
	v := squeeze(value)
	return v != "" && strings.Contains(squeeze(text), v)
}

func squeeze(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// Photos is the provider of photos.read over a PhotoReader and the photos of the conversation.
type Photos struct {
	reader PhotoReader
	photos capabilities.Photos
	calls  *caller
}

var _ engine.Provider = (*Photos)(nil)

// NewPhotos builds the provider. photos may be set later with WithPhotos, where the conversation store is built.
func NewPhotos(r PhotoReader, cfg Config) (*Photos, error) {
	if r == nil {
		return nil, errors.New("research: photos.read needs a photo reader")
	}
	c, err := newCaller(cfg)
	if err != nil {
		return nil, err
	}
	return &Photos{reader: r, calls: c}, nil
}

// WithPhotos sets where the photos of a conversation are found.
func (p *Photos) WithPhotos(ph capabilities.Photos) *Photos {
	p.photos = ph
	return p
}

// Invoke implements engine.Provider. Only a photo that the person the run serves shared in this conversation is read: never one of
// another participant and never a link a model wrote.
func (p *Photos) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	var in struct {
		Facts   []string `json:"facts"`
		Earlier int      `json:"earlier"`
	}
	if err := read(capabilities.PhotosRead, c, &in); err != nil {
		return nil, err
	}
	var asked []string
	for _, f := range in.Facts {
		if f = strings.TrimSpace(f); f != "" && factName(f, asked) == "" {
			asked = append(asked, f)
		}
	}
	switch {
	case len(asked) == 0 || len(asked) > capabilities.MaxPhotoFacts:
		return nil, refuse(errors.New("research: a photo is read for one to eight facts"))
	case in.Earlier < 0 || in.Earlier > capabilities.MaxPhotosBack:
		return nil, refuse(errors.New("research: a photo is read from the latest four back"))
	case c.Subject == "" || c.ConversationID == "":
		return nil, refuse(errors.New("research: a photo is read only for the person who shared it, in the conversation they shared it in"))
	case p.photos == nil:
		return nil, errors.New("research: photos.read cannot find the photos of a conversation")
	}
	found, err := p.photos(ctx, c.AccountID, c.ConversationID, c.Subject, in.Earlier)
	if err != nil {
		return nil, err
	}
	if len(found) <= in.Earlier {
		return nil, refuse(errors.New("research: the person shared no such photo in this conversation"))
	}
	photo := found[in.Earlier]
	var got []PhotoFact
	if err := p.calls.do(ctx, c, func(ctx context.Context) (err error) {
		got, err = p.reader.Read(ctx, PhotoQuery{MediaType: photo.MediaType, Image: photo.Bytes, Facts: asked})
		return err
	}); err != nil {
		return nil, err
	}
	kept, unread := CheckFacts(asked, got)
	return encode(map[string]any{
		"facts": append([]PhotoFact{}, kept...), "count": len(kept), "unread": append([]string{}, unread...),
		"photo":        map[string]any{"shared_at": photo.SharedAt, "media_type": photo.MediaType, "earlier": in.Earlier},
		"retrieved_at": p.calls.cfg.Now().UTC().Format(time.RFC3339), "source": p.calls.cfg.Source,
	})
}

// Lookup implements engine.Provider: a read has no effect.
func (p *Photos) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}
