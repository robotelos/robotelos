// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Widgets made from what a capability returned (ADR 0054) travel as robotelos.surface state events like the surfaces of approvals and
// choices. Whoever writes one checks it with CheckSurface first: the protocol knows no widget and no domain, only what a surface may hold.
const (
	// SurfaceFormatA2UI is the format of a surface's messages.
	SurfaceFormatA2UI = "a2ui/1.0"
	// A2UIBasicCatalog is the A2UI catalog the surfaces use: every A2UI client renders it.
	A2UIBasicCatalog = "https://a2ui.org/specification/v1_0/catalogs/basic/catalog.json"
	// CmdSurfaceAction is what a button of a surface sends: the surface, its revision and one of its action ids (ADR 0054, decision 4).
	CmdSurfaceAction = "robotelos.surface_action"
	// MaxSurfaceBytes bounds the messages and the fallback of one surface.
	MaxSurfaceBytes = 256 << 10
	// MaxMessageSurfaces bounds the surfaces that go with one message.
	MaxMessageSurfaces = 8
	// MaxSurfaceActions bounds the action ids of one surface.
	MaxSurfaceActions = 64
	// TypeSurfacePress records that a member pressed a button of a surface (ADR 0054): which action of which revision. The server writes
	// it for an accepted CmdSurfaceAction and wakes the agent that made the surface; it is no line of the conversation.
	TypeSurfacePress = "robotelos.surface_press"
)

// SurfaceActionTarget is the target of robotelos.surface_action: the surface and the revision whose button was pressed. A press on any
// other revision than the current one is refused as stale.
type SurfaceActionTarget struct {
	SurfaceID string `json:"surface_id"`
	Revision  int    `json:"revision"`
}

// SurfaceActionContent is the content of robotelos.surface_action: one of the action ids the surface declares, and nothing else. What
// it means stays with whoever made the surface.
type SurfaceActionContent struct {
	ActionID string `json:"action_id"`
}

// SurfacePressContent is the content of a robotelos.surface_press event: the press as the server accepted it, with the message the
// surface was shown beside at that revision.
type SurfacePressContent struct {
	SurfaceID     string `json:"surface_id"`
	Revision      int    `json:"revision"`
	ActionID      string `json:"action_id"`
	AnchorEventID string `json:"anchor_event_id,omitempty"`
}

// ValidActionID tells whether id may name an action of a surface.
func ValidActionID(id string) bool { return actionID.MatchString(id) }

var (
	surfaceID = regexp.MustCompile(`^srf_[a-z][a-z0-9_.:-]{0,95}$`)
	actionID  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
)

// a2uiFields are the kinds of A2UI message a surface may hold, each with the only fields it may have; a message holds exactly one kind.
// createSurface may not ask for the data model to be sent with an action (sendDataModel): a press carries nothing but its action id.
var a2uiFields = map[string][]string{
	"createSurface":    {"surfaceId", "catalogId", "theme"},
	"updateComponents": {"surfaceId", "components"},
	"updateDataModel":  {"surfaceId", "path", "value"},
	"deleteSurface":    {"surfaceId"},
}

// shownComponents are the components of the basic catalog that a generated surface may use: ones that show, and the button. Inputs,
// which write into the data model, and media, which load from a URL, are left out until a widget needs one.
var shownComponents = []string{"Text", "Icon", "Row", "Column", "List", "Card", "Tabs", "Divider", "Button"}

// maxSurfaceMessages bounds the messages of one surface.
const maxSurfaceMessages = 16

// PressKey is the state key of the press of a button: the surface, the revision it was shown in and the action. A button is pressed once
// per revision.
func PressKey(surfaceID string, revision int, actionID string) string {
	return surfaceID + "@" + strconv.Itoa(revision) + "/" + actionID
}

// ValidSurfaceID tells whether id may name a surface that is not an obligation's.
func ValidSurfaceID(id string) bool {
	return surfaceID.MatchString(id) && !strings.HasPrefix(id, "srf_obl_")
}

// CheckSurface tells whether sc may be put into a conversation as the surface id. It holds A2UI 1.0 messages of the basic catalog,
// all about this surface, and a plain-text fallback. Keys are compared exactly, as a client reads them, and every field is one the
// check knows. Only a Button has an action, and it may only send CmdSurfaceAction with the id of one of the surface's actions: a press
// carries no capability, no input and no text, so what an action means stays with whoever made the surface. No component calls a
// function, loads from a URL or takes input. A surface of an obligation is the protocol server's alone, so it is refused here.
func CheckSurface(id string, sc SurfaceContent) error {
	if !ValidSurfaceID(id) {
		return fmt.Errorf("surface: id %q must be srf_ and lower case letters, digits and _.:-, and not an obligation's", id)
	}
	size := 0
	for _, raw := range sc.Messages {
		size += len(raw)
	}
	for _, p := range sc.Fallback {
		if b, err := json.Marshal(p); err == nil {
			size += len(b)
		}
	}
	if size > MaxSurfaceBytes || len(sc.Messages) > maxSurfaceMessages {
		return fmt.Errorf("surface: %d bytes in %d messages, more than %d bytes or %d messages", size, len(sc.Messages), MaxSurfaceBytes, maxSurfaceMessages)
	}
	if sc.Format != SurfaceFormatA2UI || sc.CatalogID != A2UIBasicCatalog {
		return fmt.Errorf("surface: format %q and catalog %q are not %s and the basic catalog", sc.Format, sc.CatalogID, SurfaceFormatA2UI)
	}
	if sc.ObligationID != "" {
		return errors.New("surface: only the server presents an obligation")
	}
	if sc.Revision < 1 {
		return errors.New("surface: the revision starts at 1")
	}
	if !hasText(sc.Fallback) {
		return errors.New("surface: a surface needs a plain-text fallback")
	}
	if len(sc.Actions) > MaxSurfaceActions {
		return fmt.Errorf("surface: %d actions, more than %d", len(sc.Actions), MaxSurfaceActions)
	}
	for i, a := range sc.Actions {
		if !actionID.MatchString(a) || slices.Contains(sc.Actions[:i], a) {
			return fmt.Errorf("surface: action id %q must be unique, lower case letters, digits, _ and -", a)
		}
	}
	if len(sc.Messages) == 0 {
		return errors.New("surface: no messages")
	}
	for _, raw := range sc.Messages {
		if err := checkA2UIMessage(id, raw, sc.Actions); err != nil {
			return err
		}
	}
	return nil
}

