// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releaseadmit

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/robotelos/robotelos/runtime/internal/domain/toolschema"
)

// StrategyReact names the ReAct strategy of a release (steps.StrategyReact; a test pins the two together).
const StrategyReact = "react"

// The modalities of a skill; a skill that names none means text (react.ModalityText and the others; a test pins them).
const (
	ModalityText  = "text"
	ModalityVoice = "voice"
	ModalityBoth  = "both"
)

// FetchSkillTool is the name of the built-in tool that hands a skill to the model; no MCP tool of a react release may
// take it, whatever its case.
const FetchSkillTool = "fetch_skill"

// The bounds of the skill catalog of a react release. A name is 1 to 64 characters, as the control plane allows; a
// description is at most 512 characters; the content is at most 32 KiB; a release has at most 32 skills.
const (
	MaxSkills           = 32
	MaxSkillName        = 64
	MaxSkillDescription = 512
	MaxSkillContent     = 32 * 1024 // bytes, the content alone and together with the examples
)

// ErrReactRule matches every error of CheckReact: the release breaks a rule of the react admission and can never run.
var ErrReactRule = errors.New("breaks a rule of the react admission")

// UnreadableError means the release holds fields this reader cannot read (Config.Unreadable).
type UnreadableError struct{ Fields []string }

func (e *UnreadableError) Error() string {
	return "holds fields this runtime cannot read: " + strings.Join(e.Fields, ", ")
}
func (e *UnreadableError) Is(target error) bool { return target == ErrReactRule }

// ParametersError means the model parameters of the release are not the ones a react step applies (Temperature).
type ParametersError struct{ Err error }

func (e *ParametersError) Error() string        { return e.Err.Error() }
func (e *ParametersError) Unwrap() error        { return e.Err }
func (e *ParametersError) Is(target error) bool { return target == ErrReactRule }

// The parts of a release a RuleError names.
const (
	PartTools  = "tools"
	PartSkills = "skills"
)

// RuleError is a rule of the react admission about one or two tools or skills of the release, or about none. Its text
// names the parts by their index in Config.Tools or Config.Skills, never by a name or a text of theirs, so a caller can
// name them its own way (the control plane by version id).
type RuleError struct {
	// Part is PartTools or PartSkills, "" for a rule about no single part (the number of skills).
	Part string
	// Indices are the one or two indices into the Part the rule names.
	Indices []int
	// Permit is the index into Config.Skills[Indices[0]].Tools of the permit the rule names, -1 for none.
	Permit int
	// Reason is the rule, without the part it names, such as "has no name".
	Reason string
	// Err is the cause the rule wraps, nil for none. Its text may come from the release; Reason never does.
	Err error
}

func (e *RuleError) Error() string {
	var s string
	switch {
	case e.Part == "" || len(e.Indices) == 0:
		s = e.Reason
	case e.Permit >= 0:
		s = fmt.Sprintf("%s[%d].tools[%d] %s", e.Part, e.Indices[0], e.Permit, e.Reason)
	case len(e.Indices) == 2:
		s = fmt.Sprintf("%s[%d] and %s[%d] %s", e.Part, e.Indices[0], e.Part, e.Indices[1], e.Reason)
	default:
		s = fmt.Sprintf("%s[%d] %s", e.Part, e.Indices[0], e.Reason)
	}
	if e.Err != nil {
		s += ": " + e.Err.Error()
	}
	return s
}
func (e *RuleError) Unwrap() error        { return e.Err }
func (e *RuleError) Is(target error) bool { return target == ErrReactRule }

// rule is a RuleError about the parts at indices of part; permit is -1 unless it names a permit of a skill.
func rule(part string, permit int, reason string, indices ...int) *RuleError {
	return &RuleError{Part: part, Indices: indices, Permit: permit, Reason: reason}
}

// React is what a react release passes the admission with: its tools and skills in the form a run reads them.
type React struct {
	Tools  []ReactTool
	Skills []ReactSkill
}

// ReactTool is a checked tool: it names a server with an id and a name and has a version.
type ReactTool struct {
	ServerID, ServerVersionID, Server string
	Name, VersionID, Description      string
	InputSchema                       json.RawMessage // nil when the release gives none
	// NeedsApproval is true unless the release says false; ForwardsUserToken is the server's forwardUserToken. Both are
	// the send flags the engine checks before it calls the tool (#470).
	NeedsApproval, ForwardsUserToken bool
}

// ReactSkill is a checked skill. Modality is never empty: a skill that names none is text.
type ReactSkill struct {
	VersionID, Name, Description, Content, Modality string
	Examples                                        []string
	Permits                                         []SkillTool
}

// Admit reads a release artifact (Read) and, when strategy is react, checks it (CheckReact). It is what a react
// release must pass to run; another strategy is only read.
func Admit(doc []byte, strategy string) (Config, React, error) {
	c, err := Read(doc, strategy)
	if err != nil {
		return Config{}, React{}, err
	}
	if strategy != StrategyReact {
		return c, React{}, nil
	}
	r, err := CheckReact(c)
	if err != nil {
		return Config{}, React{}, err
	}
	return c, r, nil
}

