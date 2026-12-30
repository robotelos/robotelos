// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package configprovider is how the runtime obtains the agent a conversation runs: the
// AgentConfigurationProvider of the hybrid architecture. It reads the data database and nothing else, so a
// conversation starts, resumes and replays while the control plane is down. A conversation is routed to a
// release once and keeps it (package split); the release is a compiled artifact, immutable and content
// addressed, so what the provider parses from it can be cached by digest for ever. Only the pointer, which says
// which release new conversations get, can change, and a cache of it is told when it does.
package configprovider

import (
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/internal/domain/releaseadmit"
)

// ErrUnsupportedSchema means the release was compiled in a format this runtime does not know.
var ErrUnsupportedSchema = fleet.ErrUnsupportedSchema

// ErrUnsupportedStrategy means the release selects a strategy this runtime cannot execute.
var ErrUnsupportedStrategy = fleet.ErrUnsupportedStrategy

// Config is the agent a conversation runs, read from one compiled release.
type Config struct {
	AgentID      string
	AgentName    string
	Strategy     string
	Model        Model
	Instructions string
	Personality  string
	Tools        []Tool
	Skills       []Skill
	Settings     map[string]any
	// MaxSteps is the step limit of a run: the release's own, within 1 and 50, and 10 when it names none.
	MaxSteps int
	// ToolCallTimeout is the release's deadline for one tool call, 60 s when it names none. The platform's cap is
	// not applied here.
	ToolCallTimeout time.Duration
	// QuestionLimit is how long a question to the person stays open at most; zero when the release names none.
	QuestionLimit time.Duration
	// AdmissionsPerMinute is how many new goals one person may start with the agent within a minute; zero when the release names none.
	AdmissionsPerMinute int
	// Capabilities are the capabilities of the product catalog that tools of the release carry out (ADR 0058), as the
	// release froze them. Only a release of fleet.CapabilitySchemaVersion has any.
	Capabilities []Capability
	// Unreadable lists the fields the release holds in a form this runtime does not read, as paths such as
	// "tools[0].server.forwardUserToken". Such a field has its default or zero value here, which can permit more
	// than the release meant, so a caller that acts on tools, skills or limits must refuse a non-empty list.
	// An absent value and a JSON null are not listed, with two exceptions: a tool without a definition name (absent,
	// null or empty) and a null element of an array. A missing needsApproval is not listed; it reads as true.
	Unreadable []string
}

// Tool is a tool version the release pins, with the MCP server it is called on.
type Tool struct {
	VersionID   string
	Name        string
	Description string
	InputSchema map[string]any
	// NeedsApproval is true unless the release says false.
	NeedsApproval bool
	Server        *Server // nil when the release names none
}

// Server is the contract of an MCP server. It holds no address and no credential.
type Server struct {
	ID, VersionID, Name string
	Transport           string
	AuthType            string
	ForwardUserToken    bool
}

// Skill is a skill version the release pins.
type Skill struct {
	VersionID   string
	Name        string
	Description string
	Content     string
	Tools       []SkillTool // the tools the skill permits
	Modality    string
	Channels    []string
	Examples    []string
}

// SkillTool is one permit of a skill. Server is the server's name.
type SkillTool struct{ ToolID, Name, Server string }

// Model names the model behind the agent. SecretRef points to the credential in the secret store; the
// release never holds the credential itself.
type Model struct {
	Provider   string
	Name       string
	Parameters map[string]any
	SecretRef  string
}

