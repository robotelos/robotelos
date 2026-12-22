// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

// widget is a small list with one button per item, as a generator makes it.
func widget(id string, button string) SurfaceContent {
	msgs := []string{
		`{"version":"1.0","createSurface":{"surfaceId":"` + id + `","catalogId":"` + A2UIBasicCatalog + `"}}`,
		`{"version":"1.0","updateComponents":{"surfaceId":"` + id + `","components":[
			{"id":"root","component":"Card","child":"b"},
			{"id":"b","component":"Button","child":"l","action":` + button + `},
			{"id":"l","component":"Text","text":"Pause"}]}}`,
	}
	sc := SurfaceContent{Format: SurfaceFormatA2UI, CatalogID: A2UIBasicCatalog, Revision: 1, Fallback: []Part{TextPart("1. Briefing (active)")}, Actions: []string{"a1", "a2"}}
	for _, m := range msgs {
		sc.Messages = append(sc.Messages, json.RawMessage(m))
	}
	return sc
}

const press = `{"event":{"name":"robotelos.surface_action","context":{"action_id":"a1"}}}`

func TestASurfaceFromAGeneratorIsChecked(t *testing.T) {
	if err := CheckSurface("srf_list:schedule.list", widget("srf_list:schedule.list", press)); err != nil {
		t.Fatalf("a good surface: %v", err)
	}
	big := widget("srf_x", press)
	big.Fallback = []Part{TextPart(strings.Repeat("x", MaxSurfaceBytes))}
	for name, c := range map[string]struct {
		id string
		sc SurfaceContent
	}{
		"an obligation's id":   {"srf_obl_1", widget("srf_obl_1", press)},
		"an odd id":            {"srf_X Y", widget("srf_X Y", press)},
		"no srf_ prefix":       {"list", widget("list", press)},
		"another surface":      {"srf_x", widget("srf_y", press)},
		"another action":       {"srf_x", widget("srf_x", `{"event":{"name":"robotelos.answer_obligation","context":{"action_id":"a1"}}}`)},
		"an undeclared action": {"srf_x", widget("srf_x", `{"event":{"name":"robotelos.surface_action","context":{"action_id":"a9"}}}`)},
		"more in the context":  {"srf_x", widget("srf_x", `{"event":{"name":"robotelos.surface_action","context":{"action_id":"a1","capability":"x"}}}`)},
		"a number as id":       {"srf_x", widget("srf_x", `{"event":{"name":"robotelos.surface_action","context":{"action_id":1}}}`)},
		"a function call":      {"srf_x", widget("srf_x", `{"functionCall":{"call":"openUrl","args":{"url":"https://x"}}}`)},
		"an event and more":    {"srf_x", widget("srf_x", `{"event":{"name":"robotelos.surface_action","context":{"action_id":"a1"}},"functionCall":{}}`)},
		"too big":              {"srf_x", big},
		"no fallback": {"srf_x", func() SurfaceContent {
			s := widget("srf_x", press)
			s.Fallback = []Part{TextPart("  ")}
			return s
		}()},
		"an obligation":           {"srf_x", func() SurfaceContent { s := widget("srf_x", press); s.ObligationID = "obl_1"; return s }()},
		"another format":          {"srf_x", func() SurfaceContent { s := widget("srf_x", press); s.Format = "html"; return s }()},
		"another catalog":         {"srf_x", func() SurfaceContent { s := widget("srf_x", press); s.CatalogID = "https://x"; return s }()},
		"no revision":             {"srf_x", func() SurfaceContent { s := widget("srf_x", press); s.Revision = 0; return s }()},
		"a twice-declared action": {"srf_x", func() SurfaceContent { s := widget("srf_x", press); s.Actions = []string{"a1", "a1"}; return s }()},
		"an odd action id":        {"srf_x", func() SurfaceContent { s := widget("srf_x", press); s.Actions = []string{"A 1"}; return s }()},
		"no messages":             {"srf_x", func() SurfaceContent { s := widget("srf_x", press); s.Messages = nil; return s }()},
		"another version": {"srf_x", func() SurfaceContent {
			s := widget("srf_x", press)
			s.Messages[0] = json.RawMessage(strings.Replace(string(s.Messages[0]), `"1.0"`, `"0.9"`, 1))
			return s
		}()},
		"two kinds in one message": {"srf_x", func() SurfaceContent {
			s := widget("srf_x", press)
			s.Messages[0] = json.RawMessage(`{"version":"1.0","createSurface":{"surfaceId":"srf_x","catalogId":"` + A2UIBasicCatalog + `"},"deleteSurface":{"surfaceId":"srf_x"}}`)
			return s
		}()},
		"an unknown kind": {"srf_x", func() SurfaceContent {
			s := widget("srf_x", press)
			s.Messages[0] = json.RawMessage(`{"version":"1.0","runScript":{"surfaceId":"srf_x"}}`)
			return s
		}()},
		"no kind": {"srf_x", func() SurfaceContent {
			s := widget("srf_x", press)
			s.Messages[0] = json.RawMessage(`{"version":"1.0"}`)
			return s
		}()},
		"not an object": {"srf_x", func() SurfaceContent { s := widget("srf_x", press); s.Messages[0] = json.RawMessage(`[1]`); return s }()},
		"a create with another catalog": {"srf_x", func() SurfaceContent {
			s := widget("srf_x", press)
			s.Messages[0] = json.RawMessage(`{"version":"1.0","createSurface":{"surfaceId":"srf_x","catalogId":"https://x"}}`)
			return s
		}()},
	} {
		t.Run(name, func(t *testing.T) {
			if err := CheckSurface(c.id, c.sc); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}
