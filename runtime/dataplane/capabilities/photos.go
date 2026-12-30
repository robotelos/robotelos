// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// PhotosRead is the id of the capability that reads facts from a photo the person shared in the conversation (ADR 0057 decision 2):
// text on a label, or what can be seen. It names no provider: package research runs it over whatever photo reader the operator wired,
// and an engine without one does not offer it.
const PhotosRead = "photos.read"

// FactLinesType is the type of facts found by a step, written as "name: value" lines: what photos.read read as text, what drafts.write
// names. Whatever finds such facts may produce it, so the name says nothing of a photo.
const FactLinesType = "fact_lines"

// The bounds of one fact line: a name of at most MaxFactName characters, ": " and a value of at most MaxFactValue. MaxFactLine is what an
// input that takes such lines must hold, so that every line a step found can be bound.
const (
	MaxFactName  = 40
	MaxFactValue = 120
	MaxFactLine  = MaxFactName + 2 + MaxFactValue
)

// MaxPhotoFacts is how many facts one read asks for; MaxPhotosBack is how far back a read may reach (0 is the latest photo).
const (
	MaxPhotoFacts = 8
	MaxPhotosBack = 4
)

func photosRead() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: PhotosRead, Version: "1",
		Description: "Reads facts from a photo the person shared here: text on a label (maker, model, an error code) or what can be seen. " +
			"Each fact says if it was read as text, with the text, or only seen; a seen fact is a guess the person confirms first. It sends nothing.",
		Kind: taskplanner.KindQuery,
		Input: taskplanner.Input{
			InputSchema: map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"facts"},
				"properties": map[string]any{
					"facts": map[string]any{
						"type": "array", "minItems": 1.0, "maxItems": float64(MaxPhotoFacts), "items": map[string]any{"type": "string", "minLength": 2.0, "maxLength": float64(MaxFactName)},
						"description": "What to read, in one to four general words each, such as maker, model, error code or visible damage.",
					},
					"earlier": map[string]any{
						"type": "integer", "minimum": 0.0, "maximum": float64(MaxPhotosBack),
						"description": "Only when the person means an earlier photo: how many of their photos back, 1 for the one before the latest. Leave it out for the latest.",
					},
				},
			},
		},
		Result: taskplanner.Result{
			Telling:  photoTelling,
			Outputs:  []string{"facts", "lines", "guesses", "count", "unread", "photo", "retrieved_at", "source"},
			Internal: []string{"source"},
			// Only what was read as text is a typed fact that a later step can be given: lines holds the facts as "name: value", the form an
			// input takes. A guess has no type and no line, so the capability graph never binds it, and a value the planner copies from it is
			// not the person's (ADR 0057 decision 2).
			OutputTypes: map[string]taskplanner.PortType{"lines": {Type: FactLinesType}},
			Outcome:     &taskplanner.Outcome{Field: "count", Op: "exists"},
		},
		Rules:      taskplanner.Rules{RetrySafe: true},
		Repetition: taskplanner.Repetition{NoWatch: true},
		Presents: &taskplanner.Presentation{
			Widget: taskplanner.WidgetList, From: "facts", Title: "value", Details: []string{"name", "text"},
			Status: "how", Icons: map[string]string{"label": "check", "seen": "info"},
		},
	}
}

// Photo is a photo a person shared in a message.
type Photo struct {
	EventID   string
	SharedAt  string // RFC 3339, as the journal wrote it
	MediaType string
	Bytes     []byte
}

// Photos finds the photos the person shared in one conversation, the latest first: at most back+1 of them.
type Photos func(ctx context.Context, account, conversation, person string, back int) ([]Photo, error)

// photoPage is how many timeline events one read of the journal holds, and photoWindow how many are looked through at most: a message
// may be up to the message limit, so the journal is read back a page at a time, and stops when enough photos were found.
const (
	photoPage   = 50
	photoWindow = 400
)

// ConversationPhotos finds photos in the journal of the conversation: only the person's own messages, never an agent's, and only parts
// that are photos. A photo of another participant is never found.
func ConversationPhotos(st store.Store) Photos {
	return func(ctx context.Context, account, conversation, person string, back int) ([]Photo, error) {
		var out []Photo
		err := st.View(store.WithAccount(ctx, account), conversation, func(rd store.Reader) error {
			events, older := rd.TimelineTail(photoPage)
			for looked := len(events); ; {
				out = append(out, photosOf(events, person, back+1-len(out))...)
				if len(out) > back || older <= 1 || looked >= photoWindow {
					return nil
				}
				from := uint64(0)
				if older > photoPage {
					from = older - 1 - photoPage
				}
				events = slices.DeleteFunc(rd.Range(from, int(older-1-from)), func(e store.StoredEvent) bool { return e.Event.IsState() })
				older, looked = from+1, looked+len(events)
				if len(events) == 0 && from == 0 {
					return nil
				}
			}
		})
		return out, err
	}
}

// photosOf is at most n photos the person shared in the events, the latest first.
func photosOf(events []store.StoredEvent, person string, n int) []Photo {
	var out []Photo
	for i := len(events) - 1; i >= 0 && len(out) < n; i-- {
		e := events[i].Event
		if e.Type != protocol.TypeMessage || e.Sender != person {
			continue
		}
		var c protocol.MessageContent
		if json.Unmarshal(e.Content, &c) != nil || c.Agent != nil {
			continue
		}
		for j := len(c.Parts) - 1; j >= 0 && len(out) < n; j-- {
			if p := c.Parts[j]; p.IsPhoto() && protocol.CheckPhoto(p) == nil {
				out = append(out, Photo{EventID: e.EventID, SharedAt: e.CreatedAt, MediaType: protocol.PhotoType(p), Bytes: p.Raw})
			}
		}
	}
	return out
}
