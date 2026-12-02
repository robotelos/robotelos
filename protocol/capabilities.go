// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package protocol

import (
	"encoding/json"
	"slices"
)

// What a client reports about itself in initialize and update_capabilities (proposal section 9).
// A client on a WebSocket, over gRPC or over the data lane of a WebRTC room says the same thing in
// the same way: it reports whether it can render a widget (an A2UI surface), and the server sends it
// accordingly.

const (
	// OpUpdateCapabilities replaces the capabilities in force for the connection.
	OpUpdateCapabilities = "update_capabilities"

	// SurfaceFormatText is the format of a surface that carries only its plain-text fallback: what
	// a client that cannot render a widget is sent.
	SurfaceFormatText = "text"

	// DowngradeSurfacesAsText is reported in initialize and update_capabilities when the server
	// sends widgets to this connection as text (no silent downgrade, proposal 9.2 rule 4).
	DowngradeSurfacesAsText = "surfaces_as_text"

	// ReasonCapabilitiesChanged is the reason of a resnapshot_required push after a change of
	// capabilities that makes the client's copy of the state incomplete.
	ReasonCapabilitiesChanged = "capabilities_changed"
)

// ClientCapabilities is the part of a client's capabilities that the server acts on. Unknown keys are
// ignored by the server and may be sent.
type ClientCapabilities struct {
	UI       *UICapabilities       `json:"ui,omitempty"`
	Delivery *DeliveryCapabilities `json:"delivery,omitempty"`
}

// UICapabilities says what the client can show. Surfaces lists the widget formats it renders; an
// empty list says that it renders none, and it is then sent the plain text.
type UICapabilities struct {
	Surfaces []SurfaceCapability `json:"surfaces"`
}

// SurfaceCapability is one widget format a client renders.
type SurfaceCapability struct {
	Format   string   `json:"format"`
	Versions []string `json:"versions,omitempty"`
	Catalogs []string `json:"catalogs,omitempty"`
}

// DeliveryCapabilities are about how the client wants to be sent things.
type DeliveryCapabilities struct {
	Ephemeral bool `json:"ephemeral,omitempty"`
}

// A2UI10 is the widget format the server produces.
var A2UI10 = SurfaceCapability{Format: "a2ui", Versions: []string{"1.0"}}

// Raw is the capabilities as the JSON that initialize carries. A nil list of surfaces is sent as an
// empty one: reporting that nothing can be rendered is not the same as reporting nothing.
func (c ClientCapabilities) Raw() json.RawMessage {
	if c.UI != nil && c.UI.Surfaces == nil {
		c.UI = &UICapabilities{Surfaces: []SurfaceCapability{}}
	}
	b, err := json.Marshal(c)
	if err != nil {
		return nil // cannot happen: the types are plain data
	}
	return b
}

// SurfaceSupport reads what the capabilities say about widgets. Declared is false when the client
// said nothing about the UI (ui absent); then it has not reported, which is not the same as being
// unable. Renders is true when it lists the format a2ui in version 1.0.
func SurfaceSupport(caps json.RawMessage) (declared, renders bool) {
	if len(caps) == 0 {
		return false, false
	}
	var c struct {
		UI *struct {
			Surfaces []SurfaceCapability `json:"surfaces"`
		} `json:"ui"`
	}
	if json.Unmarshal(caps, &c) != nil || c.UI == nil {
		return false, false
	}
	for _, s := range c.UI.Surfaces {
		if s.Format != A2UI10.Format {
			continue
		}
		if slices.Contains(s.Versions, A2UI10.Versions[0]) {
			return true, true
		}
	}
	return true, false
}

// UpdateCapabilitiesRequest is the body of update_capabilities.
type UpdateCapabilitiesRequest struct {
	Capabilities json.RawMessage `json:"capabilities"`
}

// UpdateCapabilitiesResult says what is agreed after the update.
type UpdateCapabilitiesResult struct {
	Agreed     map[string]any `json:"agreed"`
	Downgrades []string       `json:"downgrades"`
}
