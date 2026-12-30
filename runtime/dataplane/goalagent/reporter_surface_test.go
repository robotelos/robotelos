// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// countingModel counts the calls and never writes.
type countingModel struct{ n int }

func (m *countingModel) Generate(context.Context, narrator.Request) (json.RawMessage, error) {
	m.n++
	return nil, errors.New("no model")
}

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
			json.RawMessage(`{"version":"1.0","updateComponents":{"surfaceId":"` + id + `","components":[{"id":"root","component":"Button","child":"l","action":{"event":{"name":"robotelos.surface_action","context":{"action_id":"p1"}}}},{"id":"l","component":"Text","text":"Stop"}]}}`),
		},
		Fallback: "Item one: on", Actions: []string{"p1"},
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
	if err := post("e1", listSurface("srf_list:things")); err != nil {
		t.Fatal(err)
	}
	sc, _ := surface("srf_list:things")
	if sc.Revision != 1 || sc.AnchorEventID != "e1" || len(sc.Actions) != 1 || sc.Format != protocol.SurfaceFormatA2UI {
		t.Errorf("the first widget: %+v", sc)
	}
	if err := post("e1", listSurface("srf_list:things")); err != nil {
		t.Fatal(err)
	}
	if sc, _ := surface("srf_list:things"); sc.Revision != 1 {
		t.Errorf("a repeated post made revision %d, want 1", sc.Revision)
	}
	if err := post("e2", listSurface("srf_list:things")); err != nil {
		t.Fatal(err)
	}
	if sc, _ := surface("srf_list:things"); sc.Revision != 2 || sc.AnchorEventID != "e2" {
		t.Errorf("the next report's widget: revision %d anchored to %s, want 2 and e2", sc.Revision, sc.AnchorEventID)
	}

	// A model is never asked to write a report whose widgets cannot be posted.
	counting := &countingModel{}
	r.Narrator = &narrator.Narrator{Model: counting}
	twice := []PostSurface{listSurface("srf_a"), listSurface("srf_a")}
	if err := post("e4", twice...); err == nil || counting.n != 0 {
		t.Errorf("one id twice: %v after %d model calls, want refused before any", err, counting.n)
	}
	many := make([]PostSurface, maxReportSurfaces+1)
	for i := range many {
		many[i] = listSurface(fmt.Sprintf("srf_w%d", i))
	}
	if err := post("e5", many...); err == nil || counting.n != 0 {
		t.Errorf("too many widgets: %v after %d model calls, want refused before any", err, counting.n)
	}
	r.Narrator = &narrator.Narrator{Model: silent{}}

	// A surface of the same id that another participant wrote is not taken over, and the report goes out without it.
	other, _ := json.Marshal(protocol.SurfaceContent{Format: protocol.SurfaceFormatA2UI, CatalogID: protocol.A2UIBasicCatalog, Revision: 1})
	key := "srf_theirs"
	if err := st.Update(store.WithAccount(t.Context(), "acct_test"), "c", func(tx store.Tx) error {
		_, err := tx.Append("", "", []protocol.Event{{EventID: "x1", ConversationID: "c", Type: protocol.TypeSurface, Sender: "par_someone", StateKey: &key, CreatedAt: "2026-01-01T00:00:00Z", Content: other}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := post("e6", listSurface("srf_theirs"), listSurface("srf_mine")); err != nil {
		t.Errorf("a report with another participant's widget id: %v, want it posted without that widget", err)
	}
	if theirs, _ := surface("srf_theirs"); theirs.Revision != 1 || theirs.AnchorEventID != "" {
		t.Errorf("another participant's surface was taken over: revision %d, anchor %q", theirs.Revision, theirs.AnchorEventID)
	}
	if _, n := surface("srf_mine"); n != 1 {
		t.Errorf("the report's own widget beside it: %d events, want 1", n)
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