func hasText(parts []Part) bool {
	for _, p := range parts {
		if p.Text != nil && strings.TrimSpace(*p.Text) != "" {
			return true
		}
	}
	return false
}

// object decodes raw as a JSON object whose keys are all among allowed, compared exactly.
func object(raw json.RawMessage, what string, allowed ...string) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return nil, fmt.Errorf("surface: %s is no JSON object", what)
	}
	for k := range m {
		if !slices.Contains(allowed, k) {
			return nil, fmt.Errorf("surface: %s holds %q, want only %v", what, k, allowed)
		}
	}
	return m, nil
}

// str decodes raw as a JSON string; a missing or other value is "".
func str(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// checkA2UIMessage checks one A2UI message: its version, its kind and fields, its surface and its components.
func checkA2UIMessage(id string, raw json.RawMessage, actions []string) error {
	kinds := make([]string, 0, len(a2uiFields))
	for k := range a2uiFields {
		kinds = append(kinds, k)
	}
	m, err := object(raw, "a message", append(kinds, "version")...)
	if err != nil {
		return err
	}
	if str(m["version"]) != "1.0" {
		return errors.New(`surface: a message must say version "1.0"`)
	}
	if len(m) != 2 {
		return fmt.Errorf("surface: a message must hold exactly one of %v", kinds)
	}
	for kind, fields := range a2uiFields {
		b, ok := m[kind]
		if !ok {
			continue
		}
		body, err := object(b, kind, fields...)
		if err != nil {
			return err
		}
		if str(body["surfaceId"]) != id {
			return fmt.Errorf("surface: %s is not about %q", kind, id)
		}
		if kind == "createSurface" && str(body["catalogId"]) != A2UIBasicCatalog {
			return errors.New("surface: createSurface names another catalog")
		}
		for k, v := range body {
			if k == "components" {
				err = checkComponents(v, actions)
			} else {
				err = inert(v, kind)
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// checkComponents checks the components of an updateComponents message.
func checkComponents(raw json.RawMessage, actions []string) error {
	var comps []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &comps); err != nil {
		return errors.New("surface: components must be a list of objects")
	}
	for _, c := range comps {
		kind := str(c["component"])
		if !slices.Contains(shownComponents, kind) || str(c["id"]) == "" {
			return fmt.Errorf("surface: component %q is not one a generated surface may use (%v), or has no id", kind, shownComponents)
		}
		for k, v := range c {
			if k == "action" && kind == "Button" {
				if err := checkAction(v, actions); err != nil {
					return err
				}
				continue
			}
			if slices.Contains(active, strings.ToLower(k)) {
				return fmt.Errorf("surface: a %s holds %q, which does something", kind, k)
			}
			if err := inert(v, kind); err != nil {
				return err
			}
		}
	}
	return nil
}

// active are the keys that make a value do something rather than show something: an action, a function call. They are refused in
// any case, wherever they are, except the action of a Button.
var active = []string{"action", "functioncall", "call", "senddatamodel"}

// inert tells that raw holds no key that does something, at any depth.
func inert(raw json.RawMessage, where string) error {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return fmt.Errorf("surface: %s holds no JSON", where)
	}
	var walk func(any) error
	walk = func(v any) error {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				if slices.Contains(active, strings.ToLower(k)) {
					return fmt.Errorf("surface: %s holds %q, which does something", where, k)
				}
				if err := walk(e); err != nil {
					return err
				}
			}
		case []any:
			for _, e := range x {
				if err := walk(e); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return walk(v)
}

// checkAction allows an action that sends CmdSurfaceAction with exactly an action_id that the surface declares.
func checkAction(raw json.RawMessage, actions []string) error {
	a, err := object(raw, "an action", "event")
	if err != nil {
		return err
	}
	ev, err := object(a["event"], "an action's event", "name", "context")
	if err != nil {
		return err
	}
	if str(ev["name"]) != CmdSurfaceAction {
		return fmt.Errorf("surface: an action sends %s, not %s", ev["name"], CmdSurfaceAction)
	}
	ctx, err := object(ev["context"], "an action's context", "action_id")
	if err != nil {
		return err
	}
	if !slices.Contains(actions, str(ctx["action_id"])) {
		return errors.New("surface: an action must carry the action_id of one of the surface's actions")
	}
	return nil
}