// CheckReact checks a read release against the rules of a react run, every one of which refuses the release for
// good: a field it could not read (a mistyped value has its zero value, which could permit more than the release
// meant), a model parameter other than a valid temperature, a tool that takes the name of fetch_skill or lacks a
// server, a server id or name or a version, two tools of one name, a missing input schema or one toolschema.Check refuses, and the skill rules of
// checkSkills. Every error matches ErrReactRule. It does not check the pin the release was chosen under.
func CheckReact(c Config) (React, error) {
	if len(c.Unreadable) > 0 {
		return React{}, &UnreadableError{Fields: c.Unreadable}
	}
	// A react step applies only the temperature of its release: any other key, or a mistyped value, is refused here
	// rather than dropped by the step. The goal path keeps reading the parameters as before.
	if _, _, err := Temperature(c.Model.Parameters); err != nil {
		return React{}, &ParametersError{Err: err}
	}
	var out React
	for i, t := range c.Tools {
		switch {
		case strings.EqualFold(t.Name, FetchSkillTool):
			// The name of the built-in tool: a model could not tell the two apart.
			return React{}, rule(PartTools, -1, "takes the reserved name "+FetchSkillTool, i)
		case t.Server == nil:
			return React{}, rule(PartTools, -1, "names no server", i)
		case t.Server.ID == "" || t.Server.Name == "":
			return React{}, rule(PartTools, -1, "names a server without an id or a name", i)
		case t.VersionID == "":
			return React{}, rule(PartTools, -1, "has no versionId", i)
		}
		// A run finds a tool by its name alone: a name that two tools share links to neither, so every call to it
		// would be settled as not linked. The names are compared exactly, as a run compares them.
		for j, other := range c.Tools[:i] {
			if other.Name == t.Name {
				return React{}, rule(PartTools, -1, "share a name", j, i)
			}
		}
		rt := ReactTool{
			ServerID: t.Server.ID, ServerVersionID: t.Server.VersionID, Server: t.Server.Name,
			Name: t.Name, VersionID: t.VersionID, Description: t.Description,
			NeedsApproval: t.NeedsApproval, ForwardsUserToken: t.Server.ForwardUserToken,
		}
		if t.InputSchema == nil {
			// The model is offered the schema; the MCP server, not the engine, judges the arguments against it.
			return React{}, rule(PartTools, -1, "has no input schema", i)
		}
		published := t.InputSchema
		if t.InputSchemaExact != nil {
			published = t.InputSchemaExact // numbers as published, not rounded through float64
		}
		schema, err := json.Marshal(published)
		if err == nil {
			err = toolschema.Check(schema)
		}
		if err != nil {
			e := rule(PartTools, -1, "input schema", i)
			e.Err = err
			return React{}, e
		}
		rt.InputSchema = schema
		out.Tools = append(out.Tools, rt)
	}
	skills, err := checkSkills(c.Skills)
	if err != nil {
		return React{}, err
	}
	out.Skills = skills
	return out, nil
}

// skillModalities says in which modalities a skill is offered: a missing modality is text.
var skillModalities = map[string][]string{
	"":            {ModalityText},
	ModalityText:  {ModalityText},
	ModalityVoice: {ModalityVoice},
	ModalityBoth:  {ModalityText, ModalityVoice},
}

// checkSkills checks the skills of a react release. A skill without a name (a release compiled before task 26), an
// unknown modality, a bound exceeded, a permit without a tool id, name or server, and two skills that would be offered
// together under one name (case ignored) are refused. No refusal names or quotes a skill's text.
func checkSkills(skills []Skill) ([]ReactSkill, error) {
	if len(skills) > MaxSkills {
		return nil, rule("", -1, fmt.Sprintf("the release has %d skills, more than %d", len(skills), MaxSkills))
	}
	var out []ReactSkill
	for i, s := range skills {
		modes, known := skillModalities[s.Modality]
		switch {
		case s.Name == "":
			return nil, rule(PartSkills, -1, "has no name", i)
		case s.VersionID == "":
			// A fetched skill is stored as a reference to its version, so a skill without one could never be fetched.
			return nil, rule(PartSkills, -1, "has no versionId", i)
		case utf8.RuneCountInString(s.Name) > MaxSkillName:
			return nil, rule(PartSkills, -1, fmt.Sprintf("has a name longer than %d characters", MaxSkillName), i)
		case utf8.RuneCountInString(s.Description) > MaxSkillDescription:
			return nil, rule(PartSkills, -1, fmt.Sprintf("has a description longer than %d characters", MaxSkillDescription), i)
		case len(s.Content) > MaxSkillContent:
			return nil, rule(PartSkills, -1, fmt.Sprintf("has content larger than %d bytes", MaxSkillContent), i)
		case contentAndExamples(s) > MaxSkillContent:
			return nil, rule(PartSkills, -1, fmt.Sprintf("has content and examples larger than %d bytes together", MaxSkillContent), i)
		case !known:
			return nil, rule(PartSkills, -1, "has an unknown modality", i)
		}
		for j, other := range skills[:i] {
			if strings.EqualFold(s.Name, other.Name) && overlap(modes, skillModalities[other.Modality]) {
				return nil, rule(PartSkills, -1, "share a name in the same modality", j, i)
			}
		}
		rs := ReactSkill{VersionID: s.VersionID, Name: s.Name, Description: s.Description, Content: s.Content, Modality: s.Modality, Examples: s.Examples}
		if rs.Modality == "" {
			rs.Modality = ModalityText
		}
		for j, permit := range s.Tools {
			if permit.ToolID == "" || permit.Name == "" || permit.Server == "" {
				return nil, rule(PartSkills, j, "has no toolId, name or server", i)
			}
			rs.Permits = append(rs.Permits, permit)
		}
		out = append(out, rs)
	}
	return out, nil
}

// contentAndExamples is the size in bytes of what a fetch of s puts into every later model request.
func contentAndExamples(s Skill) int {
	n := len(s.Content)
	for _, example := range s.Examples {
		n += len(example)
	}
	return n
}

func overlap(a, b []string) bool {
	for _, m := range a {
		if slices.Contains(b, m) {
			return true
		}
	}
	return false
}
