// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// HistoryItem is one earlier message, already bounded by the caller.
type HistoryItem struct {
	FromUser bool   `json:"fromUser"`
	Text     string `json:"text"`
}

// DoneStep is a step that took effect: what the planner may not do again and may depend on.
type DoneStep struct {
	Key        string          `json:"key"`
	Capability string          `json:"capability"`
	Input      json.RawMessage `json:"input"`
	// Stale says that what the step did rests on a fact that has changed since: it took effect and is
	// not undone, but the new plan must not build on it.
	Stale bool `json:"stale,omitempty"`
}

// PlanningInput is everything a planning call is made from. The caller freezes it into the
// Operation that makes the call, so that a restart asks the model the same question.
type PlanningInput struct {
	Catalog []CapabilityDef `json:"catalog"` // only what the account may use, filtered before this point
	Now     time.Time       `json:"now"`     // an instant; it is shown in Zone
	Zone    string          `json:"zone"`    // an IANA time zone name, the account's
	Request string          `json:"request"`
	History []HistoryItem   `json:"history,omitempty"`
	// Done lists the steps of the plan that is running that took effect, and Change is what the person
	// said that changes what is wanted. Both are set when the plan is revised and are empty for a
	// first plan: the planner then plans only what is still needed.
	Done []DoneStep `json:"done,omitempty"`
	// Unchanged lists the steps nobody has sent that a change of facts does not touch: they stay as
	// they are, and the planner does not plan them again.
	Unchanged []DoneStep `json:"unchanged,omitempty"`
	Change    string     `json:"change,omitempty"`
	// Feedback lists the issues of the previous answer. It carries codes and paths only:
	// never a provider error, never the model's own earlier text.
	Feedback []Issue `json:"feedback,omitempty"`
	// Refused lists, for a revision, the steps a provider refused with evidence that nothing was done. It is frozen into the first call
	// of the revision for the check of code (RepeatsRefusal) and is not rendered: the prompt does not explain it yet (issue #293).
	Refused []RefusedStep `json:"refused,omitempty"`
	// Answers are the lines at the end of Request that the person answered with. They are for the checks of code and are not rendered.
	Answers []string `json:"answers,omitempty"`
}

// RenderPlanning builds the two messages of a planning call. The system message holds the
// prompt and the catalog and does not change with the request or the time, so that the
// model server can reuse what it computed for it. Everything that varies is in the user
// message, in tags, and everything that comes from outside is escaped there.
func RenderPlanning(in PlanningInput) (system, user string, err error) {
	switch {
	case len(in.Catalog) == 0:
		return "", "", errors.New("taskplanner: a planning call needs a catalog")
	case strings.TrimSpace(in.Request) == "":
		return "", "", errors.New("taskplanner: a planning call needs a request")
	case in.Now.IsZero():
		return "", "", errors.New("taskplanner: a planning call needs the time")
	case in.Zone == "":
		return "", "", errors.New("taskplanner: a planning call needs the time zone of the account")
	}
	loc, err := time.LoadLocation(in.Zone)
	if err != nil {
		return "", "", fmt.Errorf("taskplanner: the time zone %q: %w", in.Zone, err)
	}
	system = strings.Replace(prompts.Planner().Text, prompts.CatalogPlaceholder, renderCatalog(in.Catalog), 1)

	now := in.Now.In(loc)
	tomorrow := now.AddDate(0, 0, 1)
	var b strings.Builder
	fmt.Fprintf(&b, "<context>now: %s (%s); tomorrow: %s (%s); timezone: %s; calendar: %s</context>\n",
		now.Format("2006-01-02 15:04"), now.Weekday(), tomorrow.Format("2006-01-02"), tomorrow.Weekday(), in.Zone, calendar(now))
	if len(in.History) > 0 {
		b.WriteString("<conversation>\n")
		for _, h := range in.History {
			role := "agent"
			if h.FromUser {
				role = "user"
			}
			fmt.Fprintf(&b, "<message role=%q>%s</message>\n", role, escape(h.Text))
		}
		b.WriteString("</conversation>\n")
	}
	fmt.Fprintf(&b, "<request>%s</request>", escape(in.Request))
	if len(in.Done) > 0 {
		b.WriteString("\n<done>\n")
		for _, d := range in.Done {
			fmt.Fprintf(&b, "%s: %s %s", escape(d.Key), escape(d.Capability), escape(string(d.Input)))
			if d.Stale {
				b.WriteString(" STALE")
			}
			b.WriteString("\n")
		}
		b.WriteString("</done>")
	}
	if len(in.Unchanged) > 0 {
		b.WriteString("\n<unchanged>\n")
		for _, d := range in.Unchanged {
			fmt.Fprintf(&b, "%s: %s %s\n", escape(d.Key), escape(d.Capability), escape(string(d.Input)))
		}
		b.WriteString("</unchanged>")
	}
	if strings.TrimSpace(in.Change) != "" {
		fmt.Fprintf(&b, "\n<change>%s</change>", escape(in.Change))
	}
	if len(in.Feedback) > 0 {
		b.WriteString("\n<feedback>\n")
		for _, is := range in.Feedback {
			line := string(is.Code) + " " + is.Path
			if is.Detail != "" {
				line += " " + is.Detail
			}
			b.WriteString(escape(line) + "\n")
		}
		b.WriteString("</feedback>")
	}
	return system, b.String(), nil
}

