// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"encoding/json"
	"testing"

	"github.com/robotelos/robotelos/protocol"
)

// A client that cannot render widgets gets the fallback, and no buttons to press.
func TestAWidgetAsTextHasNoActions(t *testing.T) {
	content, _ := json.Marshal(protocol.SurfaceContent{
		Format: protocol.SurfaceFormatA2UI, Revision: 1, Messages: []json.RawMessage{json.RawMessage(`{}`)},
		Fallback: []protocol.Part{protocol.TextPart("one")}, Actions: []string{"a1"},
	})
	var sc protocol.SurfaceContent
	if err := json.Unmarshal(asText(protocol.Event{Type: protocol.TypeSurface, Content: content}).Content, &sc); err != nil {
		t.Fatal(err)
	}
	if sc.Format != protocol.SurfaceFormatText || len(sc.Messages) != 0 || len(sc.Actions) != 0 || len(sc.Fallback) != 1 {
		t.Errorf("as text: %+v, want the fallback only", sc)
	}
}
