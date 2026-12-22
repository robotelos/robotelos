// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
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
)

var (
	surfaceID = regexp.MustCompile(`^srf_[a-z][a-z0-9_.:-]{0,95}$`)
	actionID  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
)

// a2uiMessages are the kinds of A2UI message a surface may hold; each message holds exactly one.
var a2uiMessages = []string{"createSurface", "updateComponents", "updateDataModel", "deleteSurface"}

// CheckSurface tells whether sc may be put into a conversation as the surface id. It holds A2UI 1.0 messages of the basic catalog,
// all about this surface, and a plain-text fallback. A button may only send CmdSurfaceAction with the id of one of the surface's actions,
// and nothing else, so a press carries no capability, no input and no text: what an action means stays with whoever made the surface.
// A surface of an obligation is the protocol server's alone, so it is refused here.
func CheckSurface(id string, sc SurfaceContent) error {
	if !surfaceID.MatchString(id) || strings.HasPrefix(id, "srf_obl_") {
		return fmt.Errorf("surface: id %q must be srf_ and lower case letters, digits and _.:-, and not an obligation's", id)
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
	for i, a := range sc.Actions {
		if !actionID.MatchString(a) || slices.Contains(sc.Actions[:i], a) {
			return fmt.Errorf("surface: action id %q must be unique, lower case letters, digits, _ and -", a)
		}
	}
	if len(sc.Messages) == 0 {
		return errors.New("surface: no messages")
	}
	size := 0
	for _, p := range sc.Fallback {
		if p.Text != nil {
			size += len(*p.Text)
		}
	}
	for _, raw := range sc.Messages {
		size += len(raw)
		if err := checkA2UIMessage(id, raw, sc.Actions); err != nil {
			return err
		}
	}
	if size > MaxSurfaceBytes {
		return fmt.Errorf("surface: %d bytes, more than %d", size, MaxSurfaceBytes)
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

// checkA2UIMessage checks one A2UI message: its version, its kind, its surface and the actions of its components.
func checkA2UIMessage(id string, raw json.RawMessage, actions []string) error {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("surface: a message is no JSON object: %w", err)
	}
	if string(m["version"]) != `"1.0"` {
		return errors.New(`surface: a message must say version "1.0"`)
	}
	kind := ""
	for k := range m {
		switch {
		case k == "version":
		case slices.Contains(a2uiMessages, k) && kind == "":
			kind = k
		default:
			return fmt.Errorf("surface: a message holds %q, want exactly one of %v", k, a2uiMessages)
		}
	}
	if kind == "" {
		return fmt.Errorf("surface: a message holds none of %v", a2uiMessages)
	}
	var body struct {
		SurfaceID  string                       `json:"surfaceId"`
		CatalogID  string                       `json:"catalogId"`
		Components []map[string]json.RawMessage `json:"components"`
	}
	if err := json.Unmarshal(m[kind], &body); err != nil {
		return fmt.Errorf("surface: %s: %w", kind, err)
	}
	if body.SurfaceID != id {
		return fmt.Errorf("surface: %s is about %q, not %q", kind, body.SurfaceID, id)
	}
	if kind == "createSurface" && body.CatalogID != A2UIBasicCatalog {
		return fmt.Errorf("surface: createSurface names catalog %q", body.CatalogID)
	}
	for _, c := range body.Components {
		a, ok := c["action"]
		if !ok {
			continue
		}
		if err := checkAction(a, actions); err != nil {
			return err
		}
	}
	return nil
}

// checkAction allows an action that sends CmdSurfaceAction with exactly an action_id that the surface declares.
func checkAction(raw json.RawMessage, actions []string) error {
	var a struct {
		Event *struct {
			Name    string            `json:"name"`
			Context map[string]string `json:"context"`
		} `json:"event"`
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil || a.Event == nil {
		return errors.New("surface: a component's action may only send an event")
	}
	if a.Event.Name != CmdSurfaceAction {
		return fmt.Errorf("surface: a component's action sends %q, not %s", a.Event.Name, CmdSurfaceAction)
	}
	if len(a.Event.Context) != 1 || !slices.Contains(actions, a.Event.Context["action_id"]) {
		return errors.New("surface: a component's action must carry only the action_id of one of the surface's actions")
	}
	return nil
}
