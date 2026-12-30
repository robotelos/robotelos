// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package agents owns the authoring lifecycle of an agent: the agent record, its one
// mutable working draft, immutable numbered versions, and the compiled release made when a
// version is created (ADR-0067 of the predecessor: edits stay drafts until a version is created).
package agents

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/core/page"
	"github.com/robotelos/robotelos/runtime/controlplane/releases"
	"github.com/robotelos/robotelos/runtime/internal/domain/releaseadmit"
)

// Service is the agent authoring service. Every method runs in an account-scoped
// transaction as the calling member.
type Service struct{ pool *pgxpool.Pool }

// New constructs the service over the restricted application role (robotelos_app).
func New(pool *pgxpool.Pool) (*Service, error) {
	if pool == nil {
		return nil, errors.New("PostgreSQL pool is required")
	}
	return &Service{pool: pool}, nil
}

// Spec is the editable content of an agent: what a draft holds and a version freezes.
type Spec struct {
	ModelVersionID       string
	PromptVersionID      string
	PersonalityVersionID string
	// Strategy is empty for the legacy runtime configuration, or one of the typed native strategies.
	Strategy         string
	Temperature      *float64
	MaxSteps         *int
	MaxOutputTokens  *int
	ExecutionType    string
	InterruptOn      map[string]any
	RuntimeBehavior  map[string]any
	VoiceSettings    map[string]any
	GuardrailsInput  []any
	GuardrailsOutput []any
	SkillVersionIDs  []string
	// Servers are the MCP servers the agent uses: one pinned server version each, and the tools taken from its catalog.
	// A server that a pinned skill allows tools of is pinned too, with no tool of its own.
	Servers []ServerPin
	// SubAgentReleaseIDs pin created releases of other agents; a working draft cannot be linked.
	SubAgentReleaseIDs []string
	// Capabilities are the product capabilities that pinned tools carry out; none keeps the agent as it was.
	Capabilities []CapabilityPin
}

// ServerPin is the version of one MCP server that an agent release pins, and the tools it uses from the catalog of that
// version. The server version is the immutable contract and tool catalog of the server: what a tool is cannot move under
// a released agent. Where the server is reached (its address and credential) is a binding per environment, pinned by the
// deployment and not by the agent.
type ServerPin struct {
	ServerID string
	// ServerVersionID is empty on input: the pin the draft already holds for the server, else its current version. A
	// draft read back always names it.
	ServerVersionID string
	// Tools are the names of the tools used, from the catalog of that version.
	Tools []string
	// ServerName and ServerVersion are read back for display and are ignored on input.
	ServerName    string
	ServerVersion int
}

