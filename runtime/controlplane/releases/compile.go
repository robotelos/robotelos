// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package releases compiles an agent version and its resolved dependencies into the flat,
// self-contained, content-addressed document the data plane reads (ADR 0013). It is the only
// place where the normalized authoring graph becomes a release, and it is pure: no database,
// no clock, no randomness, so the same input always gives the same bytes and the same digest.
package releases

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/robotelos/robotelos/runtime/internal/domain/releaseadmit"
)

// SchemaVersion is the current release artifact format. It pins the effective execution strategy with all resolved
// agent dependencies so the data plane does not have to infer how an omitted authoring field should behave.
const SchemaVersion = 4

// CapabilitySchemaVersion is the format of a release that carries capabilities (ADR 0058). Only such a release has it, so
// that every other release keeps its bytes. The runtime reads it in development only (fleet.ReleaseStrategyIn): everywhere
// else nothing executes a capability, and a release that names one must be refused and not run without it.
const CapabilitySchemaVersion = 5

var (
	// ErrInvalidSource means the input cannot be compiled into a release.
	ErrInvalidSource = errors.New("invalid release source")
	// ErrSecretInRelease means a secret value, not a reference, was found where it would
	// be written into a release (ADR 0005).
	ErrSecretInRelease = errors.New("secret value in release source")
	// ErrDigestMismatch means the bytes do not match the digest.
	ErrDigestMismatch = errors.New("release digest mismatch")
)

// The visibilities of an agent.
const (
	VisibilityPublic   = "public"
	VisibilityInternal = "internal"
)

// SecretRefPrefix starts every reference to a secret in the secret store.
const SecretRefPrefix = "secret://"

var digestFormat = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// Source is everything a release is made of, already resolved by the caller.
type Source struct {
	Agent AgentInfo
	// Version is the agent version number. It is provenance for the caller and is not part
	// of the artifact: identical content has the same digest whatever its number.
	Version     int
	Spec        Spec
	Model       ModelRef
	Prompt      *PromptRef
	Personality *PromptRef
	Skills      []SkillRef
	Tools       []ToolRef
	SubAgents   []SubAgentRef
	// Capabilities are the product capabilities that tools of this release carry out; none keeps schema 4.
	Capabilities []CapabilityRef
}

// CapabilityRef is the frozen mapping of one capability to a pinned tool version. ReadOnlyHint is what the server said of
// that version; it is kept here and not with the tool, so that tools[] is written as before.
type CapabilityRef struct {
	Capability, ContractVersion   string
	ServerID, Tool, ToolVersionID string
	Access                        string
	ReadOnlyHint                  bool
	Input, Output                 map[string]string
}

// AgentInfo names the agent.
//
// Visibility is "public" or "internal"; empty means internal. Only a public agent writes its visibility and
// description into the release, because the data plane serves a public agent's card (ADR 0043) and has no
// control plane database to ask. An internal agent compiles exactly as before, so no existing digest changes.
type AgentInfo struct{ ID, Name, Visibility, Description string }

// Spec holds the behaviour settings of the version.
type Spec struct {
	Temperature     *float64
	MaxSteps        *int
	MaxOutputTokens *int
	ExecutionType   string
	// Strategy names a typed native strategy; an omitted authoring value resolves to goal_task at compilation.
	Strategy        string
	InterruptOn     map[string]any
	GuardrailsInput []any
	GuardrailsOut   []any
	RuntimeBehavior map[string]any
	VoiceSettings   map[string]any
}

// ModelRef is a pinned model version.
type ModelRef struct {
	VersionID  string
	Provider   string
	Model      string
	Parameters map[string]any
	// AuthStrategy says how the runtime authenticates to the provider (api_key, iam, service_account, oauth or none; none means no credential).
	AuthStrategy string
	// AuthConfig holds the settings of that, such as a base URL or a deployment name. It never holds a secret: a value
	// under a key that names one is refused.
	AuthConfig      map[string]any
	ContextWindow   *int
	MaxOutputTokens *int
	Capabilities    []string
	// SecretRef points to the credential in the secret store; empty if none is needed (auth strategy none). The value is never in a release,
	// and a rotation changes the value behind the reference, not the release.
	SecretRef string
}

// PromptRef is a pinned prompt version with its resolved text. The type, arguments, messages and output contract are
// what the prompt states beyond its text.
type PromptRef struct {
	VersionID, Content string
	Type               string // chat, completion or personality; empty states none
	Args               []any
	Messages           []any
	Output             *OutputContract
}

