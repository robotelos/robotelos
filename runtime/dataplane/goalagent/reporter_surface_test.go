// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// silent is a model that never writes: the reports below use their fixed sentence.
type silent struct{}

func (silent) Generate(context.Context, narrator.Request) (json.RawMessage, error) {
	return nil, errors.New("no model")
}

func listSurface(id string) PostSurface {
	return PostSurface{
		ID: id,
		Messages: []json.RawMessage{
			json.RawMessage(`{"version":"1.0","createSurface":{"surfaceId":"` + id + `","catalogId":"` + protocol.A2UIBasicCatalog + `"}}`),
			json.RawMessage(`{"version":"1.0","updateComponents":{"surfaceId":"` + id + `","components":[{"id":"root","component":"Button","child":"l","action":{"event":{"name":"robotelos.surface_action","context":{"action_id":"p1"}}}},{"id":"l","component":"Text","text":"Pause"}]}}`),
		},
		Fallback: "Briefing: active", Actions: []string{"p1"},
	}
}

// A report posts its widgets with its message, in one go: each surface is anchored to the message, the next report's widget of the same
// id is its next revision, a repeated post posts nothing again, and a widget the protocol refuses posts nothing at all.
func TestAReportPostsItsWidgetsWithItsMessage(t *testing.T) {
	st := conversationWithAgent(t)
	r := Reporter{Conversations: st, Narrator: &narrator.Narrator{Model: silent{}}}
	post := func(event string, surfaces ...PostSurface) error {
		in, err := json.Marshal(postInput{
			ConversationID: "c", AgentID: "a", EventID: event, Surfaces: surfaces,
			Facts: []narrator.Fact{{ID: "f1", Kind: narrator.KindWorkResumed}},
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = r.Invoke(t.Context(), engine.Call{AccountID: "acct_test", Input: in})
		return err
	}
	surface := func(id string) (protocol.SurfaceContent, int) {
		var sc protocol.SurfaceContent
		n := 0
		if err := st.View(store.WithAccount(t.Context(), "acct_test"), "c", func(rd store.Reader) error {
			ev, ok := rd.Latest(protocol.TypeSurface, id)
			if ok {
				n = 1
				return json.Unmarshal(ev.Event.Content, &sc)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return sc, n
	}
	if err := post("e1", listSurface("srf_list:schedules")); err != nil {
		t.Fatal(err)
	}
	sc, _ := surface("srf_list:schedules")
	if sc.Revision != 1 || sc.AnchorEventID != "e1" || len(sc.Actions) != 1 || sc.Format != protocol.SurfaceFormatA2UI {
		t.Errorf("the first widget: %+v", sc)
	}
	if err := post("e1", listSurface("srf_list:schedules")); err != nil {
		t.Fatal(err)
	}
	if sc, _ := surface("srf_list:schedules"); sc.Revision != 1 {
		t.Errorf("a repeated post made revision %d, want 1", sc.Revision)
	}
	if err := post("e2", listSurface("srf_list:schedules")); err != nil {
		t.Fatal(err)
	}
	if sc, _ := surface("srf_list:schedules"); sc.Revision != 2 || sc.AnchorEventID != "e2" {
		t.Errorf("the next report's widget: revision %d anchored to %s, want 2 and e2", sc.Revision, sc.AnchorEventID)
	}

	bad := listSurface("srf_bad")
	bad.Actions = nil // its button names an action it does not declare
	if err := post("e3", bad); err == nil {
		t.Fatal("a widget the protocol refuses was posted")
	}
	if _, n := surface("srf_bad"); n != 0 {
		t.Error("the refused widget is in the conversation")
	}
	if err := st.View(store.WithAccount(t.Context(), "acct_test"), "c", func(rd store.Reader) error {
		if rd.HasEvent("e3") {
			t.Error("the message of a refused widget was posted without it")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
