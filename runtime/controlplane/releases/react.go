// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releases

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/robotelos/robotelos/runtime/internal/domain/releaseadmit"
)

// AdmitReact refuses a react artifact that breaks a rule of the react admission (releaseadmit.CheckReact), and one whose
// model provider the control plane does not publish a react release on (releaseadmit.CheckPublish). Passing it does not
// mean the release can run: it accepts skills, a model secretRef and a server that forwards the user's token, which the
// run-time admission of the data plane is to refuse until those features are built (#470, not on main yet). The
// strategy is the one the artifact pins; an artifact that pins none, or goal_task, is not checked. Every refusal wraps ErrInvalidSource; a rule names a skill or
// tool by its version id in the artifact, never by a name or a text of it.
//
// It sees only the release: a refusal that depends on the data-plane process, such as an Ollama release without its
// own address on a process that serves another provider, or an address the process's egress rules refuse, is found
// only when a run of the release starts.
func AdmitReact(artifact []byte) error {
	head, err := releaseadmit.ReadHead(artifact)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidSource, err)
	}
	if head.Strategy != releaseadmit.StrategyReact {
		return nil
	}
	if err := releaseadmit.CheckPublish(head.Provider); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidSource, err)
	}
	c, err := releaseadmit.Read(artifact, head.Strategy)
	if err == nil {
		_, err = releaseadmit.CheckReact(c)
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidSource, reactRefusal{text: "the react strategy cannot run this release: " + describe(c, err), err: err})
	}
	return nil
}

// reactRefusal is a refusal of the react admission with the text the control plane shows, which names version ids
// where the admission names indices. It keeps the admission's error for errors.Is and errors.As.
type reactRefusal struct {
	text string
	err  error
}

func (r reactRefusal) Error() string { return r.text }
func (r reactRefusal) Unwrap() error { return r.err }

// describe is the text of an error of releaseadmit.Read or CheckReact for the person who publishes the release.
func describe(c releaseadmit.Config, err error) string {
	if rule, ok := errors.AsType[*releaseadmit.RuleError](err); ok {
		if text, ok := describeRule(c, rule); ok {
			return text
		}
		return rule.Reason // an index this artifact does not have: never the release's text
	}
	if unreadable, ok := errors.AsType[*releaseadmit.UnreadableError](err); ok {
		// An element that is not an object is left out of Config, so the indices after it no longer match: the fields
		// of such a part stay paths.
		shifted := map[string]bool{}
		for _, f := range unreadable.Fields {
			if m := indexedField.FindStringSubmatch(f); len(m) > 0 && m[3] == "" {
				shifted[m[1]] = true
			}
		}
		fields := make([]string, 0, len(unreadable.Fields))
		for _, f := range unreadable.Fields {
			if m := indexedField.FindStringSubmatch(f); len(m) > 0 && shifted[m[1]] {
				fields = append(fields, f)
				continue
			}
			fields = append(fields, describeField(c, f))
		}
		return "it holds fields this runtime cannot read: " + strings.Join(fields, ", ")
	}
	if errors.Is(err, releaseadmit.ErrModelAddress) {
		return "it " + releaseadmit.ErrModelAddress.Error()
	}
	if errors.Is(err, releaseadmit.ErrReadRelease) {
		return "it cannot be read"
	}
	// ParametersError names the parameter keys and the only one supported; ErrNoModel names nothing of the release.
	return err.Error()
}

// describeRule names the parts of a rule by version id. A rule that names an index this artifact does not have is not
// described (false).
func describeRule(c releaseadmit.Config, rule *releaseadmit.RuleError) (string, bool) {
	if rule.Part == "" || len(rule.Indices) == 0 {
		return rule.Reason, true
	}
	ids := make([]string, 0, len(rule.Indices))
	for _, i := range rule.Indices {
		id, ok := versionID(c, rule.Part, i)
		if !ok {
			return "", false
		}
		ids = append(ids, id)
	}
	kind := "skill version"
	if rule.Part == releaseadmit.PartTools {
		kind = "tool version"
	}
	switch {
	case rule.Permit >= 0:
		permits := c.Skills[rule.Indices[0]].Tools
		if rule.Permit >= len(permits) {
			return "", false
		}
		tool := permits[rule.Permit].ToolID
		if tool == "" {
			tool = "number " + strconv.Itoa(rule.Permit+1) + " (in the order of tool ids)"
		}
		return fmt.Sprintf("%s %s: its allowed tool %s %s", kind, ids[0], tool, rule.Reason), true
	case len(ids) == 2:
		return fmt.Sprintf("%ss %s and %s %s", kind, ids[0], ids[1], rule.Reason), true
	default:
		return fmt.Sprintf("%s %s %s", kind, ids[0], rule.Reason), true
	}
}

func versionID(c releaseadmit.Config, part string, i int) (string, bool) {
	switch {
	case part == releaseadmit.PartSkills && i >= 0 && i < len(c.Skills):
		if c.Skills[i].VersionID == "" {
			// A stored artifact without one (hand-written or older): named by its place, never by its text.
			return "number " + strconv.Itoa(i+1) + " (in the order of the artifact)", true
		}
		return c.Skills[i].VersionID, true
	case part == releaseadmit.PartTools && i >= 0 && i < len(c.Tools):
		return c.Tools[i].VersionID, true
	}
	return "", false
}

// indexedField is the path of an unreadable field inside one skill or tool, such as skills[2].metadata.name.
var indexedField = regexp.MustCompile(`^(skills|tools)\[(\d+)\]\.?(.*)$`)

// describeField names the skill or tool of an unreadable field by its version id; a field outside one stays its path.
// A path never holds a value of the release, only the reader's own keys and indices.
func describeField(c releaseadmit.Config, field string) string {
	m := indexedField.FindStringSubmatch(field)
	if m == nil {
		return field
	}
	i, err := strconv.Atoi(m[2])
	if err != nil {
		return field
	}
	id, ok := versionID(c, m[1], i)
	if !ok || id == "" {
		return field
	}
	kind := "skill version "
	if m[1] == releaseadmit.PartTools {
		kind = "tool version "
	}
	if m[3] == "" {
		return kind + id
	}
	return kind + id + " (" + m[3] + ")"
}
