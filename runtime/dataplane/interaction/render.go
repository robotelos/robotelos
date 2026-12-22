// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package interaction

import (
	"fmt"
	"slices"
	"strings"
)

// Render builds the user part of the model request in the tagged form the prompt
// describes: earlier messages, the ids of capabilities and the turn. Everything that comes
// from outside is escaped, so a user's words cannot close a tag and pose as instructions.
// Every provider adapter renders through here, so what the model sees is the same in the
// product and in the evaluations.
func Render(req Request) string {
	var b strings.Builder
	if len(req.History) > 0 {
		b.WriteString("<conversation>\n")
		for _, h := range req.History {
			role := "agent"
			if h.FromUser {
				role = "user"
			}
			fmt.Fprintf(&b, "<message role=%q>%s</message>\n", role, escape(h.Text))
		}
		b.WriteString("</conversation>\n")
	}
	if len(req.Capabilities) > 0 {
		escaped := make([]string, len(req.Capabilities))
		for i, c := range req.Capabilities {
			escaped[i] = escape(c)
		}
		fmt.Fprintf(&b, "<capabilities>%s</capabilities>\n", strings.Join(escaped, ", "))
	}
	for _, o := range req.OpenInput {
		fmt.Fprintf(&b, "<open_input>%s</open_input>\n", escape(o))
	}
	for _, f := range req.OpenFields {
		guess := ""
		if f.Assumed != "" {
			guess = ` guess="` + escapeAttr(f.Assumed) + `"`
		}
		format := ""
		if f.Format != "" {
			format = ` format="` + escapeAttr(f.Format) + `"`
		}
		if f.Past {
			format += ` past="true"`
		}
		fmt.Fprintf(&b, "<open_value field=\"%s\"%s%s>%s</open_value>\n", escapeAttr(f.Field), format, guess, escape(f.Description))
	}
	if slices.ContainsFunc(req.OpenFields, func(f OpenField) bool { return f.Past }) {
		b.WriteString(pastNote)
	}
	for _, k := range req.KnownFields {
		fmt.Fprintf(&b, "<known_value field=\"%s\" now=\"%s\">%s</known_value>\n", escapeAttr(k.Field), escapeAttr(k.Now), escape(k.Description))
	}
	for _, o := range req.OpenApproval {
		fmt.Fprintf(&b, "<open_approval>%s</open_approval>\n", escape(o))
	}
	for _, o := range req.OpenWork {
		fmt.Fprintf(&b, "<open_work>%s</open_work>\n", escape(o))
	}
	for _, o := range req.OpenStopped {
		fmt.Fprintf(&b, "<open_work status=\"PAUSED\">%s</open_work>\n", escape(o))
	}
	for _, o := range req.OpenPaused {
		fmt.Fprintf(&b, "<paused_work>%s</paused_work>\n", escape(o))
	}
	for _, g := range req.Goals {
		fmt.Fprintf(&b, "<goal state=\"%s\">%s</goal>\n", escapeAttr(strings.ToLower(g.State)), escape(g.Objective))
	}
	fmt.Fprintf(&b, "<input>%s</input>", escape(req.TurnText))
	if req.Correction != "" {
		fmt.Fprintf(&b, "\n<correction>%s</correction>", escape(req.Correction))
	}
	return b.String()
}

// pastNote tells how to give the day of something that has happened. It is written with such a field and not in the prompt, so that a
// turn without one reads as before.
const pastNote = `<note>A field with past="true" asks when something happened. Count back: "yesterday" or "gestern" is {"in_days":-1}, "three days ago" {"in_days":-3}. A weekday and a date are given as for any other field.</note>` + "\n"

// escapeAttr escapes what is put between the quotes of an attribute.
func escapeAttr(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

func escape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}