// Agent is the agent record.
type Agent struct {
	ID          string
	Name        string
	Description string
	// Category is a label the UI groups by; empty means none.
	Category string
	// Scope is team or personal; the owner of a personal agent is the only member who sees it.
	Scope       string
	OwnerUserID string
	// Visibility is internal (the default) or public. A public agent of the team scope is offered to other systems
	// through the A2A front door once a release made after the change is served; a change of it is not a new version.
	Visibility string
	// CurrentReleaseID is the latest published release, empty until the first one exists.
	CurrentReleaseID string
	// Version is the number a change of the agent is built on (ExpectVersion): it moves with every change of what the
	// draft holds and with every release made, and not with a rename. It is not a release number.
	Version   int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Draft is the working draft of an agent.
type Draft struct {
	AgentID string
	// Revision counts every change to the draft and to what it links; pass it back to
	// UpdateDraft and CreateRelease so a change made meanwhile is refused, not overwritten.
	Revision int64
	// ChangedSinceVersion is true when the draft holds changes no release has taken.
	ChangedSinceVersion bool
	Spec                Spec
}

// Release is a numbered, immutable release of an agent.
type Release struct {
	// ID names the release everywhere outside the store (agent_versions.id).
	ID      string
	AgentID string
	Number  int
	Status  string
	// RowID is the id of the agent_releases row that holds the artifact. It is internal and never shown.
	RowID         string
	Digest        string
	SchemaVersion int
	PublishedAt   time.Time
	// Artifact is the exact canonical text the digest covers. Only GetRelease fills it.
	Artifact string
}

// CreateAgent is the input of CreateAgent.
type CreateAgent struct {
	Name        string
	Description string
	Category    string
	// Scope is team (the default) or personal; a personal agent belongs to the member who creates it.
	Scope string
	Spec  Spec
	// CommandID is an optional stable UUID for retry-safe command producers. Direct human creates
	// may omit it; commands with an ID persist an atomic receipt scoped to account and subject.
	CommandID string
}

// CreateReceipt identifies the committed result of a retry-safe CreateAgent command.
type CreateReceipt struct {
	CommandID     string
	PayloadDigest string
	AgentID       string
}

// maxToolNameLength bounds the name of a tool in a pin.
// Visibility values of an agent; they are the values the release compiler knows.
const (
	VisibilityPublic   = releases.VisibilityPublic
	VisibilityInternal = releases.VisibilityInternal
)

const maxToolNameLength = 128

var agentName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// ValidName reports whether s is a valid agent name; the database enforces the same rule (agents_name_format,
// agents_name_no_consecutive_hyphens and agents_name_not_uuid). A name shaped like an id is no name (issue #230).
func ValidName(s string) bool {
	return len(s) >= 1 && len(s) <= 64 && agentName.MatchString(s) && !strings.Contains(s, "--") && !core.IsUUID(s)
}

// checkName refuses a name ValidName does not accept, naming the rule it breaks.
func checkName(s string) error {
	if err := core.CheckNameIsNoID(s); err != nil {
		return err
	}
	if !ValidName(s) {
		return core.Errorf(core.ErrInvalid, "agent names are 1 to 64 lower-case letters, digits and single hyphens")
	}
	return nil
}

func (s Spec) validate() error {
	if !core.IsUUID(s.ModelVersionID) {
		return core.Errorf(core.ErrInvalid, "a model version is required")
	}
	for _, id := range append(append([]string{s.PromptVersionID, s.PersonalityVersionID}, s.SkillVersionIDs...), s.SubAgentReleaseIDs...) {
		if id != "" && !core.IsUUID(id) {
			return core.Errorf(core.ErrInvalid, "%q is not a valid id", id)
		}
	}
	for _, p := range s.Servers {
		if !core.IsUUID(p.ServerID) || (p.ServerVersionID != "" && !core.IsUUID(p.ServerVersionID)) {
			return core.Errorf(core.ErrInvalid, "an MCP server pin needs the id of the server and, when it names one, the id of a version of it")
		}
		for _, tool := range p.Tools {
			if tool == "" || len(tool) > maxToolNameLength {
				return core.Errorf(core.ErrInvalid, "a tool is named by 1 to %d characters", maxToolNameLength)
			}
		}
	}
	if t := s.Temperature; t != nil && (*t < 0 || *t > 2) {
		return core.Errorf(core.ErrInvalid, "temperature must be between 0 and 2")
	}
	if v := s.MaxSteps; v != nil && *v <= 0 {
		return core.Errorf(core.ErrInvalid, "max steps must be positive")
	}
	if v := s.MaxOutputTokens; v != nil && *v <= 0 {
		return core.Errorf(core.ErrInvalid, "max output tokens must be positive")
	}
	if _, err := releaseadmit.QuestionLimit(s.RuntimeBehavior); err != nil {
		return core.Errorf(core.ErrInvalid, "runtime behavior: %v", err)
	}
	if _, err := releaseadmit.AdmissionRate(s.RuntimeBehavior); err != nil {
		return core.Errorf(core.ErrInvalid, "runtime behavior: %v", err)
	}
	switch s.ExecutionType {
	case "", "standard", "state_machine":
	default:
		return core.Errorf(core.ErrInvalid, "unknown execution type %q", s.ExecutionType)
	}
	switch s.Strategy {
	case "", "goal_task", "react":
	default:
		return core.Errorf(core.ErrInvalid, "unknown agent strategy %q", s.Strategy)
	}
	if s.Strategy != "" && s.ExecutionType == "state_machine" {
		return core.Errorf(core.ErrInvalid, "agent strategy cannot be combined with the legacy state_machine execution type")
	}
	return checkCapabilities(s)
}

// defaultStrategy resolves an omitted strategy to goal_task. A state_machine agent chose none and is left as it is:
// the release resolves it to goal_task, and an explicit strategy next to state_machine stays invalid.
func (s *Spec) defaultStrategy() {
	if s.Strategy == "" && s.ExecutionType != "state_machine" {
		s.Strategy = "goal_task"
	}
}

// CreateAgent creates the agent and its working draft in one transaction.
func (s *Service) CreateAgent(ctx context.Context, actor core.Actor, in CreateAgent) (Agent, Draft, error) {
	a, d, _, err := s.CreateAgentWithReceipt(ctx, actor, in)
	return a, d, err
}

// CreateAgentWithReceipt creates an agent and its working draft atomically, and when CommandID
// is supplied, persists a replay receipt in that same transaction. A replay checks the caller's
// current read permission before returning the resource state.
func (s *Service) CreateAgentWithReceipt(ctx context.Context, actor core.Actor, in CreateAgent) (Agent, Draft, CreateReceipt, error) {
	var agent Agent
	var draft Draft
	var receipt CreateReceipt
	in.Spec.defaultStrategy()
	if in.Scope == "" {
		in.Scope = ScopeTeam
	}
	if in.CommandID != "" && !core.IsUUID(in.CommandID) {
		return agent, draft, receipt, core.Errorf(core.ErrInvalid, "command_id must be a UUID")
	}
	in.CommandID = strings.ToLower(in.CommandID)
	digest, err := createAgentDigest(in)
	if err != nil {
		return agent, draft, receipt, fmt.Errorf("digest CreateAgent command: %w", err)
	}
	err = core.InTx(ctx, s.pool, actor, core.PermAgentsCreate, func(ctx context.Context, tx pgx.Tx) error {
		if in.CommandID != "" {
			// Serialize this scoped command before checking its receipt or creating anything.
			lockKey := strings.ToLower(actor.AccountID) + ":" + strings.ToLower(actor.UserID) + ":" + in.CommandID
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, lockKey); err != nil {
				return fmt.Errorf("lock CreateAgent command: %w", err)
			}
			var existingDigest, existingAgentID string
			err := tx.QueryRow(ctx, `SELECT payload_digest, agent_id FROM agent_create_command_receipts
				WHERE account_id = $1 AND subject_user_id = $2 AND command_id = $3`, actor.AccountID, actor.UserID, in.CommandID).Scan(&existingDigest, &existingAgentID)
			if err == nil {
				if existingDigest != digest {
					return core.Errorf(core.ErrConflict, "command_id was already used with a different CreateAgent payload")
				}
				if err := core.Require(ctx, tx, actor, core.PermAgentsRead); err != nil {
					return err
				}
				if agent, err = loadAgent(ctx, tx, existingAgentID); err != nil {
					if errors.Is(err, core.ErrNotFound) {
						receipt = CreateReceipt{CommandID: in.CommandID, PayloadDigest: existingDigest, AgentID: existingAgentID}
						return nil
					}
					return err
				}
				if draft, err = loadDraft(ctx, tx, existingAgentID); err != nil {
					return err
				}
				receipt = CreateReceipt{CommandID: in.CommandID, PayloadDigest: existingDigest, AgentID: existingAgentID}
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("read CreateAgent command receipt: %w", err)
			}
		}
		// Checked after the permission, so a caller who may not create agents learns nothing about the rules.
		if err := checkName(in.Name); err != nil {
			return err
		}
		scope, err := checkMetadata(in.Description, in.Category, in.Scope)
		if err != nil {
			return err
		}
		if err := in.Spec.validate(); err != nil {
			return err
		}
		owner := (*string)(nil)
		if scope == ScopePersonal {
			owner = &actor.UserID
		}
		pins, err := s.checkSpec(ctx, tx, scope, nil, in.Spec)
		if err != nil {
			return err
		}
		spec := in.Spec
		spec.Servers = pins.pins()
		spec.Capabilities = normalCapabilities(spec.Capabilities)
		err = tx.QueryRow(ctx, `INSERT INTO agents (account_id, name, description, category, scope, owner_user_id, created_by, updated_by)
			VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, ''), $5, $6, $7, $7) RETURNING id, created_at, updated_at`,
			actor.AccountID, in.Name, in.Description, in.Category, scope, owner, actor.UserID).Scan(&agent.ID, &agent.CreatedAt, &agent.UpdatedAt)
		if err != nil {
			return mapWriteError(err, "agent")
		}
		agent.Name, agent.Description, agent.Category, agent.Scope, agent.Visibility, agent.Version = in.Name, in.Description, in.Category, scope, VisibilityInternal, 1
		if owner != nil {
			agent.OwnerUserID = *owner
		}
		var draftID string
		if err := insertDraft(ctx, tx, actor, agent.ID, spec, &draftID); err != nil {
			return err
		}
		if err := replaceLinks(ctx, tx, actor, draftID, Spec{}, spec); err != nil {
			return err
		}
		if err := replaceServerPins(ctx, tx, actor, draftID, nil, pins); err != nil {
			return err
		}
		if draft, err = loadDraft(ctx, tx, agent.ID); err != nil {
			return err
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "agent.created", map[string]any{"agentId": agent.ID, "name": agent.Name, "scope": scope}); err != nil {
			return err
		}
		if err := core.Audit(ctx, tx, actor, "agent.create", "agent", agent.ID, map[string]any{"name": agent.Name, "scope": scope}); err != nil {
			return err
		}
		if in.CommandID != "" {
			if _, err := tx.Exec(ctx, `INSERT INTO agent_create_command_receipts
				(account_id, subject_user_id, command_id, payload_digest, agent_id)
				VALUES ($1, $2, $3, $4, $5)`, actor.AccountID, actor.UserID, in.CommandID, digest, agent.ID); err != nil {
				return fmt.Errorf("save CreateAgent command receipt: %w", err)
			}
			receipt = CreateReceipt{CommandID: in.CommandID, PayloadDigest: digest, AgentID: agent.ID}
		}
		return nil
	})
	return agent, draft, receipt, err
}

