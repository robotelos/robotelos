// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package releaseadmit is the pure reading of a compiled release artifact and the admission of a react release. It
// uses the standard library only, so the control plane, which publishes a release, runs these rules today and the
// data plane, which runs one, can take the very same rules over in a later slice (#470). Publish-time admission runs
// in the control plane today; the data plane applies the run-time rules behind its closed strategy gates
// (split.CheckRunnable) and still refuses every react release as not wired for execution. It verifies no digest and checks no schema version; the caller does both before it reads.
package releaseadmit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"
)

// ErrNoModel and ErrReadRelease mark a release that can never run.
var (
	ErrNoModel     = errors.New("names no model")
	ErrReadRelease = errors.New("read release")
)

// ErrModelAddress means the release's model address (authConfig.baseURL) is empty, not text or cannot be read. The
// text never names the address.
var ErrModelAddress = errors.New("has a model address that cannot be used")

// ReadError means the artifact is not a document the reader can hold. It matches ErrReadRelease and keeps the cause.
type ReadError struct{ Err error }

func (e *ReadError) Error() string   { return ErrReadRelease.Error() + ": " + e.Err.Error() }
func (e *ReadError) Unwrap() []error { return []error{ErrReadRelease, e.Err} }

// Config is the agent a release describes, read from its artifact.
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
	// Unreadable lists the fields the release holds in a form this reader does not read, as paths such as
	// "tools[0].server.forwardUserToken". Such a field has its default or zero value here, which can permit more
	// than the release meant, so a caller that acts on tools, skills or limits must refuse a non-empty list.
	// An absent value and a JSON null are not listed, with three exceptions: a tool without a definition name (absent,
	// null or empty), a null element of an array, and a server without forwardUserToken (absent or null), whose
	// default of false could forward less than the release meant. A missing needsApproval is not listed; it reads
	// as true. The goal_task strategy does not read this list; a react release with a non-empty list is refused.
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
	// InputSchemaExact is InputSchema with its numbers kept as json.Number, set by Read; the react admission compiles
	// it, so a schema number is never rounded through float64. Nil when the release gives no input schema.
	InputSchemaExact map[string]any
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
	// BaseURL is the address of the release's own model server (authConfig.baseURL), "" when the release has none.
	// It is the only key of the auth config the runtime reads: no other key is ever an address.
	BaseURL string
}

