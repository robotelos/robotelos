// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
)

// A press that cannot be submitted now goes back to the queue: its button was pressed once and cannot be pressed again, so failing the
// turn would lose it. A press that cannot be read is failed.
func TestAPressThatCannotBeSubmittedNowIsTriedAgain(t *testing.T) {
	a := &Agent{Conversations: memstore.New()}
	content, _ := json.Marshal(protocol.SurfacePressContent{SurfaceID: "srf_list:x.list", Revision: 1, ActionID: "stop-r0", AnchorEventID: "evt_1"})
	press := protocol.Event{EventID: "evt_p", ConversationID: "conv_gone", Type: protocol.TypeSurfacePress, Sender: "par_a", Content: content}
	if _, err := a.Press(t.Context(), nil, press); !errors.Is(err, server.ErrAgentUnavailable) {
		t.Errorf("a press whose conversation cannot be read: %v, want it given back", err)
	}
	press.Content = json.RawMessage(`{}`)
	if _, err := a.Press(t.Context(), nil, press); err == nil || errors.Is(err, server.ErrAgentUnavailable) {
		t.Errorf("an unreadable press: %v, want it failed", err)
	}
}