// createAgentDigest is stored in the command receipts, so a retried command must digest the same after any change of the
// Go types. The keys, their order and the absence of omitempty are therefore spelled out here and are not Spec's to change:
// SubAgentVersionIDs keeps the name it had when receipts were first written. A new field of Spec has to be added here.
func createAgentDigest(in CreateAgent) (string, error) {
	type capability struct {
		Capability, ServerID, Tool, Access string
		Input, Output                      map[string]string
	}
	type spec struct {
		ModelVersionID       string
		PromptVersionID      string
		PersonalityVersionID string
		Strategy             string
		Temperature          *float64
		MaxSteps             *int
		MaxOutputTokens      *int
		ExecutionType        string
		InterruptOn          map[string]any
		RuntimeBehavior      map[string]any
		VoiceSettings        map[string]any
		GuardrailsInput      []any
		GuardrailsOutput     []any
		SkillVersionIDs      []string
		Servers              []ServerPin
		SubAgentVersionIDs   []string
		// Left out when there is none, so the digests of receipts written before capabilities existed stay.
		Capabilities []capability `json:",omitempty"`
	}
	s := in.Spec
	var capabilities []capability
	for _, c := range s.Capabilities {
		capabilities = append(capabilities, capability(c))
	}
	canonical := struct {
		Name        string
		Description string
		Category    string
		Scope       string
		Spec        spec
	}{in.Name, in.Description, in.Category, in.Scope, spec{
		ModelVersionID: s.ModelVersionID, PromptVersionID: s.PromptVersionID, PersonalityVersionID: s.PersonalityVersionID,
		Strategy: s.Strategy, Temperature: s.Temperature, MaxSteps: s.MaxSteps, MaxOutputTokens: s.MaxOutputTokens,
		ExecutionType: s.ExecutionType, InterruptOn: s.InterruptOn, RuntimeBehavior: s.RuntimeBehavior, VoiceSettings: s.VoiceSettings,
		GuardrailsInput: s.GuardrailsInput, GuardrailsOutput: s.GuardrailsOutput, SkillVersionIDs: s.SkillVersionIDs,
		Servers: s.Servers, SubAgentVersionIDs: s.SubAgentReleaseIDs, Capabilities: capabilities,
	}}
	data, err := json.Marshal(canonical)
	if err != nil {
		return "", fmt.Errorf("encode the document: %w", err)
	}
	digest := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(digest[:]), nil
}

// GetAgent returns one agent of the caller's account.
func (s *Service) GetAgent(ctx context.Context, actor core.Actor, agentID string) (Agent, error) {
	var a Agent
	err := core.InTx(ctx, s.pool, actor, core.PermAgentsRead, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		a, err = loadAgent(ctx, tx, agentID)
		return err
	})
	return a, err
}

// PageSpec is how the list of agents is ordered and paged: by name unless the request says otherwise, ended by the id.
var PageSpec = page.Spec[Agent]{
	Fields: []page.Field[Agent]{
		{Name: "name", Column: "name", Kind: page.Text, Value: func(a Agent) string { return a.Name }},
		{Name: "updated_at", Column: "updated_at", Kind: page.Time, Value: func(a Agent) string { return page.TimeValue(a.UpdatedAt) }},
		{Name: "created_at", Column: "created_at", Kind: page.Time, Value: func(a Agent) string { return page.TimeValue(a.CreatedAt) }},
		{Name: "category", Column: "COALESCE(category, '')", Kind: page.Text, Value: func(a Agent) string { return a.Category }},
		{Name: "scope", Column: "scope", Kind: page.Text, Value: func(a Agent) string { return a.Scope }},
	},
	Default: "name",
	ID:      page.Field[Agent]{Name: "id", Column: "id::text", Kind: page.Text, Value: func(a Agent) string { return a.ID }},
}

// ReleasePageSpec is how the releases of an agent are ordered and paged: by number, the oldest first, ended
// by the id.
var ReleasePageSpec = page.Spec[Release]{
	Fields: []page.Field[Release]{
		{Name: "number", Column: "v.version", Kind: page.Int, Value: func(v Release) string { return page.IntValue(v.Number) }},
	},
	Default: "number",
	ID:      page.Field[Release]{Name: "id", Column: "v.id::text", Kind: page.Text, Value: func(v Release) string { return v.ID }},
}

// ListParams filters and pages the list of agents. Page comes from page.Begin with PageSpec.
type ListParams struct {
	// Query matches the name or the description, ignoring case.
	Query    string
	Scope    string
	Category string
	Page     page.Query[Agent]
}

// ListResult is one page of agents, the token of the next one (empty at the end) and how many agents match.
type ListResult struct {
	Agents        []Agent
	NextPageToken string
	Total         int
}

// ListAgents lists a page of the agents the caller can see: the team's and the caller's own personal ones.
func (s *Service) ListAgents(ctx context.Context, actor core.Actor, params ListParams) (ListResult, error) {
	var result ListResult
	if params.Page.IsZero() {
		params.Page = page.First(PageSpec, page.DefaultSize)
	}
	err := core.InTx(ctx, s.pool, actor, core.PermAgentsRead, func(ctx context.Context, tx pgx.Tx) error {
		like := page.Pattern(params.Query)
		const where = ` WHERE ($1 = '%%' OR name ILIKE $1 OR COALESCE(description, '') ILIKE $1) AND ($2 = '' OR scope = $2) AND ($3 = '' OR category = $3)`
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM agents`+where, like, params.Scope, params.Category).Scan(&result.Total); err != nil {
			return fmt.Errorf("count agents: %w", err)
		}
		after, args := params.Page.After(4)
		rows, err := tx.Query(ctx, `SELECT `+agentColumns+` FROM agents`+where+` AND `+after+` ORDER BY `+params.Page.OrderBy()+fmt.Sprintf(` LIMIT %d`, params.Page.Fetch()),
			append([]any{like, params.Scope, params.Category}, args...)...)
		if err != nil {
			return fmt.Errorf("list agents: %w", err)
		}
		defer rows.Close()
		var read []Agent
		for rows.Next() {
			a, err := scanAgent(rows)
			if err != nil {
				return err
			}
			read = append(read, a)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		result.Agents, result.NextPageToken = params.Page.Next(read)
		return nil
	})
	return result, err
}

// GetDraft returns the working draft.
func (s *Service) GetDraft(ctx context.Context, actor core.Actor, agentID string) (Draft, error) {
	var d Draft
	err := core.InTx(ctx, s.pool, actor, core.PermAgentsRead, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		d, err = loadDraft(ctx, tx, agentID)
		return err
	})
	return d, err
}

// Option changes how a change treats an agent or a draft that has moved on. It carries the lock of core.VersionCheck: one
// rule for every resource changed in place.
type Option func(*options)

// UpdateOption is the name Force had when only UpdateDraft took options.
type UpdateOption = Option

type options struct{ core.VersionCheck }

// ExpectVersion states the version of the agent (Agent.Version) that UpdateAgent and DeleteAgent were built on. Without
// it, and without Force, a caller inside the service changes the agent as it is now; the API requires one or the other.
func ExpectVersion(version int32) Option {
	return func(o *options) { v := int64(version); o.Expected = &v }
}

// Force stores the change on top of what is there now, whatever it was built on. It is the answer of a user who has seen
// a VERSION_CONFLICT and chooses to overwrite; it is never the default.
func Force() Option { return func(o *options) { o.Force = true } }

func optionsOf(opts []Option) options {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	return o
}

// UpdateDraft replaces the draft's content if the draft is still at expectedRevision, or whatever it is at when
// Force is given. Sending the content the draft already has changes nothing, so a retry is safe. A server pin that names
// no version keeps the version the draft pins, or takes the current version of a server the draft did not use before.
func (s *Service) UpdateDraft(ctx context.Context, actor core.Actor, agentID string, expectedRevision int64, spec Spec, opts ...Option) (Draft, error) {
	options := optionsOf(opts)
	spec.defaultStrategy()
	var out Draft
	err := core.InTx(ctx, s.pool, actor, core.PermAgentsUpdate, func(ctx context.Context, tx pgx.Tx) error {
		if err := spec.validate(); err != nil { // after the permission check, as in CreateAgent
			return err
		}
		draftID, revision, err := lockDraft(ctx, tx, agentID)
		if err != nil {
			return err
		}
		current, err := loadDraft(ctx, tx, agentID)
		if err != nil {
			return err
		}
		agent, err := loadAgent(ctx, tx, agentID)
		if err != nil {
			return err
		}
		pins, err := s.checkSpec(ctx, tx, agent.Scope, current.Spec.Servers, spec)
		if err != nil {
			return err
		}
		spec.Servers = pins.pins()
		spec.Capabilities = normalCapabilities(spec.Capabilities)
		if sameSpec(current.Spec, spec) {
			out = current
			return nil
		}
		if revision != expectedRevision && !options.Force {
			return core.NewVersionConflict("agent draft", revision, expectedRevision, "the draft is at revision %d, not %d: reload it and apply again", revision, expectedRevision)
		}
		if err := updateDraftRow(ctx, tx, actor, draftID, spec); err != nil {
			return err
		}
		if err := replaceLinks(ctx, tx, actor, draftID, current.Spec, spec); err != nil {
			return err
		}
		if err := replaceServerPins(ctx, tx, actor, draftID, current.Spec.Servers, pins); err != nil {
			return err
		}
		if out, err = loadDraft(ctx, tx, agentID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE agents SET updated_at = now(), updated_by = $2, version = version + 1 WHERE id = $1`, agentID, actor.UserID); err != nil {
			return fmt.Errorf("touch agent: %w", err)
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "agent.draft.updated", map[string]any{"agentId": agentID, "revision": out.Revision}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "agent.draft.update", "agent", agentID, map[string]any{"revision": out.Revision})
	})
	return out, err
}