// OutputContract is what a prompt demands of the answer. A text answer needs no contract and is left out.
type OutputContract struct {
	Mode       string // text, object, array or enum
	Schema     map[string]any
	EnumValues []string
	Examples   []any
	Strict     bool
}

// SkillRef is a pinned skill version with its resolved content. Tools are the MCP tools the version allows: the skill
// names a tool, not one of its versions, so what is carried is which tool, by id, name and server.
type SkillRef struct {
	VersionID string
	Content   string
	Metadata  map[string]any
	Modality  string
	Channels  []string
	Examples  []string
	Features  map[string]any
	Tools     []SkillToolRef
}

// SkillToolRef names a tool a skill version allows.
type SkillToolRef struct{ ToolID, Name, Server string }

// ToolRef is a pinned tool version with its resolved definition and the MCP server it is called on, as that server is
// when the release is made.
type ToolRef struct {
	VersionID  string
	Definition map[string]any
	Server     *ServerRef
}

// ServerRef is the MCP server of a tool, as its contract is: its transport, the kind of authentication and the settings
// that are not secret, and whether the user's token is forwarded. It carries neither an address nor a credential: those
// belong to the binding of the server in an environment, and reach the runtime with the deployment (step 6 of
// docs/architecture/web-slices-on-control-plane.md), so one release is the same artifact in every environment.
type ServerRef struct {
	ID, VersionID, Name string
	Transport           string
	AuthType            string
	AuthConfig          map[string]any
	ForwardUserToken    bool
}

// SubAgentRef pins a sub-agent to the exact release it was published as.
type SubAgentRef struct {
	AgentID       string
	AgentName     string
	VersionID     string
	ReleaseDigest string
}

// Artifact is a compiled release.
type Artifact struct {
	// Bytes is the canonical JSON document.
	Bytes         []byte
	Digest        string
	SchemaVersion int
}

// Compile validates the source and returns its artifact. It does not change its input.
func Compile(src Source) (Artifact, error) {
	if err := validate(src); err != nil {
		return Artifact{}, err
	}
	strategy := src.Spec.Strategy
	if strategy == "" {
		strategy = "goal_task"
	}
	doc := map[string]any{
		"apiVersion":    "robotelos.io/v1",
		"kind":          "AgentRelease",
		"schemaVersion": SchemaVersion,
		"agent":         agentDoc(src.Agent),
		"model":         modelDoc(src.Model),
		"instructions": map[string]any{
			"prompt":      promptDoc(src.Prompt),
			"personality": promptDoc(src.Personality),
		},
		"skills":    skillDocs(src.Skills),
		"tools":     toolDocs(src.Tools),
		"subAgents": subAgentDocs(src.SubAgents),
		"settings":  settingsDoc(src.Spec, strategy),
	}
	schema := SchemaVersion
	if len(src.Capabilities) > 0 {
		schema = CapabilitySchemaVersion
		doc["schemaVersion"] = schema
		doc["capabilities"] = capabilityDocs(src.Capabilities)
	}
	b, err := canonicalJSON(doc)
	if err != nil {
		return Artifact{}, fmt.Errorf("%w: %w", ErrInvalidSource, err)
	}
	if strategy == "react" {
		// A release that breaks a rule of the react admission is not published (AdmitReact). The compiled artifact is
		// checked, not the source, so that the indices of a rule are the ones of the release.
		if err := AdmitReact(b); err != nil {
			return Artifact{}, err
		}
	}
	return Artifact{Bytes: b, Digest: Digest(b), SchemaVersion: schema}, nil
}

