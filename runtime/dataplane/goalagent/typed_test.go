// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"encoding/json"
	"testing"

	"github.com/robotelos/robotelos/protocol"
)

// Only a message whose content reads as a message and carries no modality is typed (robotelos/robotelos#522): a spoken message, a
// modality this agent does not know, and content that cannot be read are not.
func TestTypedOnlyForReadableContentWithoutModality(t *testing.T) {
	content := func(modality string) json.RawMessage {
		raw, err := json.Marshal(protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart("yes")}, Modality: modality})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	for name, tc := range map[string]struct {
		content json.RawMessage
		want    bool
	}{
		"typed":                {content(""), true},
		"spoken":               {content(protocol.ModalityVoice), false},
		"unknown modality":     {content("phone"), false},
		"not JSON":             {json.RawMessage(`yes`), false},
		"array":                {json.RawMessage(`["yes"]`), false},
		"object not a message": {json.RawMessage(`{"parts":"yes"}`), false},
		"empty":                {nil, false},
		"blank":                {json.RawMessage("  \n"), false},
	} {
		t.Run(name, func(t *testing.T) {
			e := protocol.Event{EventID: "evt_1", Type: protocol.TypeMessage, Sender: "par_owner", Content: tc.content}
			if got := typed(e); got != tc.want {
				t.Errorf("typed(%s) = %v, want %v", e.Content, got, tc.want)
			}
		})
	}
}