// CreateRelease freezes the draft, as it is at expectedRevision, into the next numbered
// release and compiles it. If the draft has not changed since the latest release,
// it returns that release and writes nothing.
func (s *Service) CreateRelease(ctx context.Context, actor core.Actor, agentID string, expectedRevision int64) (Release, error) {
	return s.createRelease(ctx, actor, agentID, expectedRevision, false)
}

// CreatePreview builds the draft as a numbered, immutable release marked preview: a test build that
// runs in dev and is never promoted. It never becomes the agent's current release. If the draft has
// not changed since the latest release, that release is returned, whatever its kind: it is already
// testable.
func (s *Service) CreatePreview(ctx context.Context, actor core.Actor, agentID string, expectedRevision int64) (Release, error) {
	return s.createRelease(ctx, actor, agentID, expectedRevision, true)
}

func (s *Service) createRelease(ctx context.Context, actor core.Actor, agentID string, expectedRevision int64, preview bool) (Release, error) {
	perm, status := core.PermVersionsPublish, "published"
	if preview {
		perm, status = core.PermAgentsUpdate, "preview"
	}
	var out Release
	err := core.InTx(ctx, s.pool, actor, perm, func(ctx context.Context, tx pgx.Tx) error {
		draftID, revision, err := lockDraft(ctx, tx, agentID)
		if err != nil {
			return err
		}
		var released int64
		if err := tx.QueryRow(ctx, `SELECT released_revision FROM agent_versions WHERE id = $1`, draftID).Scan(&released); err != nil {
			return fmt.Errorf("read draft state: %w", err)
		}
		var latestID, latestStatus string
		err = tx.QueryRow(ctx, `SELECT id::text, status FROM agent_versions WHERE agent_id = $1 AND NOT is_working_draft ORDER BY version DESC LIMIT 1`, agentID).Scan(&latestID, &latestStatus)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("read the latest release: %w", err)
		}
		if latestID != "" && revision == released && (preview || latestStatus == "published") {
			// Nothing changed since the latest release: the same content, the same release. (Publishing
			// after a preview of the same draft is a new release: a preview is never what is published.)
			// The draft revision does not move when the agent's name, visibility or description changes, so those
			// are compared with what the release states: a visibility change must reach a new release.
			// A stored react release must also still pass the react check (releases.AdmitReact, the strategy read from
			// the stored artifact): one released before the check, which the data plane refuses, is not handed out
			// again; the draft is compiled anew below, and refused there if it still does not pass. A release that
			// was already released stays as it is and is refused only when a run of it starts.
			latest, err := loadReleaseByID(ctx, tx, latestID)
			if err != nil {
				return err
			}
			info, err := readAgentInfo(ctx, tx, agentID)
			if err != nil {
				return err
			}
			var stored string
			if err := tx.QueryRow(ctx, `SELECT artifact FROM agent_releases WHERE agent_version_id = $1`, latestID).Scan(&stored); err != nil {
				return fmt.Errorf("read the latest release artifact: %w", err)
			}
			if releases.AgentDocMatches([]byte(stored), info) && releases.AdmitReact([]byte(stored)) == nil {
				out = latest
				return nil
			}
		}
		if revision != expectedRevision {
			return core.NewVersionConflict("agent draft", revision, expectedRevision, "the draft is at revision %d, not %d: reload it and create the release again", revision, expectedRevision)
		}
		if !preview {
			var previews int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM agent_version_agents l JOIN agent_versions c ON c.id = l.child_agent_version_id
				WHERE l.parent_agent_version_id = $1 AND c.status = 'preview'`, draftID).Scan(&previews); err != nil {
				return fmt.Errorf("check sub-agents: %w", err)
			}
			if previews > 0 {
				return core.Errorf(core.ErrInvalid, "a published release cannot use a sub-agent release that is a preview: publish the sub-agent first")
			}
		}
		src, err := resolveSource(ctx, tx, agentID, draftID)
		if err != nil {
			return err
		}
		var number int
		if err := tx.QueryRow(ctx, `SELECT COALESCE(max(version), 0) + 1 FROM agent_versions WHERE agent_id = $1 AND NOT is_working_draft`, agentID).Scan(&number); err != nil {
			return fmt.Errorf("next release number: %w", err)
		}
		src.Version = number
		artifact, err := releases.Compile(src)
		if err != nil {
			return core.Errorf(core.ErrInvalid, "the draft cannot be released: %v", err)
		}
		var versionID string
		err = tx.QueryRow(ctx, `INSERT INTO agent_versions (agent_id, account_id, ai_model_version_id, prompt_version_id, personality_prompt_version_id,
				temperature, max_steps, max_output_tokens, interrupt_on, guardrails_config, execution_type, runtime_behavior, voice_settings, execution_strategy, capabilities,
				version, is_working_draft, status, created_by, updated_by)
			SELECT agent_id, account_id, ai_model_version_id, prompt_version_id, personality_prompt_version_id,
				temperature, max_steps, max_output_tokens, interrupt_on, guardrails_config, execution_type, runtime_behavior, voice_settings, execution_strategy, capabilities,
				$2, false, $4, $3, $3 FROM agent_versions WHERE id = $1 RETURNING id::text`, draftID, number, actor.UserID, status).Scan(&versionID)
		if err != nil {
			return mapWriteError(err, "release")
		}
		for _, q := range []string{
			`INSERT INTO agent_version_skills (agent_version_id, skill_version_id, account_id, added_by) SELECT $2, skill_version_id, account_id, $3 FROM agent_version_skills WHERE agent_version_id = $1`,
			`INSERT INTO agent_version_servers (agent_version_id, server_id, server_version_id, account_id, added_by) SELECT $2, server_id, server_version_id, account_id, $3 FROM agent_version_servers WHERE agent_version_id = $1`,
			`INSERT INTO agent_version_tools (agent_version_id, server_version_id, tool_id, account_id, added_by) SELECT $2, server_version_id, tool_id, account_id, $3 FROM agent_version_tools WHERE agent_version_id = $1`,
			`INSERT INTO agent_version_agents (parent_agent_version_id, child_agent_version_id, account_id, added_by) SELECT $2, child_agent_version_id, account_id, $3 FROM agent_version_agents WHERE parent_agent_version_id = $1`,
		} {
			if _, err := tx.Exec(ctx, q, draftID, versionID, actor.UserID); err != nil {
				return mapWriteError(err, "release links")
			}
		}
		var releaseID string
		if err := tx.QueryRow(ctx, `INSERT INTO agent_releases (account_id, agent_id, agent_version_id, version, digest, schema_version, artifact, published_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id::text`,
			actor.AccountID, agentID, versionID, number, artifact.Digest, artifact.SchemaVersion, string(artifact.Bytes), actor.UserID).Scan(&releaseID); err != nil {
			return mapWriteError(err, "release")
		}
		if _, err := tx.Exec(ctx, `UPDATE agent_versions SET released_revision = draft_revision WHERE id = $1`, draftID); err != nil {
			return fmt.Errorf("mark draft released: %w", err)
		}
		if preview { // a test build is never the agent's current release
			_, err = tx.Exec(ctx, `UPDATE agents SET version = version + 1, updated_at = now(), updated_by = $2 WHERE id = $1`, agentID, actor.UserID)
		} else {
			_, err = tx.Exec(ctx, `UPDATE agents SET current_version_id = $2, version = version + 1, updated_at = now(), updated_by = $3 WHERE id = $1`, agentID, versionID, actor.UserID)
		}
		if err != nil {
			return mapWriteError(err, "agent")
		}
		if out, err = loadReleaseByID(ctx, tx, versionID); err != nil {
			return err
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "agent.version.created", map[string]any{
			"agentId": agentID, "versionId": versionID, "releaseId": releaseID, "number": number, "digest": artifact.Digest, "preview": preview,
		}); err != nil {
			return err
		}
		action := "agent.version.create"
		if preview {
			action = "agent.version.preview"
		}
		return core.Audit(ctx, tx, actor, action, "agent", agentID, map[string]any{"number": number, "digest": artifact.Digest})
	})
	return out, err
}

// ReleasesResult is one page of the releases of an agent, the token of the next one (empty at the end) and how
// many releases the agent has.
type ReleasesResult struct {
	Releases      []Release
	NextPageToken string
	Total         int
}

// ListReleases lists a page of the releases, the oldest first unless the query orders otherwise.
func (s *Service) ListReleases(ctx context.Context, actor core.Actor, agentID string, query page.Query[Release]) (ReleasesResult, error) {
	var out ReleasesResult
	err := core.InTx(ctx, s.pool, actor, core.PermAgentsRead, func(ctx context.Context, tx pgx.Tx) error {
		out = ReleasesResult{}
		if _, err := loadAgent(ctx, tx, agentID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM agent_versions WHERE agent_id = $1 AND NOT is_working_draft`, agentID).Scan(&out.Total); err != nil {
			return fmt.Errorf("count releases: %w", err)
		}
		after, args := query.After(2)
		rows, err := tx.Query(ctx, releaseSelect+` WHERE v.agent_id = $1 AND NOT v.is_working_draft AND `+after+` ORDER BY `+query.OrderBy()+fmt.Sprintf(` LIMIT %d`, query.Fetch()),
			append([]any{agentID}, args...)...)
		if err != nil {
			return fmt.Errorf("list releases: %w", err)
		}
		defer rows.Close()
		var read []Release
		for rows.Next() {
			v, err := scanRelease(rows)
			if err != nil {
				return err
			}
			read = append(read, v)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		out.Releases, out.NextPageToken = query.Next(read)
		return nil
	})
	return out, err
}

// GetRelease returns the release of number n, with its artifact.
func (s *Service) GetRelease(ctx context.Context, actor core.Actor, agentID string, number int) (Release, error) {
	var rel Release
	err := core.InTx(ctx, s.pool, actor, core.PermAgentsRead, func(ctx context.Context, tx pgx.Tx) error {
		row := tx.QueryRow(ctx, releaseSelect+` WHERE v.agent_id = $1 AND v.version = $2 AND NOT v.is_working_draft`, agentID, number)
		v, err := scanRelease(row)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.Errorf(core.ErrNotFound, "release %d does not exist", number)
		}
		if err != nil {
			return err
		}
		rel = v
		return tx.QueryRow(ctx, `SELECT artifact FROM agent_releases WHERE id = $1`, v.RowID).Scan(&rel.Artifact)
	})
	return rel, err
}