// Digest returns the content address of an artifact: "sha256:" and 64 hex digits.
func Digest(artifact []byte) string {
	sum := sha256.Sum256(artifact)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Verify reports whether the bytes have the digest.
func Verify(artifact []byte, digest string) error {
	if Digest(artifact) != digest {
		return ErrDigestMismatch
	}
	return nil
}

// ValidDigest reports whether s has the form of a release digest.
func ValidDigest(s string) bool { return digestFormat.MatchString(s) }

func validate(src Source) error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalidSource, fmt.Sprintf(format, args...))
	}
	if src.Agent.ID == "" || src.Agent.Name == "" {
		return bad("the agent needs an id and a name")
	}
	switch src.Agent.Visibility {
	case "", VisibilityInternal, VisibilityPublic:
	default:
		return bad("unknown agent visibility %q", src.Agent.Visibility)
	}
	if src.Model.VersionID == "" || src.Model.Provider == "" || src.Model.Model == "" {
		return bad("the model version, provider and model are required")
	}
	switch src.Spec.ExecutionType {
	case "", "standard", "state_machine":
	default:
		return bad("unknown execution type %q", src.Spec.ExecutionType)
	}
	switch src.Spec.Strategy {
	case "", "goal_task", "react":
	default:
		return bad("unknown agent strategy %q", src.Spec.Strategy)
	}
	if src.Spec.Strategy != "" && src.Spec.ExecutionType == "state_machine" {
		return bad("agent strategy cannot be combined with the state_machine execution type")
	}
	if t := src.Spec.Temperature; t != nil && (*t < 0 || *t > 2) {
		return bad("temperature %v is outside 0..2", *t)
	}
	if v := src.Spec.MaxSteps; v != nil && *v <= 0 {
		return bad("max steps must be positive")
	}
	if v := src.Spec.MaxOutputTokens; v != nil && *v <= 0 {
		return bad("max output tokens must be positive")
	}
	if _, err := releaseadmit.QuestionLimit(src.Spec.RuntimeBehavior); err != nil {
		return bad("runtime behavior: %v", err)
	}
	if _, err := releaseadmit.AdmissionRate(src.Spec.RuntimeBehavior); err != nil {
		return bad("runtime behavior: %v", err)
	}
	seen := map[string]bool{}
	for _, s := range src.Skills {
		if s.VersionID == "" || seen["skill:"+s.VersionID] {
			return bad("skill versions must be present and unique")
		}
		seen["skill:"+s.VersionID] = true
	}
	for _, tool := range src.Tools {
		if tool.VersionID == "" || seen["tool:"+tool.VersionID] {
			return bad("tool versions must be present and unique")
		}
		seen["tool:"+tool.VersionID] = true
		if name, _ := tool.Definition["name"].(string); name == "" {
			return bad("tool version %s has no name", tool.VersionID)
		}
	}
	for _, s := range src.SubAgents {
		if s.AgentID == "" || s.VersionID == "" || seen["agent:"+s.VersionID] {
			return bad("sub-agent releases must be present and unique")
		}
		seen["agent:"+s.VersionID] = true
		if !ValidDigest(s.ReleaseDigest) {
			return bad("sub-agent %s is not pinned to a release digest", s.AgentName)
		}
	}
	if err := validateCapabilities(src); err != nil {
		return err
	}
	if err := validateSchema3(src); err != nil {
		return err
	}
	if src.Model.SecretRef != "" && !strings.HasPrefix(src.Model.SecretRef, SecretRefPrefix) {
		return fmt.Errorf("%w: the model credential must be a %s reference", ErrSecretInRelease, SecretRefPrefix)
	}
	for _, m := range []map[string]any{src.Model.Parameters, src.Model.AuthConfig, src.Spec.RuntimeBehavior, src.Spec.VoiceSettings, src.Spec.InterruptOn} {
		if err := scanForSecrets(m, ""); err != nil {
			return err
		}
	}
	return nil
}

// validateSchema3 checks what the schema of version 3 added: an output contract of a known mode, a tool server that is
// complete and holds a reference and no value, and an allowed tool that is named.
func validateSchema3(src Source) error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalidSource, fmt.Sprintf(format, args...))
	}
	for _, p := range []*PromptRef{src.Prompt, src.Personality} {
		if p == nil || p.Output == nil {
			continue
		}
		switch p.Output.Mode {
		case "", "text", "object", "array", "enum":
		default:
			return bad("prompt version %s: unknown output mode %q", p.VersionID, p.Output.Mode)
		}
		if err := scanForSecrets(p.Output.Schema, ""); err != nil {
			return err
		}
	}
	for _, s := range src.Skills {
		for _, t := range s.Tools {
			if t.ToolID == "" || t.Name == "" {
				return bad("skill version %s allows a tool without an id or a name", s.VersionID)
			}
		}
		if err := scanForSecrets(s.Features, ""); err != nil {
			return err
		}
	}
	for _, t := range src.Tools {
		srv := t.Server
		if srv == nil {
			continue
		}
		if srv.Name == "" {
			return bad("tool version %s: its MCP server needs a name", t.VersionID)
		}
		if err := scanForSecrets(srv.AuthConfig, ""); err != nil {
			return err
		}
	}
	return nil
}

