// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/robotelos/robotelos/protocol"
)

// renderEvent returns the line the terminal shows for an event, or false for events
// a plain terminal does not show. An approval appears as its obligation: the agent
// asked for it and the prompt says what it wants to do. The surface that presents
// the same approval to graphical clients is not printed, so the prompt is not repeated.
func renderEvent(e protocol.Event) (string, bool) {
	switch e.Type {
	case protocol.TypeMessage:
		var mc protocol.MessageContent
		if json.Unmarshal(e.Content, &mc) != nil {
			return "", false
		}
		text, ok := firstText(mc.Parts)
		if !ok {
			return "", false
		}
		return fmt.Sprintf("[%s] %s", e.Sender, text), true
	case protocol.TypeObligation:
		var oc protocol.ObligationContent
		if json.Unmarshal(e.Content, &oc) != nil || oc.Status != protocol.ObligationOpen {
			return "", false
		}
		prompt, _ := firstText(oc.Prompt)
		if oc.Target != nil && oc.Target.Summary != "" && prompt == "" {
			prompt = oc.Target.Summary
		}
		if prompt == "" {
			prompt = "an approval is needed"
		}
		return fmt.Sprintf("[%s] approval requested: %s", e.Sender, prompt), true
	}
	return "", false
}

// firstText returns the first text part, trimmed of the whitespace that would break the line.
func firstText(parts []protocol.Part) (string, bool) {
	for _, p := range parts {
		if p.Text != nil {
			return strings.TrimSpace(*p.Text), true
		}
	}
	return "", false
}