const releaseSelect = `SELECT v.id::text, v.agent_id::text, v.version, v.status, r.id::text, r.digest, r.schema_version, r.published_at
	FROM agent_versions v JOIN agent_releases r ON r.agent_version_id = v.id`

type rowScanner interface{ Scan(dest ...any) error }

func scanRelease(row rowScanner) (Release, error) {
	var v Release
	err := row.Scan(&v.ID, &v.AgentID, &v.Number, &v.Status, &v.RowID, &v.Digest, &v.SchemaVersion, &v.PublishedAt)
	return v, err
}

func loadReleaseByID(ctx context.Context, tx pgx.Tx, id string) (Release, error) {
	v, err := scanRelease(tx.QueryRow(ctx, releaseSelect+` WHERE v.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Release{}, core.Errorf(core.ErrNotFound, "release does not exist")
	}
	return v, err
}

// agentColumns are the columns of an agent row, in the order scanAgent reads them.
const agentColumns = `id::text, name, COALESCE(description, ''), COALESCE(category, ''), scope, COALESCE(owner_user_id::text, ''),
	visibility, COALESCE(current_version_id::text, ''), version, created_at, updated_at`

func scanAgent(row rowScanner) (Agent, error) {
	var a Agent
	err := row.Scan(&a.ID, &a.Name, &a.Description, &a.Category, &a.Scope, &a.OwnerUserID, &a.Visibility, &a.CurrentReleaseID, &a.Version, &a.CreatedAt, &a.UpdatedAt)
	return a, err
}

func loadAgent(ctx context.Context, tx pgx.Tx, id string) (Agent, error) {
	if !core.IsUUID(id) {
		return Agent{}, core.Errorf(core.ErrNotFound, "agent does not exist")
	}
	a, err := scanAgent(tx.QueryRow(ctx, `SELECT `+agentColumns+` FROM agents WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Agent{}, core.Errorf(core.ErrNotFound, "agent does not exist")
	}
	if err != nil {
		return Agent{}, fmt.Errorf("load agent: %w", err)
	}
	return a, nil
}

func lockDraft(ctx context.Context, tx pgx.Tx, agentID string) (id string, revision int64, err error) {
	if !core.IsUUID(agentID) {
		return "", 0, core.Errorf(core.ErrNotFound, "agent does not exist")
	}
	err = tx.QueryRow(ctx, `SELECT id::text, draft_revision FROM agent_versions WHERE agent_id = $1 AND is_working_draft FOR UPDATE`, agentID).Scan(&id, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", 0, core.Errorf(core.ErrNotFound, "agent does not exist")
	}
	if err != nil {
		return "", 0, fmt.Errorf("lock draft: %w", err)
	}
	return id, revision, nil
}

func insertDraft(ctx context.Context, tx pgx.Tx, actor core.Actor, agentID string, spec Spec, id *string) error {
	interrupt, runtime, guard := jsonOr(spec.InterruptOn), jsonOr(spec.RuntimeBehavior), guardrails(spec)
	var voice any
	if spec.VoiceSettings != nil {
		voice = jsonOr(spec.VoiceSettings)
	}
	err := tx.QueryRow(ctx, `INSERT INTO agent_versions (agent_id, account_id, ai_model_version_id, prompt_version_id, personality_prompt_version_id,
			temperature, max_steps, max_output_tokens, interrupt_on, guardrails_config, execution_type, runtime_behavior, voice_settings,
			execution_strategy, capabilities, version, is_working_draft, status, created_by, updated_by)
		VALUES ($1, $2, $3, NULLIF($4, '')::uuid, NULLIF($5, '')::uuid, $6, $7, $8, $9, $10, COALESCE(NULLIF($11, ''), 'standard'), $12, $13, $14, $16, 0, true, 'draft', $15, $15)
		RETURNING id::text`,
		agentID, actor.AccountID, spec.ModelVersionID, spec.PromptVersionID, spec.PersonalityVersionID,
		spec.Temperature, spec.MaxSteps, spec.MaxOutputTokens, interrupt, guard, spec.ExecutionType, runtime, voice, nullIfEmpty(spec.Strategy), actor.UserID, capabilitiesColumn(spec)).Scan(id)
	if err != nil {
		return mapWriteError(err, "draft")
	}
	return nil
}

func updateDraftRow(ctx context.Context, tx pgx.Tx, actor core.Actor, draftID string, spec Spec) error {
	var voice any
	if spec.VoiceSettings != nil {
		voice = jsonOr(spec.VoiceSettings)
	}
	_, err := tx.Exec(ctx, `UPDATE agent_versions SET ai_model_version_id = $2, prompt_version_id = NULLIF($3, '')::uuid,
			personality_prompt_version_id = NULLIF($4, '')::uuid, temperature = $5, max_steps = $6, max_output_tokens = $7,
			interrupt_on = $8, guardrails_config = $9, execution_type = COALESCE(NULLIF($10, ''), 'standard'),
			runtime_behavior = $11, voice_settings = $12, execution_strategy = $13, updated_at = now(), updated_by = $14, capabilities = $15 WHERE id = $1`,
		draftID, spec.ModelVersionID, spec.PromptVersionID, spec.PersonalityVersionID, spec.Temperature, spec.MaxSteps, spec.MaxOutputTokens,
		jsonOr(spec.InterruptOn), guardrails(spec), spec.ExecutionType, jsonOr(spec.RuntimeBehavior), voice, nullIfEmpty(spec.Strategy), actor.UserID, capabilitiesColumn(spec))
	if err != nil {
		return mapWriteError(err, "draft")
	}
	return nil
}

func guardrails(spec Spec) []byte {
	in, out := spec.GuardrailsInput, spec.GuardrailsOutput
	if in == nil {
		in = []any{}
	}
	if out == nil {
		out = []any{}
	}
	b, _ := json.Marshal(map[string]any{"input": in, "output": out})
	return b
}

func jsonOr(m map[string]any) []byte {
	if m == nil {
		return []byte("{}")
	}
	b, err := json.Marshal(m)
	if err != nil {
		return []byte("{}")
	}
	return b
}

// capabilitiesColumn is the column value of the capabilities: NULL when there is none.
func capabilitiesColumn(spec Spec) any {
	if len(spec.Capabilities) == 0 {
		return nil
	}
	b, _ := json.Marshal(spec.Capabilities) // strings and maps of strings always encode
	return b
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// replaceLinks makes the draft's link tables match next, touching only the rows that differ.
func replaceLinks(ctx context.Context, tx pgx.Tx, actor core.Actor, draftID string, prev, next Spec) error {
	type link struct {
		table, parent, child string
		from, to             []string
	}
	for _, l := range []link{
		{"agent_version_skills", "agent_version_id", "skill_version_id", prev.SkillVersionIDs, next.SkillVersionIDs},
		{"agent_version_agents", "parent_agent_version_id", "child_agent_version_id", prev.SubAgentReleaseIDs, next.SubAgentReleaseIDs},
	} {
		remove, add := diff(l.from, l.to)
		for _, id := range remove {
			if _, err := tx.Exec(ctx, fmt.Sprintf(`DELETE FROM %s WHERE %s = $1 AND %s = $2`, l.table, l.parent, l.child), draftID, id); err != nil {
				return mapWriteError(err, "link")
			}
		}
		for _, id := range add {
			if _, err := tx.Exec(ctx, fmt.Sprintf(`INSERT INTO %s (%s, %s, account_id, added_by) VALUES ($1, $2, $3, $4)`, l.table, l.parent, l.child),
				draftID, id, actor.AccountID, actor.UserID); err != nil {
				return mapWriteError(err, "link")
			}
		}
	}
	return nil
}

func diff(from, to []string) (remove, add []string) {
	in := slices.Contains[[]string]
	for _, f := range from {
		if !in(to, f) {
			remove = append(remove, f)
		}
	}
	seen := map[string]bool{}
	for _, t := range to {
		if !in(from, t) && !seen[t] {
			add = append(add, t)
			seen[t] = true
		}
	}
	return remove, add
}

func loadDraft(ctx context.Context, tx pgx.Tx, agentID string) (Draft, error) {
	if !core.IsUUID(agentID) {
		return Draft{}, core.Errorf(core.ErrNotFound, "agent does not exist")
	}
	d := Draft{AgentID: agentID}
	var released int64
	var interrupt, runtime, guard, voice, capabilities []byte
	var id string
	err := tx.QueryRow(ctx, `SELECT id::text, draft_revision, released_revision, ai_model_version_id::text, COALESCE(prompt_version_id::text, ''),
			COALESCE(personality_prompt_version_id::text, ''), temperature::float8, max_steps, max_output_tokens, interrupt_on, guardrails_config,
			execution_type, COALESCE(execution_strategy, ''), runtime_behavior, voice_settings, capabilities
		FROM agent_versions WHERE agent_id = $1 AND is_working_draft`, agentID).Scan(&id, &d.Revision, &released, &d.Spec.ModelVersionID,
		&d.Spec.PromptVersionID, &d.Spec.PersonalityVersionID, &d.Spec.Temperature, &d.Spec.MaxSteps, &d.Spec.MaxOutputTokens,
		&interrupt, &guard, &d.Spec.ExecutionType, &d.Spec.Strategy, &runtime, &voice, &capabilities)
	if errors.Is(err, pgx.ErrNoRows) {
		return Draft{}, core.Errorf(core.ErrNotFound, "agent does not exist")
	}
	if err != nil {
		return Draft{}, fmt.Errorf("load draft: %w", err)
	}
	var hasVersion bool
	if err := tx.QueryRow(ctx, `SELECT current_version_id IS NOT NULL FROM agents WHERE id = $1`, agentID).Scan(&hasVersion); err != nil {
		return Draft{}, fmt.Errorf("load agent state: %w", err)
	}
	d.ChangedSinceVersion = !hasVersion || d.Revision > released
	_ = json.Unmarshal(interrupt, &d.Spec.InterruptOn)
	_ = json.Unmarshal(runtime, &d.Spec.RuntimeBehavior)
	if voice != nil {
		_ = json.Unmarshal(voice, &d.Spec.VoiceSettings)
	}
	if capabilities != nil {
		if err := json.Unmarshal(capabilities, &d.Spec.Capabilities); err != nil {
			return Draft{}, fmt.Errorf("decode the capabilities of the draft: %w", err)
		}
	}
	var g struct{ Input, Output []any }
	_ = json.Unmarshal(guard, &g)
	d.Spec.GuardrailsInput, d.Spec.GuardrailsOutput = g.Input, g.Output
	if len(d.Spec.InterruptOn) == 0 {
		d.Spec.InterruptOn = nil
	}
	if len(d.Spec.RuntimeBehavior) == 0 {
		d.Spec.RuntimeBehavior = nil
	}
	if len(d.Spec.GuardrailsInput) == 0 {
		d.Spec.GuardrailsInput = nil
	}
	if len(d.Spec.GuardrailsOutput) == 0 {
		d.Spec.GuardrailsOutput = nil
	}
	if d.Spec.ExecutionType == "standard" {
		d.Spec.ExecutionType = ""
	}
	for _, q := range []struct {
		query string
		into  *[]string
	}{
		{`SELECT skill_version_id::text FROM agent_version_skills WHERE agent_version_id = $1 ORDER BY 1`, &d.Spec.SkillVersionIDs},
		{`SELECT child_agent_version_id::text FROM agent_version_agents WHERE parent_agent_version_id = $1 ORDER BY 1`, &d.Spec.SubAgentReleaseIDs},
	} {
		rows, err := tx.Query(ctx, q.query, id)
		if err != nil {
			return Draft{}, fmt.Errorf("load draft links: %w", err)
		}
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				rows.Close()
				return Draft{}, err
			}
			*q.into = append(*q.into, v)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return Draft{}, err
		}
	}
	if d.Spec.Servers, err = loadServerPins(ctx, tx, id); err != nil {
		return Draft{}, err
	}
	return d, nil
}