// artifact is the part of a current release document the runtime reads.
type artifact struct {
	SchemaVersion int `json:"schemaVersion"`
	Agent         struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"agent"`
	Model struct {
		Provider   string         `json:"provider"`
		Model      string         `json:"model"`
		Parameters map[string]any `json:"parameters"`
		SecretRef  string         `json:"secretRef"`
	} `json:"model"`
	Instructions struct {
		Prompt      *textDoc `json:"prompt"`
		Personality *textDoc `json:"personality"`
	} `json:"instructions"`
	// Tools and Skills stay raw so that no value in them can fail the release.
	Tools    json.RawMessage `json:"tools"`
	Skills   json.RawMessage `json:"skills"`
	Settings map[string]any  `json:"settings"`
	// Capabilities is read strictly (capabilities.go): a pin this runtime cannot read fails the release.
	Capabilities json.RawMessage `json:"capabilities"`
}

type textDoc struct {
	Content string `json:"content"`
}

// Parse reads the agent out of a release. The digest is verified first, so a parsed Config is always what
// the digest names; the release metadata and artifact must both use the current schema.
func Parse(r releasestore.Release) (Config, error) { return ParseIn("", r) }

// ParseIn is Parse for a release served in an environment: a release that carries capabilities is read only where the
// runtime serves one (fleet.CapabilityEnvironment), and refused everywhere else.
func ParseIn(environment string, r releasestore.Release) (Config, error) {
	strategy, err := validateRelease(environment, r)
	if err != nil {
		return Config{}, err
	}
	var a artifact
	if err := json.Unmarshal([]byte(r.Artifact), &a); err != nil {
		return Config{}, fmt.Errorf("read release %s: %w", r.ReleaseID, err)
	}
	if a.Model.Provider == "" || a.Model.Model == "" {
		return Config{}, fmt.Errorf("release %s names no model", r.ReleaseID)
	}
	cfg := Config{
		AgentID: a.Agent.ID, AgentName: a.Agent.Name, Strategy: strategy,
		Model:    Model{Provider: a.Model.Provider, Name: a.Model.Model, Parameters: a.Model.Parameters, SecretRef: a.Model.SecretRef},
		Settings: a.Settings,
	}
	var read reader
	cfg.Tools = read.tools(a.Tools)
	cfg.Skills = read.skills(a.Skills)
	cfg.MaxSteps = read.maxSteps(a.Settings)
	cfg.ToolCallTimeout = read.toolCallTimeout(a.Settings)
	cfg.QuestionLimit = read.questionLimit(a.Settings)
	cfg.AdmissionsPerMinute = read.admissionRate(a.Settings)
	cfg.Unreadable = read.unreadable
	if cfg.Capabilities, err = capabilitiesOf(a.SchemaVersion, strategy, a.Capabilities, cfg.Tools); err != nil {
		return Config{}, fmt.Errorf("read release %s: %w", r.ReleaseID, err)
	}
	if a.Instructions.Prompt != nil {
		cfg.Instructions = a.Instructions.Prompt.Content
	}
	if a.Instructions.Personality != nil {
		cfg.Personality = a.Instructions.Personality.Content
	}
	return cfg, nil
}

const (
	defaultMaxSteps        = 10
	maxStepsCap            = 50
	defaultToolCallTimeout = 60 * time.Second
)

// reader reads the loosely typed parts of a release. It never fails: a value of the wrong type is left at its zero
// or default and its path is noted. An absent value and a JSON null are the same and are not noted, except where
// name and objects say otherwise.
type reader struct{ unreadable []string }

func (r *reader) note(path string) { r.unreadable = append(r.unreadable, path) }

// as returns v as a T, and whether it is one.
func as[T any](r *reader, v any, path string) (T, bool) {
	t, ok := v.(T)
	if !ok && v != nil {
		r.note(path)
	}
	return t, ok
}

// field returns the member key of the object at path as a T.
func field[T any](r *reader, m map[string]any, path, key string) T {
	t, _ := as[T](r, m[key], path+"."+key)
	return t
}

// objects calls read for every object in the array at path.
func (r *reader) objects(v any, path string, read func(m map[string]any, path string)) {
	list, _ := as[[]any](r, v, path)
	for i, element := range list {
		at := fmt.Sprintf("%s[%d]", path, i)
		if m, ok := element.(map[string]any); ok {
			read(m, at)
		} else {
			r.note(at) // a null element is not an object either
		}
	}
}

func (r *reader) strings(m map[string]any, path, key string) []string {
	var out []string
	for i, element := range field[[]any](r, m, path, key) {
		if s, ok := element.(string); ok {
			out = append(out, s)
		} else {
			r.note(fmt.Sprintf("%s.%s[%d]", path, key, i))
		}
	}
	return out
}

// name returns the name in the tool definition at path, which every tool must have: a missing one is noted too.
func (r *reader) name(m map[string]any, path string) string {
	name, ok := m["name"].(string)
	if !ok || name == "" {
		r.note(path + ".name")
	}
	return name
}

// decode reads a raw part of the release; a value Go cannot hold, such as an overflowing number, is noted.
func (r *reader) decode(raw json.RawMessage, path string) any {
	var v any
	if len(raw) > 0 && json.Unmarshal(raw, &v) != nil {
		r.note(path)
		return nil
	}
	return v
}

func (r *reader) tools(raw json.RawMessage) []Tool {
	var out []Tool
	r.objects(r.decode(raw, "tools"), "tools", func(m map[string]any, path string) {
		t := Tool{VersionID: field[string](r, m, path, "versionId"), NeedsApproval: true}
		at := path + ".definition"
		def := field[map[string]any](r, m, path, "definition")
		t.Name = r.name(def, at)
		t.Description = field[string](r, def, at, "description")
		t.InputSchema = field[map[string]any](r, def, at, "inputSchema")
		if needs, ok := as[bool](r, def["needsApproval"], at+".needsApproval"); ok {
			t.NeedsApproval = needs
		}
		at = path + ".server"
		if s, ok := as[map[string]any](r, m["server"], at); ok {
			t.Server = &Server{
				ID:               field[string](r, s, at, "id"),
				VersionID:        field[string](r, s, at, "versionId"),
				Name:             field[string](r, s, at, "name"),
				Transport:        field[string](r, s, at, "transport"),
				AuthType:         field[string](r, s, at, "authType"),
				ForwardUserToken: field[bool](r, s, at, "forwardUserToken"),
			}
		}
		out = append(out, t)
	})
	return out
}

func (r *reader) skills(raw json.RawMessage) []Skill {
	var out []Skill
	r.objects(r.decode(raw, "skills"), "skills", func(m map[string]any, path string) {
		s := Skill{VersionID: field[string](r, m, path, "versionId"), Content: field[string](r, m, path, "content")}
		at := path + ".metadata"
		metadata := field[map[string]any](r, m, path, "metadata")
		s.Name = field[string](r, metadata, at, "name") // a release may carry no skill name
		s.Description = field[string](r, metadata, at, "description")
		r.objects(m["tools"], path+".tools", func(permit map[string]any, at string) {
			s.Tools = append(s.Tools, SkillTool{
				ToolID: field[string](r, permit, at, "toolId"),
				Name:   field[string](r, permit, at, "name"),
				Server: field[string](r, permit, at, "server"),
			})
		})
		s.Modality = field[string](r, m, path, "modality")
		s.Channels = r.strings(m, path, "channels")
		s.Examples = r.strings(m, path, "examples")
		out = append(out, s)
	})
	return out
}

// integer returns the whole number at path; a fraction is the wrong type. It stays a float64 so that the caller
// checks its range before it converts it.
func (r *reader) integer(v any, path string) (float64, bool) {
	n, ok := as[float64](r, v, path)
	if ok && n != math.Trunc(n) {
		r.note(path)
		return 0, false
	}
	return n, ok
}

func (r *reader) maxSteps(settings map[string]any) int {
	n, ok := r.integer(settings["maxSteps"], "settings.maxSteps")
	if !ok || n < 1 {
		return defaultMaxSteps
	}
	return int(min(n, maxStepsCap))
}

func (r *reader) toolCallTimeout(settings map[string]any) time.Duration {
	behavior := field[map[string]any](r, settings, "settings", "runtimeBehavior")
	execution := field[map[string]any](r, behavior, "settings.runtimeBehavior", "mcpToolExecution")
	ms, ok := r.integer(execution["callTimeoutMs"], "settings.runtimeBehavior.mcpToolExecution.callTimeoutMs")
	if !ok || ms < 1 || ms > float64(math.MaxInt64/int64(time.Millisecond)) {
		return defaultToolCallTimeout
	}
	return time.Duration(ms) * time.Millisecond
}

// questionLimit reads runtimeBehavior.questions.maxOpenSeconds by the rule the control plane refused other values by. A runtime behavior
// that is no object is noted by toolCallTimeout already.
func (r *reader) questionLimit(settings map[string]any) time.Duration {
	behavior, _ := settings["runtimeBehavior"].(map[string]any)
	limit, err := releaseadmit.QuestionLimit(behavior)
	if err != nil {
		r.note(releaseadmit.QuestionLimitPath)
	}
	return limit
}

// admissionRate reads runtimeBehavior.goals.admissionsPerMinute by the rule the control plane refused other values by.
func (r *reader) admissionRate(settings map[string]any) int {
	behavior, _ := settings["runtimeBehavior"].(map[string]any)
	n, err := releaseadmit.AdmissionRate(behavior)
	if err != nil {
		r.note(releaseadmit.AdmissionRatePath)
	}
	return n
}

func validateRelease(environment string, r releasestore.Release) (string, error) {
	if err := fleet.VerifyDigest([]byte(r.Artifact), r.Digest); err != nil {
		return "", fmt.Errorf("%w: release %s", releasestore.ErrDigestMismatch, r.ReleaseID)
	}
	strategy, err := fleet.ReleaseStrategyIn(environment, r.SchemaVersion, []byte(r.Artifact))
	if err != nil {
		return "", fmt.Errorf("validate release %s: %w", r.ReleaseID, err)
	}
	return strategy, nil
}