// validateCapabilities checks what the compiler can see of the capabilities: the strategy, one entry each, and a tool
// that the release holds. The contracts are checked by the authoring service.
func validateCapabilities(src Source) error {
	if len(src.Capabilities) == 0 {
		return nil
	}
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalidSource, fmt.Sprintf(format, args...))
	}
	if (src.Spec.Strategy != "" && src.Spec.Strategy != "goal_task") || src.Spec.ExecutionType == "state_machine" {
		return bad("capabilities are for the goal_task strategy only")
	}
	seen := map[string]bool{}
	for _, c := range src.Capabilities {
		if c.Capability == "" || seen[c.Capability] {
			return bad("capabilities must be named and unique")
		}
		seen[c.Capability] = true
		if !slices.ContainsFunc(src.Tools, func(t ToolRef) bool { return t.VersionID == c.ToolVersionID }) {
			return bad("the capability %s names a tool that the release does not hold", c.Capability)
		}
	}
	return nil
}

// scanForSecrets refuses a string value under a key that names a credential unless the
// value is a reference to the secret store.
func scanForSecrets(v any, key string) error {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			if err := scanForSecrets(child, k); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range x {
			if err := scanForSecrets(child, key); err != nil {
				return err
			}
		}
	case string:
		if secretKey(key) && !strings.HasPrefix(x, SecretRefPrefix) {
			return fmt.Errorf("%w: %q must be a %s reference", ErrSecretInRelease, key, SecretRefPrefix)
		}
	}
	return nil
}

func secretKey(key string) bool {
	k := strings.NewReplacer("_", "", "-", "", ".", "").Replace(strings.ToLower(key))
	if k == "" {
		return false
	}
	for _, part := range []string{"secret", "password", "passwd", "credential", "apikey", "privatekey", "bearer"} {
		if strings.Contains(k, part) {
			return true
		}
	}
	return strings.HasSuffix(k, "token")
}

func modelDoc(m ModelRef) map[string]any {
	doc := map[string]any{
		"versionId":  m.VersionID,
		"provider":   m.Provider,
		"model":      m.Model,
		"parameters": nonNil(m.Parameters),
	}
	if m.AuthStrategy != "" {
		doc["authStrategy"] = m.AuthStrategy
	}
	if len(m.AuthConfig) > 0 {
		doc["authConfig"] = m.AuthConfig
	}
	if m.ContextWindow != nil {
		doc["contextWindow"] = *m.ContextWindow
	}
	if m.MaxOutputTokens != nil {
		doc["maxOutputTokens"] = *m.MaxOutputTokens
	}
	if len(m.Capabilities) > 0 {
		doc["capabilities"] = sortedCopy(m.Capabilities)
	}
	if m.SecretRef != "" {
		doc["secretRef"] = m.SecretRef
	}
	return doc
}

func agentDoc(a AgentInfo) map[string]any {
	doc := map[string]any{"id": a.ID, "name": a.Name}
	if a.Visibility == VisibilityPublic {
		doc["visibility"] = VisibilityPublic
		if a.Description != "" {
			doc["description"] = a.Description
		}
	}
	return doc
}

// AgentDocMatches reports whether the agent document of a stored release is the one the agent would write now. A release
// is reused when nothing changed since it was made; the draft revision does not move when the agent's name, visibility or
// description changes, so this says it for them. An artifact that cannot be read never matches.
func AgentDocMatches(artifact []byte, now AgentInfo) bool {
	var doc struct {
		Agent map[string]any `json:"agent"`
	}
	if err := json.Unmarshal(artifact, &doc); err != nil || doc.Agent == nil {
		return false
	}
	want, err := json.Marshal(agentDoc(now))
	if err != nil {
		return false
	}
	have, err := json.Marshal(doc.Agent)
	return err == nil && bytes.Equal(have, want)
}

func promptDoc(p *PromptRef) any {
	if p == nil {
		return nil
	}
	doc := map[string]any{"versionId": p.VersionID, "content": p.Content}
	if p.Type != "" {
		doc["type"] = p.Type
	}
	if len(p.Args) > 0 {
		doc["args"] = p.Args
	}
	if p.Messages != nil {
		doc["messages"] = p.Messages
	}
	if o := p.Output; o != nil && o.Mode != "" && o.Mode != "text" {
		out := map[string]any{"mode": o.Mode, "strict": o.Strict}
		if len(o.Schema) > 0 {
			out["schema"] = o.Schema
		}
		if len(o.EnumValues) > 0 {
			out["enumValues"] = append([]string(nil), o.EnumValues...)
		}
		if len(o.Examples) > 0 {
			out["examples"] = o.Examples
		}
		doc["output"] = out
	}
	return doc
}