// sameSpec compares two specs after normalizing what the database normalizes.
func sameSpec(a, b Spec) bool {
	norm := func(s Spec) []byte {
		if s.ExecutionType == "standard" {
			s.ExecutionType = ""
		}
		if len(s.InterruptOn) == 0 {
			s.InterruptOn = nil
		}
		if len(s.RuntimeBehavior) == 0 {
			s.RuntimeBehavior = nil
		}
		if len(s.GuardrailsInput) == 0 {
			s.GuardrailsInput = nil
		}
		if len(s.GuardrailsOutput) == 0 {
			s.GuardrailsOutput = nil
		}
		s.SkillVersionIDs = append([]string(nil), s.SkillVersionIDs...)
		servers := make([]ServerPin, len(s.Servers))
		for i, p := range s.Servers {
			if len(p.Tools) == 0 {
				p.Tools = nil
			}
			servers[i] = p
		}
		s.Servers = servers
		s.Capabilities = normalCapabilities(s.Capabilities)
		s.SubAgentReleaseIDs = append([]string(nil), s.SubAgentReleaseIDs...)
		sort.Strings(s.SkillVersionIDs)
		sort.Strings(s.SubAgentReleaseIDs)
		out, _ := json.Marshal(s)
		return out
	}
	return bytes.Equal(norm(a), norm(b))
}

