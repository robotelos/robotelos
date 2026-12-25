// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// PhotosRead is the id of the capability that reads facts from a photo the person shared in the conversation (ADR 0057 decision 2):
// text on a label, or what can be seen. It names no provider: package research runs it over whatever photo reader the operator wired,
// and an engine without one does not offer it.
const PhotosRead = "photos.read"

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
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"facts"},
			"properties": map[string]any{
				"facts": map[string]any{
					"type": "array", "minItems": 1.0, "maxItems": float64(MaxPhotoFacts), "items": map[string]any{"type": "string", "minLength": 2.0, "maxLength": 40.0},
					"description": "What to read, in one to four general words each, such as maker, model, error code or visible damage.",
				},
				"earlier": map[string]any{
					"type": "integer", "minimum": 0.0, "maximum": float64(MaxPhotosBack),
					"description": "Only when the person means an earlier photo: how many of their photos back, 1 for the one before the latest. Leave it out for the latest.",
				},
			},
		},
		Outputs:  []string{"facts", "count", "unread", "photo", "retrieved_at", "source"},
		Internal: []string{"source"}, RetrySafe: true, NoWatch: true, Kind: taskplanner.KindQuery,
		Outcome: &taskplanner.Outcome{Field: "count", Op: "exists"},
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

// photoWindow is how many timeline events back a photo is looked for.
const photoWindow = 500

// ConversationPhotos finds photos in the journal of the conversation: only the person's own messages, never an agent's, and only parts
// that are photos. A photo of another participant is never found.
func ConversationPhotos(st store.Store) Photos {
	return func(ctx context.Context, account, conversation, person string, back int) ([]Photo, error) {
		var out []Photo
		err := st.View(store.WithAccount(ctx, account), conversation, func(rd store.Reader) error {
			events, _ := rd.TimelineTail(photoWindow)
			for i := len(events) - 1; i >= 0 && len(out) <= back; i-- {
				e := events[i].Event
				if e.Type != protocol.TypeMessage || e.Sender != person {
					continue
				}
				var c protocol.MessageContent
				if json.Unmarshal(e.Content, &c) != nil || c.Agent != nil {
					continue
				}
				for j := len(c.Parts) - 1; j >= 0 && len(out) <= back; j-- {
					if p := c.Parts[j]; p.IsPhoto() && protocol.CheckPhoto(p) == nil {
						out = append(out, Photo{EventID: e.EventID, SharedAt: e.CreatedAt, MediaType: strings.ToLower(strings.TrimSpace(p.MediaType)), Bytes: p.Raw})
					}
				}
			}
			return nil
		})
		return out, err
	}
}
