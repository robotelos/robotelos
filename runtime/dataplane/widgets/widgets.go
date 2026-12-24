// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package widgets renders a capability's result into a prefabricated widget (ADR 0054): a list or a table of the A2UI basic catalog,
// with a plain-text fallback. What fills it is declared by the capability's owner (taskplanner.Presentation), and every value comes from
// the result itself: no model writes a widget, and no label is written, so it reads the same in every language.
package widgets

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// markdownEscaper escapes what makes emphasis, code, a heading, a link, an image or HTML in Markdown.
var markdownEscaper = strings.NewReplacer(
	`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "<", `\<`, ">", `\>`, "#", `\#`, "~", `\~`, "|", `\|`,
)

// MaxItems is how many items a widget shows; the words of the report tell about the rest.
const MaxItems = 10

// maxValue is how many characters of one value a widget shows.
const maxValue = 120

// Surface is a rendered widget, ready to be posted with a report (goalagent.PostSurface).
type Surface struct {
	ID       string
	Messages []json.RawMessage
	Fallback string
	// Actions are the buttons of the items, by the action id their press sends: what each does is kept by whoever posts the widget, and
	// never sent to a client.
	Actions []Action
}

// Action is what the button ID of one item does: Capability with Input, made from that item. Title is the item's title, which tells what
// the press is about.
type Action struct {
	ID         string
	Capability string
	Input      json.RawMessage
	Title      string
}

// ErrNothing says that the result holds nothing the widget can show: no items, or none with a value.
var ErrNothing = errors.New("widgets: nothing to show")

// ID is the surface id of the widget that shows capability's result: one per capability in a conversation, so a later result of it
// replaces the widget (ADR 0054, decision 6).
func ID(p taskplanner.Presentation, capability string) string {
	return p.SurfaceID(capability)
}

// Render renders the result of capability, the value of the output p.From, into its widget. refs are the identifiers of its items, in
// their order (p.Refs): they go into what the buttons do and nowhere else. An item without one has no button that needs it. A text that may
// come from anybody shows no link, address or number (narrator.WithoutContacts); own says that the person wrote it themselves. What a button
// sends is the item's own value either way.
func Render(capability string, p taskplanner.Presentation, value json.RawMessage, refs []string, own bool) (Surface, error) {
	var items []map[string]any
	if err := json.Unmarshal(value, &items); err != nil {
		return Surface{}, fmt.Errorf("widgets: %s of %s is not a list of objects: %w", p.From, capability, err)
	}
	if len(refs) != len(items) { // not one for each item: which is whose is not known
		refs = nil
	}
	if len(items) > MaxItems {
		items = items[:MaxItems]
	}
	id := ID(p, capability)
	var (
		rows     []string
		comps    []map[string]any
		fallback []string
		actions  []Action
	)
	for n, item := range items {
		sent := item
		if !own {
			item, _ = narrator.WithoutContacts(copied(item)).(map[string]any)
		}
		row := fmt.Sprintf("r%d", len(rows))
		var (
			cells []string
			parts []string
		)
		switch p.Widget {
		case taskplanner.WidgetList:
			title := member(item, p.Title)
			if title == "" {
				continue
			}
			lines := []string{row + "_t"}
			comps = append(comps, text(row+"_t", title, ""))
			parts = append(parts, title)
			var details []string
			for _, d := range p.Details {
				if v := member(item, d); v != "" {
					details = append(details, v)
				}
			}
			if len(details) > 0 {
				lines = append(lines, row+"_d")
				comps = append(comps, text(row+"_d", strings.Join(details, " · "), "caption"))
				parts = append(parts, details...)
			}
			comps = append(comps, map[string]any{"id": row + "_c", "component": "Column", "children": lines})
			cells = append(cells, row+"_c")
			if icon, ok := p.Icons[member(sent, p.Status)]; ok {
				comps = append(comps, map[string]any{"id": row + "_i", "component": "Icon", "name": icon})
				cells = append([]string{row + "_i"}, cells...)
			}
			for _, a := range p.Actions {
				input, ok := actionInput(sent, a, member(sent, p.Status), refOf(refs, n))
				if !ok {
					continue
				}
				aid := a.ID + "-" + row
				button := row + "_" + a.ID
				comps = append(comps,
					map[string]any{"id": button + "_i", "component": "Icon", "name": a.Icon},
					map[string]any{
						"id": button, "component": "Button", "child": button + "_i", "variant": "borderless",
						"action": map[string]any{"event": map[string]any{"name": protocol.CmdSurfaceAction, "context": map[string]any{"action_id": aid}}},
					},
				)
				cells = append(cells, button)
				actions = append(actions, Action{ID: aid, Capability: a.Capability, Input: input, Title: title})
			}
		case taskplanner.WidgetTable:
			values := make([]string, len(p.Details))
			for j, d := range p.Details {
				values[j] = member(item, d)
				if values[j] != "" {
					parts = append(parts, values[j])
				}
			}
			if len(parts) == 0 {
				continue
			}
			for j, v := range values {
				cell := fmt.Sprintf("%s_%d", row, j)
				comps = append(comps, text(cell, v, ""))
				cells = append(cells, cell)
			}
		default:
			return Surface{}, fmt.Errorf("widgets: no widget %q", p.Widget)
		}
		comps = append(comps, map[string]any{"id": row, "component": "Row", "children": cells})
		rows = append(rows, row)
		fallback = append(fallback, strconv.Itoa(len(rows))+". "+strings.Join(parts, " · "))
	}
	if len(rows) == 0 {
		return Surface{}, ErrNothing
	}
	comps = append([]map[string]any{
		{"id": "root", "component": "Card", "child": "rows"},
		{"id": "rows", "component": "Column", "children": rows},
	}, comps...)
	msgs := []any{
		map[string]any{"version": "1.0", "createSurface": map[string]any{"surfaceId": id, "catalogId": protocol.A2UIBasicCatalog}},
		map[string]any{"version": "1.0", "updateComponents": map[string]any{"surfaceId": id, "components": comps}},
	}
	out := Surface{ID: id, Fallback: strings.Join(fallback, "\n"), Actions: actions}
	for _, m := range msgs {
		b, err := json.Marshal(m)
		if err != nil {
			return Surface{}, fmt.Errorf("widgets: encode %s: %w", id, err)
		}
		out.Messages = append(out.Messages, b)
	}
	sc := protocol.SurfaceContent{Format: protocol.SurfaceFormatA2UI, CatalogID: protocol.A2UIBasicCatalog, Revision: 1, Messages: out.Messages, Fallback: []protocol.Part{protocol.TextPart(out.Fallback)}, Actions: out.ActionIDs()}
	if err := protocol.CheckSurface(id, sc); err != nil {
		return Surface{}, fmt.Errorf("widgets: %w", err)
	}
	return out, nil
}