// renderCatalog describes the capabilities compactly, sorted by id: the decoder enforces
// the structure, the prompt only says what things mean.
func renderCatalog(defs []CapabilityDef) string {
	sorted := append([]CapabilityDef(nil), defs...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	var b strings.Builder
	for i, d := range sorted {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(d.ID + ": " + d.Description)
		if len(d.Serves) > 0 {
			b.WriteString(" (serves: " + strings.Join(d.Serves, ", ") + ")")
		}
		if d.Ends != nil {
			fmt.Fprintf(&b, endsNote, d.Ends.Type)
		}
		if d.Handoff != nil {
			b.WriteString(handoffNote)
		}
		if d.Watchable != nil {
			fmt.Fprintf(&b, watchNote, strings.Join(d.Watchable.Fields, ", "), d.Watchable.MinEverySeconds)
			if d.Watchable.About != "" {
				b.WriteString(" (" + d.Watchable.About + ")")
			}
		}
		if len(d.Askable) > 0 {
			b.WriteString(" (ask for " + strings.Join(d.Askable, ", ") + " like a required value when this request needs it and does not give it; leave out what it does not need)")
		}
		for _, line := range inputschema.Describe(ModelInputSchema(d)) {
			b.WriteString("\n  " + line)
		}
	}
	return b.String()
}

// endsNote is what the model is told of a capability with an Ending. It is in the entry and not in the prompt, so that a catalog without
// one costs nothing and is planned as before.
const endsNote = " (cancels one %s that the user already has: when the user wants it gone, plan this step with the input {}, also when they " +
	"do not say which one or say nothing that identifies it; the system finds it and asks the user before anything is cancelled. Never ask " +
	"which one. This cannot change or move anything: when the user wants something that was arranged earlier to be different (another time, more " +
	"people) and no capability says that it changes such a thing, answer UNSUPPORTED and say that it cannot be changed; never cancel it " +
	"instead and never arrange it a second time)"

// handoffNote is what the model is told of a capability with a Handoff. It is in the entry and not in the prompt, so that a catalog
// without one costs nothing.
const handoffNote = " (the user does this themselves after the steps before it: plan the steps before it and this one, never ask first for the values below, " +
	"and leave out each one that the request does not give)"

// watchNote is what the model is told of a watchable capability. It is in the entry and not in the prompt, so that a catalog without one
// costs nothing.
const watchNote = " (when the user wants to be told once %s crosses a number (\"tell me when it is below 700\"), plan this step once with " +
	"\"watch\": the field, the operator, the number the user named, \"everySeconds\" as the user says and at least %d, and \"until\" only when " +
	"the user names an end; this is a PLAN, not STANDING)"

func escape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// calendar lists the next fourteen days with their weekdays, from today. A local model is poor
// at weekday arithmetic ("Friday", "next Monday"); with the list it only has to look a date up.
func calendar(now time.Time) string {
	days := make([]string, 14)
	for i := range days {
		d := now.AddDate(0, 0, i)
		days[i] = d.Weekday().String() + " " + d.Format("2006-01-02")
		switch i {
		case 0:
			days[i] += " (today)"
		case 1:
			days[i] += " (tomorrow)"
		}
	}
	return strings.Join(days, ", ")
}