// readAgentInfo reads what a release states about the agent itself.
func readAgentInfo(ctx context.Context, tx pgx.Tx, agentID string) (releases.AgentInfo, error) {
	info := releases.AgentInfo{ID: agentID}
	if err := tx.QueryRow(ctx, `SELECT name, visibility, COALESCE(description, '') FROM agents WHERE id = $1`, agentID).
		Scan(&info.Name, &info.Visibility, &info.Description); err != nil {
		return info, fmt.Errorf("read agent: %w", err)
	}
	return info, nil
}

// resolveSource reads everything the release is made of, as the caller sees it.
func resolveSource(ctx context.Context, tx pgx.Tx, agentID, draftID string) (releases.Source, error) {
	var src releases.Source
	info, err := readAgentInfo(ctx, tx, agentID)
	if err != nil {
		return src, err
	}
	src.Agent = info
	var interrupt, runtime, guard, voice, params, authConfig, capabilities []byte
	var promptID, personalityID string
	var contextWindow, maxOutput *int32
	err = tx.QueryRow(ctx, `SELECT d.ai_model_version_id::text, COALESCE(d.prompt_version_id::text, ''), COALESCE(d.personality_prompt_version_id::text, ''),
			d.temperature::float8, d.max_steps, d.max_output_tokens, d.interrupt_on, d.guardrails_config, d.execution_type, d.runtime_behavior, d.voice_settings,
			COALESCE(d.execution_strategy, ''), d.capabilities,
			m.provider, m.provider_model_id, m.parameters, COALESCE(m.secret_ref, ''), m.auth_strategy, m.auth_config, m.context_window, m.max_output_tokens, m.capabilities
		FROM agent_versions d JOIN ai_model_versions m ON m.id = d.ai_model_version_id WHERE d.id = $1`, draftID).Scan(
		&src.Model.VersionID, &promptID, &personalityID, &src.Spec.Temperature, &src.Spec.MaxSteps, &src.Spec.MaxOutputTokens,
		&interrupt, &guard, &src.Spec.ExecutionType, &runtime, &voice, &src.Spec.Strategy, &capabilities, &src.Model.Provider, &src.Model.Model, &params, &src.Model.SecretRef,
		&src.Model.AuthStrategy, &authConfig, &contextWindow, &maxOutput, &src.Model.Capabilities)
	if err != nil {
		return src, fmt.Errorf("read draft: %w", err)
	}
	_ = json.Unmarshal(params, &src.Model.Parameters)
	_ = json.Unmarshal(authConfig, &src.Model.AuthConfig)
	if contextWindow != nil {
		v := int(*contextWindow)
		src.Model.ContextWindow = &v
	}
	if maxOutput != nil {
		v := int(*maxOutput)
		src.Model.MaxOutputTokens = &v
	}
	_ = json.Unmarshal(interrupt, &src.Spec.InterruptOn)
	_ = json.Unmarshal(runtime, &src.Spec.RuntimeBehavior)
	if voice != nil {
		_ = json.Unmarshal(voice, &src.Spec.VoiceSettings)
	}
	var g struct{ Input, Output []any }
	_ = json.Unmarshal(guard, &g)
	src.Spec.GuardrailsInput, src.Spec.GuardrailsOut = g.Input, g.Output

	for _, p := range []struct {
		id   string
		into **releases.PromptRef
	}{{promptID, &src.Prompt}, {personalityID, &src.Personality}} {
		if p.id == "" {
			continue
		}
		ref, err := readPrompt(ctx, tx, p.id)
		if err != nil {
			return src, err
		}
		*p.into = ref
	}
	skills, err := readSkills(ctx, tx, draftID)
	if err != nil {
		return src, err
	}
	src.Skills = skills
	tools, err := readTools(ctx, tx, draftID)
	if err != nil {
		return src, err
	}
	src.Tools = tools
	if capabilities != nil {
		var pinned []CapabilityPin
		if err := json.Unmarshal(capabilities, &pinned); err != nil {
			return src, fmt.Errorf("decode the capabilities of the draft: %w", err)
		}
		servers, err := loadServerPins(ctx, tx, draftID)
		if err != nil {
			return src, err
		}
		// Checked again: the contracts are those of this build, not of the one that saved the draft.
		if src.Capabilities, err = resolveCapabilities(ctx, tx, pinned, servers); err != nil {
			return src, err
		}
	}
	rows, err := tx.Query(ctx, `SELECT cv.id::text, cv.agent_id::text, a.name, r.digest FROM agent_version_agents l
		JOIN agent_versions cv ON cv.id = l.child_agent_version_id JOIN agents a ON a.id = cv.agent_id
		JOIN agent_releases r ON r.agent_version_id = cv.id WHERE l.parent_agent_version_id = $1`, draftID)
	if err != nil {
		return src, fmt.Errorf("read sub-agents: %w", err)
	}
	for rows.Next() {
		var ref releases.SubAgentRef
		if err := rows.Scan(&ref.VersionID, &ref.AgentID, &ref.AgentName, &ref.ReleaseDigest); err != nil {
			rows.Close()
			return src, err
		}
		src.SubAgents = append(src.SubAgents, ref)
	}
	rows.Close()
	return src, rows.Err()
}