// copied is a copy of what JSON decoded.
func copied(v map[string]any) map[string]any {
	out := maps.Clone(v)
	for k, e := range out {
		out[k] = copyOf(e)
	}
	return out
}

func copyOf(v any) any {
	switch v := v.(type) {
	case map[string]any:
		return copied(v)
	case []any:
		out := slices.Clone(v)
		for i, e := range out {
			out[i] = copyOf(e)
		}
		return out
	}
	return v
}

// text is a Text component of s. A2UI's Text reads simple Markdown, so what is markup in s is escaped: a value shows as it is and
// never becomes emphasis, a heading or a link, whoever wrote it (a web page, for one).
func escapeMarkdown(s string) string {
	s = markdownEscaper.Replace(s)
	// A value that starts like an item of a list starts one: its marker is escaped.
	digits := len(s) - len(strings.TrimLeft(s, "0123456789"))
	switch {
	case s == "-", s == "+", strings.HasPrefix(s, "- "), strings.HasPrefix(s, "+ "):
		return `\` + s
	case digits > 0 && digits <= 9 && digits < len(s) && (s[digits] == '.' || s[digits] == ')') && (digits+1 == len(s) || s[digits+1] == ' '):
		return s[:digits] + `\` + s[digits:]
	}
	return s
}

func text(id, s, variant string) map[string]any {
	m := map[string]any{"id": id, "component": "Text", "text": escapeMarkdown(s)}
	if variant != "" {
		m["variant"] = variant
	}
	return m
}

// member reads the member at path ("last.at") of item as text: a string as it is, a number as written, true and false as they are;
// a list, an object or nothing is "". Its white space is one blank, so it stays on one line, and it is cut to maxValue characters.
func member(item map[string]any, path string) string {
	if path == "" {
		return ""
	}
	var v any = item
	for k := range strings.SplitSeq(path, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return ""
		}
		v = m[k]
	}
	s := ""
	switch x := v.(type) {
	case string:
		s = strings.Join(strings.Fields(x), " ")
	case float64:
		s = strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		s = strconv.FormatBool(x)
	}
	if r := []rune(s); len(r) > maxValue {
		s = string(r[:maxValue-1]) + "…"
	}
	return s
}

// ActionIDs are the ids of the widget's buttons, as the surface declares them.
func (s Surface) ActionIDs() []string {
	ids := make([]string, len(s.Actions))
	for i, a := range s.Actions {
		ids[i] = a.ID
	}
	return ids
}

// refOf is the identifier of item n, "" for none.
func refOf(refs []string, n int) string {
	if n >= len(refs) {
		return ""
	}
	return refs[n]
}

// actionInput makes the input of action a for item, whose status is status: each field from its member, as the value it has (a string,
// a number or true or false). The item has no button when the action is not offered for its status, or when a member or the identifier it
// needs is missing.
func actionInput(item map[string]any, a taskplanner.WidgetAction, status, ref string) (json.RawMessage, bool) {
	if len(a.When) > 0 && !slices.Contains(a.When, status) {
		return nil, false
	}
	in := map[string]any{}
	if a.Ref != "" {
		if ref == "" {
			return nil, false
		}
		in[a.Ref] = ref
	}
	for field, path := range a.Input {
		var v any = item
		for k := range strings.SplitSeq(path, ".") {
			m, ok := v.(map[string]any)
			if !ok {
				return nil, false
			}
			v = m[k]
		}
		switch x := v.(type) {
		case string:
			if x == "" {
				return nil, false
			}
		case float64, bool:
		default:
			return nil, false
		}
		in[field] = v
	}
	raw, err := json.Marshal(in)
	return raw, err == nil
}