func skillDocs(in []SkillRef) []any {
	sorted := append([]SkillRef(nil), in...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].VersionID < sorted[j].VersionID })
	out := make([]any, 0, len(sorted))
	for _, s := range sorted {
		doc := map[string]any{"versionId": s.VersionID, "content": s.Content, "metadata": nonNil(s.Metadata)}
		if s.Modality != "" {
			doc["modality"] = s.Modality
		}
		if len(s.Channels) > 0 {
			doc["channels"] = append([]string(nil), s.Channels...)
		}
		if len(s.Examples) > 0 {
			doc["examples"] = append([]string(nil), s.Examples...)
		}
		if len(s.Features) > 0 {
			doc["features"] = s.Features
		}
		if len(s.Tools) > 0 {
			doc["tools"] = skillToolDocs(s.Tools)
		}
		out = append(out, doc)
	}
	return out
}

// skillToolDocs lists the tools a skill version allows, in the order of their ids: the set is what matters.
func skillToolDocs(in []SkillToolRef) []any {
	sorted := append([]SkillToolRef(nil), in...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ToolID < sorted[j].ToolID })
	out := make([]any, 0, len(sorted))
	for _, t := range sorted {
		out = append(out, map[string]any{"toolId": t.ToolID, "name": t.Name, "server": t.Server})
	}
	return out
}

func toolDocs(in []ToolRef) []any {
	sorted := append([]ToolRef(nil), in...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].VersionID < sorted[j].VersionID })
	out := make([]any, 0, len(sorted))
	for _, t := range sorted {
		doc := map[string]any{"versionId": t.VersionID, "definition": t.Definition}
		if t.Server != nil {
			doc["server"] = serverDoc(*t.Server)
		}
		out = append(out, doc)
	}
	return out
}

func serverDoc(s ServerRef) map[string]any {
	doc := map[string]any{
		"id": s.ID, "versionId": s.VersionID, "name": s.Name, "transport": s.Transport,
		"authType": s.AuthType, "forwardUserToken": s.ForwardUserToken,
	}
	if len(s.AuthConfig) > 0 {
		doc["authConfig"] = s.AuthConfig
	}
	return doc
}

func capabilityDocs(in []CapabilityRef) []any {
	sorted := append([]CapabilityRef(nil), in...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Capability < sorted[j].Capability })
	out := make([]any, 0, len(sorted))
	for _, c := range sorted {
		out = append(out, map[string]any{
			"capability": c.Capability, "contractVersion": c.ContractVersion, "server": c.ServerID, "tool": c.Tool,
			"toolVersionId": c.ToolVersionID, "access": c.Access, "readOnlyHint": c.ReadOnlyHint,
			"input": fieldMap(c.Input), "output": fieldMap(c.Output),
		})
	}
	return out
}

func fieldMap(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

func subAgentDocs(in []SubAgentRef) []any {
	sorted := append([]SubAgentRef(nil), in...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].VersionID < sorted[j].VersionID })
	out := make([]any, 0, len(sorted))
	for _, s := range sorted {
		out = append(out, map[string]any{"agentId": s.AgentID, "agentName": s.AgentName, "versionId": s.VersionID, "releaseDigest": s.ReleaseDigest})
	}
	return out
}

func settingsDoc(s Spec, strategy string) map[string]any {
	executionType := s.ExecutionType
	if executionType == "" {
		executionType = "standard"
	}
	doc := map[string]any{
		"executionType":   executionType,
		"interruptOn":     nonNil(s.InterruptOn),
		"guardrails":      map[string]any{"input": nonNilSlice(s.GuardrailsInput), "output": nonNilSlice(s.GuardrailsOut)},
		"runtimeBehavior": nonNil(s.RuntimeBehavior),
	}
	if s.Temperature != nil {
		doc["temperature"] = *s.Temperature
	}
	if s.MaxSteps != nil {
		doc["maxSteps"] = *s.MaxSteps
	}
	if s.MaxOutputTokens != nil {
		doc["maxOutputTokens"] = *s.MaxOutputTokens
	}
	if s.VoiceSettings != nil {
		doc["voiceSettings"] = s.VoiceSettings
	}
	doc["strategy"] = strategy
	return doc
}

func nonNil(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func nonNilSlice(s []any) []any {
	if s == nil {
		return []any{}
	}
	return s
}

// canonicalJSON encodes v with sorted object keys, no insignificant whitespace and no
// HTML escaping. encoding/json sorts map keys, so a document built of maps is canonical.
func canonicalJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, fmt.Errorf("encode canonical JSON: %w", err)
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func sortedCopy(in []string) []any {
	sorted := append([]string(nil), in...)
	sort.Strings(sorted)
	out := make([]any, len(sorted))
	for i, v := range sorted {
		out[i] = v
	}
	return out
}