// readPrompt reads a pinned prompt version with what it states beyond its text: its type, arguments, messages and the
// output contract.
func readPrompt(ctx context.Context, tx pgx.Tx, versionID string) (*releases.PromptRef, error) {
	ref := &releases.PromptRef{VersionID: versionID}
	var (
		args, messages, schema, examples []byte
		mode                             string
		enum                             []string
		strict                           bool
	)
	if err := tx.QueryRow(ctx, `
		SELECT v.content, p.prompt_type, v.args, v.messages, v.output_mode, v.output_schema, v.output_enum_values, v.output_examples, v.output_strict
		FROM prompt_versions v JOIN prompts p ON p.id = v.prompt_id AND p.account_id = v.account_id WHERE v.id = $1`, versionID).Scan(
		&ref.Content, &ref.Type, &args, &messages, &mode, &schema, &enum, &examples, &strict); err != nil {
		return nil, fmt.Errorf("read prompt version: %w", err)
	}
	if err := json.Unmarshal(args, &ref.Args); err != nil {
		return nil, fmt.Errorf("decode prompt arguments: %w", err)
	}
	if messages != nil {
		if err := json.Unmarshal(messages, &ref.Messages); err != nil {
			return nil, fmt.Errorf("decode prompt messages: %w", err)
		}
	}
	if mode != "" && mode != "text" {
		out := &releases.OutputContract{Mode: mode, EnumValues: enum, Strict: strict}
		if schema != nil {
			if err := json.Unmarshal(schema, &out.Schema); err != nil {
				return nil, fmt.Errorf("decode prompt output schema: %w", err)
			}
		}
		if err := json.Unmarshal(examples, &out.Examples); err != nil {
			return nil, fmt.Errorf("decode prompt output examples: %w", err)
		}
		ref.Output = out
	}
	return ref, nil
}

// readSkills reads the pinned skill versions with their typed fields and the tools each allows. The name and the
// description of the skill, as they are when the release is made, go into the metadata under the reserved keys `name`
// and `description`; they replace keys of that name in the stored metadata, and `description` is left out when the
// skill has none.
func readSkills(ctx context.Context, tx pgx.Tx, agentVersionID string) ([]releases.SkillRef, error) {
	rows, err := tx.Query(ctx, `SELECT sv.id::text, sv.content, sv.metadata, sv.modality, sv.channels, sv.examples, sv.features,
			s.name, s.description
		FROM agent_version_skills l JOIN skill_versions sv ON sv.id = l.skill_version_id
		JOIN skills s ON s.id = sv.skill_id AND s.account_id = sv.account_id
		WHERE l.agent_version_id = $1`, agentVersionID)
	if err != nil {
		return nil, fmt.Errorf("read skills: %w", err)
	}
	var out []releases.SkillRef
	for rows.Next() {
		var ref releases.SkillRef
		var meta, features []byte
		var name string
		var description *string
		if err := rows.Scan(&ref.VersionID, &ref.Content, &meta, &ref.Modality, &ref.Channels, &ref.Examples, &features,
			&name, &description); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan skill: %w", err)
		}
		_ = json.Unmarshal(meta, &ref.Metadata)
		if ref.Metadata == nil { // stored metadata that is JSON null
			ref.Metadata = map[string]any{}
		}
		ref.Metadata["name"] = name
		delete(ref.Metadata, "description")
		if description != nil && *description != "" {
			ref.Metadata["description"] = *description
		}
		_ = json.Unmarshal(features, &ref.Features)
		out = append(out, ref)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate skills: %w", err)
	}
	for i := range out {
		tools, err := tx.Query(ctx, `SELECT t.id::text, t.name, s.name FROM skill_version_tools l
			JOIN mcp_tools t ON t.id = l.tool_id AND t.account_id = l.account_id JOIN mcp_servers s ON s.id = t.server_id AND s.account_id = t.account_id
			WHERE l.skill_version_id = $1 ORDER BY t.id`, out[i].VersionID)
		if err != nil {
			return nil, fmt.Errorf("read the tools a skill allows: %w", err)
		}
		for tools.Next() {
			var tool releases.SkillToolRef
			if err := tools.Scan(&tool.ToolID, &tool.Name, &tool.Server); err != nil {
				tools.Close()
				return nil, fmt.Errorf("scan an allowed tool: %w", err)
			}
			out[i].Tools = append(out[i].Tools, tool)
		}
		tools.Close()
		if err := tools.Err(); err != nil {
			return nil, fmt.Errorf("iterate the tools a skill allows: %w", err)
		}
	}
	return out, nil
}

// readTools reads the tools an agent version uses, each as the version it has in the catalog of the pinned server version,
// with the contract of that server version. Where the server is reached is not here: it is a binding per environment,
// and a deployment pins it. A release is built once and keeps what it read.
func readTools(ctx context.Context, tx pgx.Tx, agentVersionID string) ([]releases.ToolRef, error) {
	rows, err := tx.Query(ctx, `SELECT tv.id::text, tv.definition, s.id::text, sv.id::text, s.name, sv.transport_type, sv.auth_type, sv.auth_config,
			sv.forward_user_token
		FROM agent_version_tools l
		JOIN mcp_server_version_tools c ON c.server_version_id = l.server_version_id AND c.tool_id = l.tool_id AND c.account_id = l.account_id
		JOIN mcp_tool_versions tv ON tv.id = c.tool_version_id AND tv.account_id = c.account_id
		JOIN mcp_server_versions sv ON sv.id = l.server_version_id AND sv.account_id = l.account_id
		JOIN mcp_servers s ON s.id = sv.server_id AND s.account_id = sv.account_id
		WHERE l.agent_version_id = $1 ORDER BY s.name, tv.id`, agentVersionID)
	if err != nil {
		return nil, fmt.Errorf("read tools: %w", err)
	}
	defer rows.Close()
	var out []releases.ToolRef
	for rows.Next() {
		var (
			ref                                            releases.ToolRef
			def, authConfig                                []byte
			serverID, versionID, name, transport, authType string
			forward                                        bool
		)
		if err := rows.Scan(&ref.VersionID, &def, &serverID, &versionID, &name, &transport, &authType, &authConfig, &forward); err != nil {
			return nil, fmt.Errorf("scan tool: %w", err)
		}
		_ = json.Unmarshal(def, &ref.Definition)
		server := &releases.ServerRef{ID: serverID, VersionID: versionID, Name: name, Transport: transport, AuthType: authType, ForwardUserToken: forward}
		_ = json.Unmarshal(authConfig, &server.AuthConfig)
		ref.Server = server
		out = append(out, ref)
	}
	return out, rows.Err()
}

// mapWriteError turns a constraint violation into the error vocabulary.
func mapWriteError(err error, what string) error {
	switch core.PgCode(err) {
	case "23505":
		return core.Errorf(core.ErrConflict, "%s already exists", what)
	case "23503", "23001":
		return core.Errorf(core.ErrInvalid, "%s refers to something that does not exist in this account", what)
	case "23514", "22P02", "22023":
		return core.Errorf(core.ErrInvalid, "%s is not valid: %v", what, err)
	case "55000":
		return core.Errorf(core.ErrInvalid, "%s is not allowed: %v", what, err)
	}
	return fmt.Errorf("write %s: %w", what, err)
}