// artifact is the part of a current release document the runtime reads.
type artifact struct {
	SchemaVersion int `json:"schemaVersion"`
	Agent         struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"agent"`
	Model struct {
		Provider   string          `json:"provider"`
		Model      string          `json:"model"`
		Parameters map[string]any  `json:"parameters"`
		SecretRef  string          `json:"secretRef"`
		AuthConfig json.RawMessage `json:"authConfig"`
	} `json:"model"`
	Instructions struct {
		Prompt      *textDoc `json:"prompt"`
		Personality *textDoc `json:"personality"`
	} `json:"instructions"`
	// Tools and Skills stay raw so that no value in them can fail the release.
	Tools    json.RawMessage `json:"tools"`
	Skills   json.RawMessage `json:"skills"`
	Settings map[string]any  `json:"settings"`
}

type textDoc struct {
	Content string `json:"content"`
}

// Read reads the agent out of a release artifact whose digest and schema the caller has checked; strategy is the
// strategy the caller read from it. A document that cannot be decoded is a *ReadError, a release without a model
// provider or name is ErrNoModel, and an unusable model address is ErrModelAddress. No other value fails the read: a
// field of the wrong type is listed in Config.Unreadable.
func Read(doc []byte, strategy string) (Config, error) {
	var a artifact
	if err := json.Unmarshal(doc, &a); err != nil {
		return Config{}, &ReadError{Err: err}
	}
	if a.Model.Provider == "" || a.Model.Model == "" {
		return Config{}, ErrNoModel
	}
	baseURL, err := modelAddress(a.Model.AuthConfig)
	if err != nil {
		return Config{}, err
	}
	cfg := Config{
		AgentID: a.Agent.ID, AgentName: a.Agent.Name, Strategy: strategy,
		Model:    Model{Provider: a.Model.Provider, Name: a.Model.Model, Parameters: a.Model.Parameters, SecretRef: a.Model.SecretRef, BaseURL: baseURL},
		Settings: a.Settings,
	}
	var read reader
	cfg.Tools = read.tools(a.Tools)
	cfg.Skills = read.skills(a.Skills)
	cfg.MaxSteps = read.maxSteps(a.Settings)
	cfg.ToolCallTimeout = read.toolCallTimeout(a.Settings)
	cfg.Unreadable = read.unreadable
	if a.Instructions.Prompt != nil {
		cfg.Instructions = a.Instructions.Prompt.Content
	}
	if a.Instructions.Personality != nil {
		cfg.Personality = a.Instructions.Personality.Content
	}
	return cfg, nil
}

// modelAddress reads authConfig.baseURL. An absent authConfig or baseURL is no address; a baseURL that is empty, not
// text or not a URL with a scheme and a host, and an authConfig that is not an object, are ErrModelAddress. Whether
// the address may be called is judged where it is dialled (egress), not here.
func modelAddress(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	var auth map[string]json.RawMessage
	if err := json.Unmarshal(raw, &auth); err != nil {
		return "", ErrModelAddress
	}
	for key := range auth {
		if key != "baseURL" && isBaseURLAlias(key) {
			return "", ErrModelAddress
		}
	}
	value, ok := auth["baseURL"]
	if !ok {
		return "", nil
	}
	var s string
	if err := json.Unmarshal(value, &s); err != nil || s == "" {
		return "", ErrModelAddress
	}
	if u, err := url.Parse(s); err != nil || u.Scheme == "" || u.Host == "" {
		return "", ErrModelAddress
	}
	return s, nil
}

// isBaseURLAlias reports whether an auth config key is another spelling of the model's address: case, '_' and '-'
// aside it reads baseurl, endpoint, gatewayurl or gatewaybaseurl. Such a key is never dialled, so it would escape the
// address check.
func isBaseURLAlias(key string) bool {
	switch strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(key)) {
	case "baseurl", "endpoint", "gatewayurl", "gatewaybaseurl":
		return true
	}
	return false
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

// forwardUserToken reads the flag of the server object s at path. A server must say whether it forwards the person's
// token, because a missing flag reads as false, which could hold back less than the release meant: an absent value
// or a null is noted, like a value of the wrong type.
func (r *reader) forwardUserToken(s map[string]any, path string) bool {
	v, ok := as[bool](r, s["forwardUserToken"], path+".forwardUserToken")
	if !ok && s["forwardUserToken"] == nil {
		r.note(path + ".forwardUserToken")
	}
	return v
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

// exactSchemas returns the inputSchema of every object element of the raw tools, in order, with its numbers kept as
// json.Number: the react admission compiles it exactly as published. Tool.InputSchema stays float64 for goal_task.
func exactSchemas(raw json.RawMessage) []map[string]any {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var list []any
	if len(raw) == 0 || d.Decode(&list) != nil {
		return nil
	}
	var out []map[string]any
	for _, element := range list {
		m, ok := element.(map[string]any)
		if !ok {
			continue
		}
		def, _ := m["definition"].(map[string]any)
		s, _ := def["inputSchema"].(map[string]any)
		out = append(out, s)
	}
	return out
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
				ForwardUserToken: r.forwardUserToken(s, at),
			}
		}
		out = append(out, t)
	})
	// objects reads every object element in order, so the k-th exact schema belongs to out[k].
	if exact := exactSchemas(raw); len(exact) == len(out) {
		for k := range out {
			if out[k].InputSchema != nil {
				out[k].InputSchemaExact = exact[k]
			}
		}
	}
	return out
}

func (r *reader) skills(raw json.RawMessage) []Skill {
	var out []Skill
	r.objects(r.decode(raw, "skills"), "skills", func(m map[string]any, path string) {
		s := Skill{VersionID: field[string](r, m, path, "versionId"), Content: field[string](r, m, path, "content")}
		at := path + ".metadata"
		metadata := field[map[string]any](r, m, path, "metadata")
		s.Name = field[string](r, metadata, at, "name") // releases compiled before task 26 carry none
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
