// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"go.yaml.in/yaml/v3"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/robotelos/robotelos/api/permissions"
	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"

	"github.com/spf13/cobra"
)

// Desired state has one way in and one way out (ADR 0018). `robotelos apply -f FILE` creates or
// updates a resource, `robotelos get KIND [NAME]` reads one, and `approve`, `reject` and `cancel`
// record the decisions that cannot be an edit of a spec because another person makes them.

// ---- apply ---------------------------------------------------------------------------------------------

// applyResult is what applying one resource reports: a line for people and the response for JSON.
type applyResult struct {
	line    string
	message proto.Message
	// more are further messages of the same resource, printed after message by -o json.
	more []proto.Message
}

type applier func(ctx context.Context, c platformClients, account string) (applyResult, error)

// applyBuilders reads and checks one document of a kind without any I/O.
var applyBuilders = map[string]func(path string, raw []byte) (applier, error){
	"Agent":        buildApplyAgent,
	"AgentRelease": buildApplyAgentRelease,
	"AgentRollout": buildApplyAgentRollout,
	"Evaluation":   buildApplyEvaluation,
	"McpServer":    buildApplyMcpServer,
	"Environment":  buildApplyEnvironment,
	"Model":        buildApplyModel,
	"Persona":      buildApplyPersona,
	"Prompt":       buildApplyPrompt,
	"Skill":        buildApplySkill,
}

// applyKinds lists the kinds `robotelos apply` knows.
func applyKinds() []string {
	kinds := make([]string, 0, len(applyBuilders))
	for k := range applyBuilders {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	return kinds
}

func buildApply(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var account, file string
	output := commandOutput(cmd, "apply -f FILE [--account ID] [-o text|json]", 0)
	{
		f := cmd.Flags()
		f.StringVar(&account, "account", "", accountUsage)
		f.StringVarP(&file, "f", "f", "", "a file of one or more resources (apiVersion robotelos.io/v1), separated by ---; - reads standard input")
	}
	return func(_ []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if file == "" {
			return nil, errors.New("usage: robotelos apply -f FILE [--account ID] [-o text|json]")
		}
		name, raw, err := readApplyInput(cmd, file)
		if err != nil {
			return nil, err
		}
		docs, err := splitDocuments(name, raw)
		if err != nil {
			return nil, err
		}
		var appliers []applier
		for _, d := range docs {
			build, ok := applyBuilders[d.kind]
			if !ok {
				return nil, fmt.Errorf("%s: unknown kind %q; apply knows %s", d.label, d.kind, strings.Join(applyKinds(), ", "))
			}
			a, err := build(d.label, d.raw)
			if err != nil {
				return nil, err
			}
			appliers = append(appliers, a)
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			acct, err := accountOf(ctx, c, account)
			if err != nil {
				return err
			}
			// Each resource is applied in file order and reported as soon as it is applied, so when a later
			// one fails the user still sees what was done. Nothing is rolled back: applying is idempotent,
			// and running the fixed file again completes the rest.
			var messages []proto.Message
			for i, a := range appliers {
				r, err := a(ctx, c, acct)
				if err != nil {
					if format == "json" {
						_ = emitList(stdout, format, messages, nil)
					}
					return fmt.Errorf("%s (%s %d of %d): %w", docs[i].label, docs[i].kind, i+1, len(appliers), err)
				}
				messages = append(messages, r.message)
				messages = append(messages, r.more...)
				if format != "json" {
					if _, err := fmt.Fprintln(stdout, r.line); err != nil {
						return err
					}
				}
			}
			if format == "json" {
				return emitList(stdout, format, messages, nil)
			}
			return nil
		}, nil
	}
}

// readApplyInput reads the file of `apply -f`. A dash reads standard input of the command, so that
// `robotelos get KIND NAME -o yaml | robotelos apply -f -` works. It returns the name to show in messages.
func readApplyInput(cmd *cobra.Command, file string) (string, []byte, error) {
	if file == "-" {
		raw, err := io.ReadAll(cmd.InOrStdin())
		if err != nil {
			return "", nil, fmt.Errorf("read standard input: %w", err)
		}
		return "standard input", raw, nil
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return "", nil, fmt.Errorf("read %s: %w", file, err)
	}
	return file, raw, nil
}

type document struct {
	kind  string
	label string // the file and the document's position, for error messages
	raw   []byte
}

// apiVersion is the only version of a resource file that apply reads.
const apiVersion = "robotelos.io/v1"

// splitDocuments reads every YAML document of a file, checks its apiVersion and names its kind.
func splitDocuments(path string, raw []byte) ([]document, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var docs []document
	for i := 1; ; i++ {
		var node yaml.Node
		err := dec.Decode(&node)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		label := path
		if i > 1 {
			label = fmt.Sprintf("%s (document %d)", path, i)
		}
		var head struct {
			APIVersion string `yaml:"apiVersion"`
			Kind       string `yaml:"kind"`
		}
		if err := node.Decode(&head); err != nil {
			return nil, fmt.Errorf("parse %s: %w", label, err)
		}
		if head.Kind == "" {
			return nil, fmt.Errorf("%s: kind is required", label)
		}
		if head.APIVersion != apiVersion {
			return nil, fmt.Errorf("%s: apiVersion must be %s, got %q", label, apiVersion, head.APIVersion)
		}
		out, err := yaml.Marshal(&node)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", label, err)
		}
		docs = append(docs, document{kind: head.Kind, label: label, raw: out})
	}
	if len(docs) == 0 {
		return nil, fmt.Errorf("%s has no resources", path)
	}
	return docs, nil
}

func decodeStrict(label string, raw []byte, into any) error {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("parse %s: %w", label, err)
	}
	return nil
}

// resourceMeta is the metadata block shared by the resources; each kind uses the fields it needs.
type resourceMeta struct {
	Name        string `yaml:"name"`
	Agent       string `yaml:"agent"`
	Environment string `yaml:"environment"`
	// Generation, when set, is the generation the change is based on. Without it, apply overwrites
	// whatever is current.
	Generation *int64 `yaml:"generation"`
}

func positive(label, field string, n int) error {
	if n <= 0 {
		return fmt.Errorf("%s: %s must be a positive number, got %d", label, field, n)
	}
	return nil
}

func isNotFound(err error) bool { return status.Code(err) == codes.NotFound }

// ---- Agent ---------------------------------------------------------------------------------------------

func buildApplyAgent(label string, raw []byte) (applier, error) {
	af, spec, err := parseAgent(label, raw)
	if err != nil {
		return nil, err
	}
	if s := af.Metadata.Scope; s != "" && s != "team" && s != "personal" {
		return nil, fmt.Errorf("%s: metadata.scope must be team or personal, got %q", label, s)
	}
	parsed := spec
	return func(ctx context.Context, c platformClients, acct string) (applyResult, error) {
		var agentID, outcome string
		var draft *controlplanev1.AgentDraft
		// The parsed spec keeps the names, so the applier gives the same result when it runs again.
		spec := proto.Clone(parsed).(*controlplanev1.AgentSpec)
		notes, err := resolveAgentNames(ctx, c, acct, spec)
		if err != nil {
			return applyResult{}, err
		}
		if err := resolveServerPins(ctx, c, acct, spec); err != nil {
			return applyResult{}, err
		}
		existing, err := agentOf(ctx, c, acct, af.Metadata.Name)
		switch {
		case err == nil:
			agentID = existing
			// The scope is set when the agent is created and no update changes it: a file that states another one is
			// refused before the first write.
			if scope := af.Metadata.Scope; scope != "" {
				held, err := c.Agents.GetAgent(ctx, &controlplanev1.GetAgentRequest{AccountId: acct, AgentId: agentID})
				if err != nil {
					return applyResult{}, err
				}
				if held.GetScope() != scope {
					return applyResult{}, otherScope(af.Metadata.Name, held.GetScope(), scope)
				}
			}
			current, err := c.Agents.GetAgentDraft(ctx, &controlplanev1.GetAgentDraftRequest{AccountId: acct, AgentId: agentID})
			if err != nil {
				return applyResult{}, err
			}
			// An update replaces the whole spec: keep what the draft holds of the guardrails, which the file has no key for,
			// and the strategy when the file names none. A state_machine agent takes no strategy.
			if stored := current.GetSpec(); stored != nil && spec.Strategy == nil && spec.GetExecutionType() != "state_machine" {
				spec.Strategy = stored.Strategy
			}
			spec.GuardrailsInput, spec.GuardrailsOutput = current.GetSpec().GetGuardrailsInput(), current.GetSpec().GetGuardrailsOutput()
			draft, err = c.Agents.UpdateAgentDraft(ctx, &controlplanev1.UpdateAgentDraftRequest{AccountId: acct, AgentId: agentID, ExpectedRevision: current.GetRevision(), Spec: spec})
			if err != nil {
				return applyResult{}, err
			}
			outcome = "updated"
			if draft.GetRevision() == current.GetRevision() {
				outcome = "unchanged"
			}
			// The record of the agent (description, category) is applied too, when the file states it differently.
			stored, err := c.Agents.GetAgent(ctx, &controlplanev1.GetAgentRequest{AccountId: acct, AgentId: agentID})
			if err != nil {
				return applyResult{}, err
			}
			if stored.GetDescription() != af.Metadata.Description || stored.GetCategory() != af.Metadata.Category {
				version := stored.GetVersion()
				if _, err := c.Agents.UpdateAgent(ctx, &controlplanev1.UpdateAgentRequest{
					AccountId: acct, AgentId: agentID, Name: stored.GetName(), Description: af.Metadata.Description, Category: af.Metadata.Category,
					ExpectedVersion: &version,
				}); err != nil {
					return applyResult{}, err
				}
				outcome = "updated"
			}
		case errors.Is(err, errAgentNotFound):
			created, err := c.Agents.CreateAgent(ctx, &controlplanev1.CreateAgentRequest{AccountId: acct, Name: af.Metadata.Name, Description: af.Metadata.Description, Category: af.Metadata.Category, Scope: af.Metadata.Scope, Spec: spec})
			if err != nil {
				return applyResult{}, err
			}
			agentID, draft, outcome = created.GetAgent().GetId(), created.GetDraft(), "created"
		default:
			return applyResult{}, err
		}
		return applyResult{
			line:    fmt.Sprintf("agent/%s %s (draft revision %d)", af.Metadata.Name, outcome, draft.GetRevision()) + strings.Join(notes, ""),
			message: &controlplanev1.CreateAgentResponse{Agent: &controlplanev1.Agent{Id: agentID, Name: af.Metadata.Name}, Draft: draft},
		}, nil
	}, nil
}

// otherScope refuses a file that states another scope than the agent has, and says how to get a copy with it.
func otherScope(name, held, stated string) error {
	hint := "robotelos agent duplicate <account-id> " + name
	if stated == "personal" {
		hint += " --personal"
	}
	return fmt.Errorf("agent %q is %s, the file says %s: the scope of an agent cannot change; `%s` makes a %s copy", name, held, stated, hint, stated)
}

// resolveServerPins turns the names of MCP servers in a spec into their ids: a server may be given by name or by id.
func resolveServerPins(ctx context.Context, c platformClients, acct string, spec *controlplanev1.AgentSpec) error {
	var servers []*controlplanev1.McpServer
	read := false
	var named []*string
	for _, pin := range spec.GetMcpServers() {
		named = append(named, &pin.ServerId)
	}
	for _, c := range spec.GetCapabilities() {
		named = append(named, &c.ServerId)
	}
	for _, server := range named {
		if uuidPattern.MatchString(*server) {
			continue
		}
		if !read {
			var err error
			servers, err = allPages(ctx, func(ctx context.Context, token string) (pageResult[*controlplanev1.McpServer], error) {
				page, err := c.McpServers.ListMcpServers(ctx, &controlplanev1.ListMcpServersRequest{AccountId: acct, PageSize: 100, PageToken: token})
				return pageResult[*controlplanev1.McpServer]{page.GetServers(), page.GetNextPageToken(), page.GetTotalSize()}, err
			})
			if err != nil {
				return err
			}
			read = true
		}
		found := false
		for _, s := range servers {
			if s.GetName() == *server {
				*server, found = s.GetId(), true
				break
			}
		}
		if !found {
			return fmt.Errorf("MCP server %q was not found in this account", *server)
		}
	}
	return nil
}

// ---- AgentRelease: freeze the draft ------------------------------------------------------------------

func buildApplyAgentRelease(label string, raw []byte) (applier, error) {
	var doc struct {
		APIVersion string       `yaml:"apiVersion"`
		Kind       string       `yaml:"kind"`
		Metadata   resourceMeta `yaml:"metadata"`
		Spec       struct {
			// Preview builds the draft as a test release: it runs in dev only and is never promoted.
			Preview bool `yaml:"preview"`
		} `yaml:"spec"`
	}
	if err := decodeStrict(label, raw, &doc); err != nil {
		return nil, err
	}
	if doc.Metadata.Agent == "" {
		return nil, fmt.Errorf("%s: metadata.agent is required", label)
	}
	return func(ctx context.Context, c platformClients, acct string) (applyResult, error) {
		id, err := agentOf(ctx, c, acct, doc.Metadata.Agent)
		if err != nil {
			return applyResult{}, err
		}
		before, err := agentReleasesOf(ctx, c, acct, id)
		if err != nil {
			return applyResult{}, err
		}
		draft, err := c.Agents.GetAgentDraft(ctx, &controlplanev1.GetAgentDraftRequest{AccountId: acct, AgentId: id})
		if err != nil {
			return applyResult{}, err
		}
		v, err := c.Agents.CreateAgentRelease(ctx, &controlplanev1.CreateAgentReleaseRequest{AccountId: acct, AgentId: id, ExpectedRevision: draft.GetRevision(), Preview: doc.Spec.Preview})
		if err != nil {
			return applyResult{}, err
		}
		outcome := "created"
		for _, b := range before {
			if b.GetNumber() == v.GetNumber() {
				outcome = "unchanged"
			}
		}
		kind := ""
		if v.GetStatus() == "preview" {
			kind = " (preview)"
		}
		return applyResult{line: fmt.Sprintf("agentrelease/%s version %d%s %s: %s", doc.Metadata.Agent, v.GetNumber(), kind, outcome, v.GetDigest()), message: v}, nil
	}, nil
}

// ---- AgentRollout: what an environment serves --------------------------------------------------------

func buildApplyAgentRollout(label string, raw []byte) (applier, error) {
	var doc struct {
		APIVersion string       `yaml:"apiVersion"`
		Kind       string       `yaml:"kind"`
		Metadata   resourceMeta `yaml:"metadata"`
		Spec       struct {
			Version  *int `yaml:"version"`
			Paused   bool `yaml:"paused"`
			Revoked  bool `yaml:"revoked"`
			Strategy *struct {
				Type        string `yaml:"type"`
				Match       string `yaml:"match"`
				AutoPromote bool   `yaml:"autoPromote"`
				Steps       []struct {
					Percent int    `yaml:"percent"`
					Pause   string `yaml:"pause"`
					Match   string `yaml:"match"`
				} `yaml:"steps"`
			} `yaml:"strategy"`
			// Connections name the binding version of MCP servers of the release; a server not named keeps its pin.
			Connections []struct {
				Server         string `yaml:"server"`
				BindingVersion int    `yaml:"bindingVersion"`
				Scope          string `yaml:"scope"`
			} `yaml:"connections"`
		} `yaml:"spec"`
	}
	if err := decodeStrict(label, raw, &doc); err != nil {
		return nil, err
	}
	if doc.Metadata.Agent == "" {
		return nil, fmt.Errorf("%s: metadata.agent is required", label)
	}
	if doc.Metadata.Environment == "" {
		return nil, fmt.Errorf("%s: metadata.environment is required", label)
	}
	spec := &controlplanev1.AgentRolloutSpec{Paused: doc.Spec.Paused, Revoked: doc.Spec.Revoked}
	for i, c := range doc.Spec.Connections {
		if err := positive(label, fmt.Sprintf("spec.connections[%d].bindingVersion", i), c.BindingVersion); err != nil {
			return nil, err
		}
		spec.Connections = append(spec.Connections, &controlplanev1.RolloutConnection{Server: c.Server, BindingVersion: int32(c.BindingVersion), Scope: c.Scope})
	}
	if st := doc.Spec.Strategy; st != nil {
		spec.Strategy = &controlplanev1.RolloutStrategy{Type: st.Type, Match: st.Match, AutoPromote: st.AutoPromote}
		for _, step := range st.Steps {
			spec.Strategy.Steps = append(spec.Strategy.Steps, &controlplanev1.CanaryStep{Percent: int32(step.Percent), Pause: step.Pause, Match: step.Match})
		}
	}
	// A rollout names a version always: to stop one, set revoked: true on the version it serves.
	if doc.Spec.Version == nil {
		return nil, fmt.Errorf("%s: spec.version is required", label)
	}
	if err := positive(label, "spec.version", *doc.Spec.Version); err != nil {
		return nil, err
	}
	v := int32(*doc.Spec.Version)
	spec.Version = &v
	return func(ctx context.Context, c platformClients, acct string) (applyResult, error) {
		id, err := agentOf(ctx, c, acct, doc.Metadata.Agent)
		if err != nil {
			return applyResult{}, err
		}
		var before int64
		cur, err := c.Rollouts.GetAgentRollout(ctx, &controlplanev1.GetAgentRolloutRequest{AccountId: acct, AgentId: id, Environment: doc.Metadata.Environment})
		switch {
		case err == nil:
			before = cur.GetGeneration()
		case !isNotFound(err):
			return applyResult{}, err
		}
		r, err := c.Rollouts.ApplyAgentRollout(ctx, &controlplanev1.ApplyAgentRolloutRequest{
			AccountId: acct, AgentId: id, Environment: doc.Metadata.Environment, Spec: spec, ExpectedGeneration: doc.Metadata.Generation,
		})
		if err != nil {
			return applyResult{}, err
		}
		outcome := "unchanged"
		if r.GetGeneration() != before {
			outcome = "changed"
		}
		line := fmt.Sprintf("agentrollout/%s/%s generation %d %s", doc.Metadata.Agent, doc.Metadata.Environment, r.GetGeneration(), outcome)
		if split := r.GetStatus().GetSplit(); split != nil {
			line += fmt.Sprintf(" (version %d serves %s)", r.GetStatus().GetCandidateVersion(), describeSplit(split))
		}
		if pending := r.GetStatus().GetPendingPromotion(); pending != "" {
			// A gated environment does not change until the promotion is approved.
			line += fmt.Sprintf("; promotion/%s awaiting_approval (robotelos approve promotion %s)", pending, pending)
		}
		return applyResult{line: line, message: r}, nil
	}, nil
}

// ---- Evaluation: evidence a promotion can rely on --------------------------------------------------

func buildApplyEvaluation(label string, raw []byte) (applier, error) {
	var doc struct {
		APIVersion string `yaml:"apiVersion"`
		Kind       string `yaml:"kind"`
		Spec       struct {
			Agent       string         `yaml:"agent"`
			Version     int            `yaml:"version"`
			Environment string         `yaml:"environment"`
			Name        string         `yaml:"name"`
			Passed      *bool          `yaml:"passed"`
			Evidence    map[string]any `yaml:"evidence"`
		} `yaml:"spec"`
	}
	if err := decodeStrict(label, raw, &doc); err != nil {
		return nil, err
	}
	s := doc.Spec
	switch {
	case s.Agent == "":
		return nil, fmt.Errorf("%s: spec.agent is required", label)
	case s.Environment == "":
		return nil, fmt.Errorf("%s: spec.environment is required", label)
	case s.Name == "":
		return nil, fmt.Errorf("%s: spec.name is required", label)
	case s.Passed == nil:
		return nil, fmt.Errorf("%s: spec.passed is required (true or false)", label)
	}
	if err := positive(label, "spec.version", s.Version); err != nil {
		return nil, err
	}
	var evidence *structpb.Struct
	if len(s.Evidence) > 0 {
		var err error
		if evidence, err = structpb.NewStruct(s.Evidence); err != nil {
			return nil, fmt.Errorf("%s: spec.evidence: %w", label, err)
		}
	}
	return func(ctx context.Context, c platformClients, acct string) (applyResult, error) {
		id, err := agentOf(ctx, c, acct, s.Agent)
		if err != nil {
			return applyResult{}, err
		}
		e, err := c.Deployments.RecordEvaluation(ctx, &controlplanev1.RecordEvaluationRequest{
			AccountId: acct, AgentId: id, Environment: s.Environment, Version: int32(s.Version), Name: s.Name, Passed: *s.Passed, Evidence: evidence,
		})
		if err != nil {
			return applyResult{}, err
		}
		return applyResult{line: fmt.Sprintf("evaluation/%s %s v%d in %s recorded (passed: %t)", e.GetId(), s.Name, s.Version, s.Environment, *s.Passed), message: e}, nil
	}, nil
}

// ---- Environment ---------------------------------------------------------------------------------------

func buildApplyEnvironment(label string, raw []byte) (applier, error) {
	var doc struct {
		APIVersion string       `yaml:"apiVersion"`
		Kind       string       `yaml:"kind"`
		Metadata   resourceMeta `yaml:"metadata"`
		Spec       struct {
			Enabled   *bool `yaml:"enabled"`
			Promotion *struct {
				RequireEvaluation bool     `yaml:"requireEvaluation"`
				RequireApproval   bool     `yaml:"requireApproval"`
				Approvers         []string `yaml:"approvers"`
				MinApprovals      int      `yaml:"minApprovals"`
				// ProgressDeadline is how long a deployment may stay Degraded before it fails, for example 5m; 0 fails at once.
				ProgressDeadline string `yaml:"progressDeadline"`
			} `yaml:"promotion"`
		} `yaml:"spec"`
	}
	if err := decodeStrict(label, raw, &doc); err != nil {
		return nil, err
	}
	if doc.Metadata.Name == "" {
		return nil, fmt.Errorf("%s: metadata.name is required", label)
	}
	if doc.Spec.Enabled == nil && doc.Spec.Promotion == nil {
		return nil, fmt.Errorf("%s: spec must set enabled, promotion, or both", label)
	}
	var policy *controlplanev1.PromotionPolicy
	if pr := doc.Spec.Promotion; pr != nil {
		if len(pr.Approvers) == 0 {
			return nil, fmt.Errorf("%s: spec.promotion.approvers must name at least one role", label)
		}
		approvals := pr.MinApprovals
		if approvals == 0 {
			approvals = 1
		}
		deadline := 5 * time.Minute // what an environment starts with
		if pr.ProgressDeadline != "" {
			d, err := time.ParseDuration(pr.ProgressDeadline)
			if err != nil || d < 0 || d%time.Second != 0 {
				return nil, fmt.Errorf("%s: spec.promotion.progressDeadline %q is not a whole number of seconds such as 5m", label, pr.ProgressDeadline)
			}
			deadline = d
		}
		policy = &controlplanev1.PromotionPolicy{
			RequireEvaluation: pr.RequireEvaluation, RequireApproval: pr.RequireApproval, ApproverRoles: pr.Approvers, MinApprovals: int32(approvals),
			ProgressDeadlineSeconds: int32(deadline / time.Second),
		}
	}
	return func(ctx context.Context, c platformClients, acct string) (applyResult, error) {
		var e *controlplanev1.Environment
		var err error
		// Every change names the version it was built on. The document does not carry one, so the version is read
		// here: a change by someone else between this read and the write is refused as a conflict, not overwritten.
		version, err := environmentVersion(ctx, c, acct, doc.Metadata.Name)
		if err != nil {
			return applyResult{}, err
		}
		if doc.Spec.Enabled != nil {
			if e, err = c.Deployments.SetEnvironmentEnabled(ctx, &controlplanev1.SetEnvironmentEnabledRequest{AccountId: acct, Environment: doc.Metadata.Name, Enabled: *doc.Spec.Enabled, ExpectedVersion: &version}); err != nil {
				return applyResult{}, err
			}
			version = e.GetVersion()
		}
		line := "environment/" + doc.Metadata.Name
		if e != nil {
			line += fmt.Sprintf(" enabled: %t", e.GetEnabled())
		}
		if policy != nil {
			if e, err = c.Deployments.SetPromotionPolicy(ctx, &controlplanev1.SetPromotionPolicyRequest{AccountId: acct, Environment: doc.Metadata.Name, Policy: policy, ExpectedVersion: &version}); err != nil {
				return applyResult{}, err
			}
			line += fmt.Sprintf(" promotion: approval %t, evaluation %t, approvers %s, %d approvals, degraded fails after %ds", policy.GetRequireApproval(), policy.GetRequireEvaluation(), strings.Join(policy.GetApproverRoles(), ","), policy.GetMinApprovals(), policy.GetProgressDeadlineSeconds())
		}
		return applyResult{line: line, message: e}, nil
	}, nil
}

// ---- get -----------------------------------------------------------------------------------------------------

// getter reads one kind. name is empty for the kinds that take none.
type getter struct {
	// needs describes the name the kind takes: "", "agent", "agent/environment", "agent/version" or "id".
	needs string
	build func(name string) (func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error, error)
	// paged is set for the kinds that take --page-size, --page-token and --all, and replaces build; every other kind
	// refuses those flags instead of ignoring them.
	paged func(name string, page *listFlags) (reader, error)
	// resource is set for Prompt, Model, Skill and McpServer: the name is optional, --scope is taken by the scoped kinds, and
	// -o yaml and -o name are accepted.
	resource *resourceKind
	// docs is set for agent and agents, which write -o yaml and -o name themselves.
	docs bool
	// personaList is set for persona and personas: without a name the list takes the filters of personaFilters and pages.
	personaList bool
}

var getters = map[string]getter{
	"agents":       {needs: "", build: getAgents, docs: true},
	"audit":        {needs: "?agent", paged: getAudit},
	"fleet-events": {needs: "?agent", paged: getFleetEvents},
	"fleets":       {needs: "", build: getFleets},
	"agent":        {needs: "agent", build: getAgent, docs: true},
	"draft":        {needs: "agent", build: getDraft},
	"releases":     {needs: "agent", build: getReleases},
	"release":      {needs: "agent/version", build: getRelease},
	"environments": {needs: "", build: getEnvironments},
	"usage":        {needs: "", build: getUsage},
	"billing":      {needs: "", build: getBilling},
	"invoices":     {needs: "", build: getInvoices},
	"rollout":      {needs: "agent/environment", build: getRollout},
	"rollouts":     {needs: "agent", build: getRollouts},
	"revisions":    {needs: "agent/environment", build: getRevisions},
	"promotion":    {needs: "id", build: getPromotion},
	"promotions":   {needs: "agent", build: getPromotions},
	"secret":       {needs: "id", build: getSecret},
	"prompt":       {needs: "?name", resource: promptKind},
	"prompts":      {needs: "?name", resource: promptKind},
	"model":        {needs: "?name", resource: modelKind},
	"models":       {needs: "?name", resource: modelKind},
	"skill":        {needs: "?name", resource: skillKind},
	"skills":       {needs: "?name", resource: skillKind},
	"mcp-server":   {needs: "?name", resource: mcpServerKind},
	"mcp-servers":  {needs: "?name", resource: mcpServerKind},
	"persona":      {needs: "?name", resource: personaKind, personaList: true},
	"personas":     {needs: "?name", resource: personaKind, personaList: true},
}

// getKinds lists every kind name `robotelos get` accepts.
func getKinds() []string {
	kinds := make([]string, 0, len(getters))
	for k := range getters {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	return kinds
}

// scopedGetKinds lists the kinds that take --scope, for the usage error of the others.
func scopedGetKinds() []string {
	var kinds []string
	for _, k := range getKinds() {
		if r := getters[k].resource; r != nil && r.scoped && !strings.HasSuffix(k, "s") {
			kinds = append(kinds, "get "+k)
		}
	}
	return kinds
}

// maxEventPageSize is what the server takes per page of audit and fleet events.
const maxEventPageSize = 200

// pagedKinds lists the kinds that page, for the usage error of the others.
func pagedKinds() []string {
	var kinds []string
	for _, k := range getKinds() {
		if getters[k].paged != nil {
			kinds = append(kinds, k)
		}
	}
	return kinds
}

func buildGet(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	flags := cmd.Flags()
	output := outputFlag(flags)
	var page listFlags
	page.registerPaging(flags, maxEventPageSize)
	// One command serves every kind, so the help of the page flags names the kinds that take them.
	for _, name := range []string{"page-size", "page-token", "all"} {
		flags.Lookup(name).Usage += " (" + strings.Join(pagedKinds(), " and ") + " only)"
	}
	account := flags.String("account", "", accountUsage)
	scope := flags.String("scope", "", "the scope of a prompt or skill: team or personal (get prompt and get skill); needed when a name is in both. get persona and get personas take it as a filter")
	var personas personaFilters
	personas.register(flags)
	flags.Lookup("o").Usage = "output format: text or json (json is for scripts and CI); yaml and name for get agent, prompt, model, skill, mcp-server and persona"
	return func(positional []string) (platformInvocation, error) {
		if len(positional) < 1 || len(positional) > 2 {
			return nil, errors.New("usage: robotelos get KIND [NAME] [--account ID] [--scope S] [--page-size N] [--page-token T] [--all] [-o text|json|yaml|name]; get personas also takes --query, --tone, --knowledge-level, --emotional-state and --behavior-modifier")
		}
		resourceFormat := *output == "yaml" || *output == "name"
		if !resourceFormat {
			if err := validateOutput(*output); err != nil {
				return nil, err
			}
		}
		g, ok := getters[positional[0]]
		if !ok {
			return nil, fmt.Errorf("unknown kind %q; get knows %s", positional[0], strings.Join(getKinds(), ", "))
		}
		if resourceFormat && g.resource == nil && !g.docs {
			// yaml and name are for the five kinds apply writes back; every other kind refuses them as before.
			return nil, fmt.Errorf("unknown output format %q; use text or json", *output)
		}
		if flags.Changed("scope") {
			if g.resource == nil || !g.resource.scoped {
				return nil, fmt.Errorf("get %s does not take --scope: it is for %s", positional[0], strings.Join(scopedGetKinds(), " and "))
			}
			if *scope != "team" && *scope != "personal" {
				return nil, fmt.Errorf("--scope must be team or personal, got %q", *scope)
			}
		}
		name := ""
		if len(positional) == 2 {
			name = positional[1]
		}
		if g.needs == "?name" { // the name is optional: without one the kind is listed
			g.needs = ""
			if name != "" {
				g.needs = "name"
			}
		}
		if g.needs == "?agent" { // the name is optional: an agent to narrow the trail to
			g.needs = ""
			if name != "" {
				g.needs = "agent"
			}
		}
		if (g.needs == "") != (name == "") {
			if g.needs == "" {
				return nil, fmt.Errorf("get %s takes no name", positional[0])
			}
			return nil, fmt.Errorf("get %s needs a name: %s", positional[0], g.needs)
		}
		personaList := g.personaList && name == ""
		if !personaList {
			for _, f := range personaFilterNames {
				if flags.Changed(f) {
					return nil, fmt.Errorf("get %s does not take --%s: it is for get personas", positional[0], f)
				}
			}
		}
		var run reader
		var err error
		switch {
		case personaList:
			if _, err := page.pageSize(); err != nil {
				return nil, err
			}
			run = getPersonaList(&personas, *scope, &page)
		case g.paged != nil:
			if _, err := page.pageSize(); err != nil {
				return nil, err
			}
			run, err = g.paged(name, &page)
		default:
			for _, f := range []string{"page-size", "page-token", "all"} {
				if flags.Changed(f) {
					return nil, fmt.Errorf("get %s does not page: --%s is for get %s", positional[0], f, strings.Join(pagedKinds(), " and get "))
				}
			}
			if g.resource != nil {
				run = getResource(g.resource, name, *scope)
			} else {
				run, err = g.build(name)
			}
		}
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			acct, err := accountOf(ctx, c, *account)
			if err != nil {
				return err
			}
			return run(ctx, c, acct, stdout, *output)
		}, nil
	}
}

// agentReleasesOf reads every release of an agent, the oldest first.
func agentReleasesOf(ctx context.Context, c platformClients, acct, id string) ([]*controlplanev1.AgentRelease, error) {
	return allPages(ctx, func(ctx context.Context, token string) (pageResult[*controlplanev1.AgentRelease], error) {
		page, err := c.Agents.ListAgentReleases(ctx, &controlplanev1.ListAgentReleasesRequest{AccountId: acct, AgentId: id, PageSize: 100, PageToken: token})
		return pageResult[*controlplanev1.AgentRelease]{page.GetReleases(), page.GetNextPageToken(), page.GetTotalSize()}, err
	})
}

type reader = func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error

// splitName splits "agent/second" and says what was expected when the second part is missing.
func splitName(name, what string) (string, string, error) {
	first, second, ok := strings.Cut(name, "/")
	if !ok || first == "" || second == "" {
		return "", "", fmt.Errorf("%q is not %s", name, what)
	}
	return first, second, nil
}

func getAgents(string) (reader, error) {
	return func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error {
		rows, err := allPages(ctx, func(ctx context.Context, token string) (pageResult[*controlplanev1.Agent], error) {
			page, err := c.Agents.ListAgents(ctx, &controlplanev1.ListAgentsRequest{AccountId: acct, PageSize: 100, PageToken: token})
			return pageResult[*controlplanev1.Agent]{page.GetAgents(), page.GetNextPageToken(), page.GetTotalSize()}, err
		})
		if err != nil {
			return err
		}
		switch format {
		case "name":
			return writeAgentNames(stdout, rows)
		case "yaml":
			return writeAgentDocs(ctx, c, acct, stdout, rows)
		}
		list := &controlplanev1.ListAgentsResponse{Agents: rows, TotalSize: int32(len(rows))} //nolint:gosec // bounded by maxAllPages
		return emit(stdout, format, list, func(w io.Writer) error {
			return table(w, "ID\tNAME\tCURRENT RELEASE", func(t *tabwriter.Writer) {
				for _, a := range list.GetAgents() {
					_, _ = fmt.Fprintf(t, "%s\t%s\t%s\n", a.GetId(), a.GetName(), orDash(a.GetCurrentReleaseId()))
				}
			})
		})
	}, nil
}

func getAgent(name string) (reader, error) {
	return func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error {
		id, err := agentOf(ctx, c, acct, name)
		if err != nil {
			return err
		}
		a, err := c.Agents.GetAgent(ctx, &controlplanev1.GetAgentRequest{AccountId: acct, AgentId: id})
		if err != nil {
			return err
		}
		switch format {
		case "name":
			return writeAgentNames(stdout, []*controlplanev1.Agent{a})
		case "yaml":
			return writeAgentDocs(ctx, c, acct, stdout, []*controlplanev1.Agent{a})
		}
		return emit(stdout, format, a, func(w io.Writer) error { return agentLine(w, a) })
	}, nil
}

func getDraft(name string) (reader, error) {
	return func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error {
		id, err := agentOf(ctx, c, acct, name)
		if err != nil {
			return err
		}
		d, err := c.Agents.GetAgentDraft(ctx, &controlplanev1.GetAgentDraftRequest{AccountId: acct, AgentId: id})
		if err != nil {
			return err
		}
		return emit(stdout, format, d, func(w io.Writer) error {
			s := d.GetSpec()
			_, err := fmt.Fprintf(w, "draft revision %d (changes no release holds: %t)\nmodel: %s\nprompt: %s\nskills: %d  mcp servers: %d  sub-agents: %d\n",
				d.GetRevision(), d.GetChangedSinceVersion(), s.GetModelVersionId(), orDash(s.GetPromptVersionId()), len(s.GetSkillVersionIds()), len(s.GetMcpServers()), len(s.GetSubAgentReleaseIds()))
			return err
		})
	}, nil
}

func getReleases(name string) (reader, error) {
	return func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error {
		id, err := agentOf(ctx, c, acct, name)
		if err != nil {
			return err
		}
		rows, err := agentReleasesOf(ctx, c, acct, id)
		if err != nil {
			return err
		}
		list := &controlplanev1.ListAgentReleasesResponse{Releases: rows, TotalSize: int32(len(rows))} //nolint:gosec // bounded by maxAllPages
		return emit(stdout, format, list, func(w io.Writer) error {
			return table(w, "VERSION\tSTATUS\tDIGEST\tPUBLISHED", func(t *tabwriter.Writer) {
				for _, v := range list.GetReleases() {
					_, _ = fmt.Fprintf(t, "%d\t%s\t%s\t%s\n", v.GetNumber(), v.GetStatus(), short(v.GetDigest()), formatTime(v.GetPublishTime()))
				}
			})
		})
	}, nil
}

// getRelease reads one release of an agent: its number, status and digest, and the compiled artifact that is exactly
// what runs.
func getRelease(name string) (reader, error) {
	agent, rawVersion, err := splitName(name, "agent/version, for example support/2")
	if err != nil {
		return nil, err
	}
	version, err := versionArg(rawVersion)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error {
		id, err := agentOf(ctx, c, acct, agent)
		if err != nil {
			return err
		}
		rel, err := c.Agents.GetAgentRelease(ctx, &controlplanev1.GetAgentReleaseRequest{AccountId: acct, AgentId: id, Version: version})
		if err != nil {
			return err
		}
		return emit(stdout, format, rel, func(w io.Writer) error {
			_, err := fmt.Fprintf(w, "agentrelease/%s/%d\nstatus: %s\ndigest: %s\npublished: %s\nartifact:\n%s\n",
				agent, rel.GetNumber(), rel.GetStatus(), rel.GetDigest(), formatTime(rel.GetPublishTime()), rel.GetArtifact())
			return err
		})
	}, nil
}

func getEnvironments(string) (reader, error) {
	return func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error {
		list, err := c.Deployments.ListEnvironments(ctx, &controlplanev1.ListEnvironmentsRequest{AccountId: acct})
		if err != nil {
			return err
		}
		return emit(stdout, format, list, func(w io.Writer) error {
			return table(w, "NAME\tTYPE\tENABLED\tAPPROVAL\tEVALUATION\tAPPROVERS\tAPPROVALS\tDEADLINE", func(t *tabwriter.Writer) {
				for _, e := range list.GetEnvironments() {
					_, _ = fmt.Fprintf(t, "%s\t%s\t%t\t%t\t%t\t%s\t%d\t%ds\n", e.GetName(), e.GetType(), e.GetEnabled(), e.GetPromotionRequiresApproval(), e.GetPromotionRequiresEvaluation(),
						strings.Join(e.GetPromotionApproverRoles(), ","), e.GetPromotionMinApprovals(), e.GetProgressDeadlineSeconds())
				}
			})
		})
	}, nil
}

func versionOrDash(r *controlplanev1.AgentRollout) string {
	if r.GetSpec().Version == nil {
		return "-"
	}
	version := strconv.Itoa(int(r.GetSpec().GetVersion()))
	if r.GetSpec().GetRevoked() {
		version += " (revoked)"
	}
	return version
}

func getRollout(name string) (reader, error) {
	agent, env, err := splitName(name, "agent/environment, for example support/dev")
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error {
		id, err := agentOf(ctx, c, acct, agent)
		if err != nil {
			return err
		}
		r, err := c.Rollouts.GetAgentRollout(ctx, &controlplanev1.GetAgentRolloutRequest{AccountId: acct, AgentId: id, Environment: env})
		if err != nil {
			return err
		}
		return emit(stdout, format, r, func(w io.Writer) error {
			st := r.GetStatus()
			serving := versionOrDash(r)
			if st.GetCandidateVersion() != 0 {
				serving = strconv.Itoa(int(st.GetCurrentVersion())) // the stable version; the candidate is shown below
				if r.GetSpec().GetRevoked() {
					serving += " (revoked)"
				}
			}
			_, _ = fmt.Fprintf(w, "agentrollout/%s/%s\ngeneration: %d\nversion: %s\nstate: %s\ndigest: %s\nprevious version: %s\nphase: %s (observed generation %d)\n",
				agent, env, r.GetGeneration(), serving, st.GetState(), orDash(short(st.GetDigest())), orDash(zeroDash(st.GetPreviousVersion())), st.GetPhase(), st.GetObservedGeneration())
			if st.GetCandidateVersion() != 0 {
				_, _ = fmt.Fprintf(w, "strategy: %s\ncandidate: version %d serves %s (step %d)\n", r.GetSpec().GetStrategy().GetType(), st.GetCandidateVersion(), describeSplit(st.GetSplit()), st.GetCurrentStep()+1)
				if st.GetPaused() {
					_, _ = fmt.Fprintln(w, "paused: yes")
				} else if st.GetNextStepAt() != nil {
					_, _ = fmt.Fprintf(w, "next step: %s\n", st.GetNextStepAt().AsTime().UTC().Format(time.RFC3339))
				}
			}
			for _, c := range r.GetSpec().GetConnections() {
				_, _ = fmt.Fprintf(w, "connection %s: binding version %d (%s)\n", c.GetServer(), c.GetBindingVersion(), c.GetScope())
			}
			if st.GetPendingPromotion() != "" {
				_, _ = fmt.Fprintf(w, "pending promotion: %s\n", st.GetPendingPromotion())
			}
			if st.GetMessage() != "" {
				_, _ = fmt.Fprintf(w, "message: %s\n", st.GetMessage())
			}
			for _, o := range st.GetObservations() {
				applied := ""
				if o.GetCandidateDigest() != "" {
					applied = fmt.Sprintf("  candidate %s at %d%%", short(o.GetCandidateDigest()), o.GetCandidatePercent())
				}
				_, _ = fmt.Fprintf(w, "fleet %s: generation %d  %s  %s%s\n", o.GetFleetId(), o.GetGeneration(), o.GetPhase(), short(o.GetDigest()), applied)
			}
			return nil
		})
	}, nil
}

// describeSplit says in a few words which share of which conversations a candidate serves.
func describeSplit(s *controlplanev1.Split) string {
	if s == nil {
		return "nothing"
	}
	if s.GetMatch() == "" {
		return fmt.Sprintf("%d%% of conversations", s.GetPercent())
	}
	return fmt.Sprintf("%d%% of conversations matching %s", s.GetPercent(), s.GetMatch())
}

func zeroDash(n int32) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(int(n))
}

// getRollouts lists an agent's rollout in every environment that has one.
func getRollouts(name string) (reader, error) {
	return func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error {
		id, err := agentOf(ctx, c, acct, name)
		if err != nil {
			return err
		}
		envs, err := c.Deployments.ListEnvironments(ctx, &controlplanev1.ListEnvironmentsRequest{AccountId: acct})
		if err != nil {
			return err
		}
		var rollouts []*controlplanev1.AgentRollout
		for _, e := range envs.GetEnvironments() {
			r, err := c.Rollouts.GetAgentRollout(ctx, &controlplanev1.GetAgentRolloutRequest{AccountId: acct, AgentId: id, Environment: e.GetName()})
			if isNotFound(err) {
				continue
			}
			if err != nil {
				return err
			}
			rollouts = append(rollouts, r)
		}
		messages := make([]proto.Message, len(rollouts))
		for i, r := range rollouts {
			messages[i] = r
		}
		return emitList(stdout, format, messages, func(w io.Writer) error {
			return table(w, "ENVIRONMENT\tGENERATION\tVERSION\tSTATE\tPHASE", func(t *tabwriter.Writer) {
				for _, r := range rollouts {
					_, _ = fmt.Fprintf(t, "%s\t%d\t%s\t%s\t%s\n", r.GetEnvironment(), r.GetGeneration(), versionOrDash(r), r.GetStatus().GetState(), r.GetStatus().GetPhase())
				}
			})
		})
	}, nil
}

func getRevisions(name string) (reader, error) {
	agent, env, err := splitName(name, "agent/environment, for example support/dev")
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error {
		id, err := agentOf(ctx, c, acct, agent)
		if err != nil {
			return err
		}
		list, err := c.Rollouts.ListAgentRolloutRevisions(ctx, &controlplanev1.ListAgentRolloutRevisionsRequest{AccountId: acct, AgentId: id, Environment: env})
		if err != nil {
			return err
		}
		return emit(stdout, format, list, func(w io.Writer) error {
			for _, d := range list.GetRevisions() {
				if err := deploymentLine(w, d); err != nil {
					return err
				}
			}
			return nil
		})
	}, nil
}

func getPromotion(id string) (reader, error) {
	return func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error {
		p, err := c.Promotions.GetPromotion(ctx, &controlplanev1.GetPromotionRequest{AccountId: acct, PromotionId: id})
		if err != nil {
			return err
		}
		return emit(stdout, format, p, func(w io.Writer) error { return promotionLine(w, p) })
	}, nil
}

func getPromotions(name string) (reader, error) {
	return func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error {
		id, err := agentOf(ctx, c, acct, name)
		if err != nil {
			return err
		}
		list, err := c.Promotions.ListPromotions(ctx, &controlplanev1.ListPromotionsRequest{AccountId: acct, AgentId: id})
		if err != nil {
			return err
		}
		return emit(stdout, format, list, func(w io.Writer) error {
			for _, p := range list.GetPromotions() {
				if err := promotionLine(w, p); err != nil {
					return err
				}
			}
			return nil
		})
	}, nil
}

// ---- decisions -----------------------------------------------------------------------------------------

// buildDecide records a decision on a promotion. It is a verb, not an edit of a spec, because the
// person who decides is not the person who asked.
func buildDecide(verb string) commandBuilder[platformInvocation] {
	return func(cmd *cobra.Command) argumentBuilder[platformInvocation] {
		var account, comment string
		usage := verb + " promotion <promotion-id> [--comment TEXT] [--account ID] [-o text|json]"
		flags := cmd.Flags()
		output := outputFlag(flags)
		flags.StringVar(&account, "account", "", accountUsage)
		flags.StringVar(&comment, "comment", "", "a comment recorded with the decision")
		return func(positional []string) (platformInvocation, error) {
			if err := validateOutput(*output); err != nil {
				return nil, err
			}
			if len(positional) == 2 && positional[0] != "promotion" {
				return nil, fmt.Errorf("only a promotion can be decided: robotelos %s", usage)
			}
			if len(positional) != 2 {
				return nil, fmt.Errorf("usage: robotelos %s", usage)
			}
			id, format := positional[1], *output
			return func(ctx context.Context, c platformClients, stdout io.Writer) error {
				acct, err := accountOf(ctx, c, account)
				if err != nil {
					return err
				}
				var p *controlplanev1.Promotion
				switch verb {
				case "approve":
					p, err = c.Promotions.ApprovePromotion(ctx, &controlplanev1.DecidePromotionRequest{AccountId: acct, PromotionId: id, Comment: comment})
				case "reject":
					p, err = c.Promotions.RejectPromotion(ctx, &controlplanev1.DecidePromotionRequest{AccountId: acct, PromotionId: id, Comment: comment})
				default:
					p, err = c.Promotions.CancelPromotion(ctx, &controlplanev1.CancelPromotionRequest{AccountId: acct, PromotionId: id})
				}
				if err != nil {
					return err
				}
				return emit(stdout, format, p, func(w io.Writer) error { return promotionLine(w, p) })
			}, nil
		}
	}
}

// buildAdvance takes the next step of a canary now. It is a verb because a step with no pause
// waits for a person's word, and there is nothing to declare in a file for that.
func buildAdvance(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var account string
	var generation int64
	usage := "advance rollout AGENT/ENVIRONMENT [--generation N] [--account ID] [-o text|json]"
	flags := cmd.Flags()
	output := outputFlag(flags)
	flags.StringVar(&account, "account", "", accountUsage)
	flags.Int64Var(&generation, "generation", -1, "the generation the step is based on; refused if the rollout has moved")
	return func(positional []string) (platformInvocation, error) {
		if err := validateOutput(*output); err != nil {
			return nil, err
		}
		if len(positional) != 2 || positional[0] != "rollout" {
			return nil, fmt.Errorf("usage: robotelos %s", usage)
		}
		agent, env, err := splitName(positional[1], "agent/environment, for example support/dev")
		if err != nil {
			return nil, err
		}
		var expected *int64
		if generation >= 0 {
			expected = &generation
		}
		format := *output
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			acct, err := accountOf(ctx, c, account)
			if err != nil {
				return err
			}
			id, err := agentOf(ctx, c, acct, agent)
			if err != nil {
				return err
			}
			r, err := c.Rollouts.AdvanceAgentRollout(ctx, &controlplanev1.AdvanceAgentRolloutRequest{AccountId: acct, AgentId: id, Environment: env, ExpectedGeneration: expected})
			if err != nil {
				return err
			}
			return emit(stdout, format, r, func(w io.Writer) error {
				st := r.GetStatus()
				if st.GetCandidateVersion() == 0 {
					_, err := fmt.Fprintf(w, "agentrollout/%s/%s generation %d: version %d is now the stable version\n", agent, env, r.GetGeneration(), st.GetCurrentVersion())
					return err
				}
				_, err := fmt.Fprintf(w, "agentrollout/%s/%s generation %d: version %d serves %s (step %d)\n", agent, env, r.GetGeneration(), st.GetCandidateVersion(), describeSplit(st.GetSplit()), st.GetCurrentStep()+1)
				return err
			})
		}, nil
	}
}

// emitList prints several responses as a JSON array of the API's JSON shape, or as text.
func emitList(stdout io.Writer, format string, messages []proto.Message, text func(io.Writer) error) error {
	if format != "json" {
		return text(stdout)
	}
	items := make([]json.RawMessage, 0, len(messages))
	for _, m := range messages {
		raw, err := protojson.MarshalOptions{EmitUnpopulated: true}.Marshal(m)
		if err != nil {
			return fmt.Errorf("encode JSON: %w", err)
		}
		items = append(items, raw)
	}
	return writeJSON(stdout, items)
}

// buildCanI answers whether the caller may do something in the account, before they try it. With a
// permission name it prints yes, or fails with no and says which role lacks which permission; with
// none it lists what the caller's role holds.
func buildCanI(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var account string
	flags := cmd.Flags()
	output := outputFlag(flags)
	flags.StringVar(&account, "account", "", accountUsage)
	return func(positional []string) (platformInvocation, error) {
		if err := validateOutput(*output); err != nil {
			return nil, err
		}
		if len(positional) > 1 {
			return nil, errors.New("usage: robotelos can-i [PERMISSION] [--account ID] [-o text|json]")
		}
		want := ""
		if len(positional) == 1 {
			want = positional[0]
			known := false
			for _, p := range permissions.Permissions() {
				known = known || string(p) == want
			}
			if !known {
				names := make([]string, 0, len(permissions.Permissions()))
				for _, p := range permissions.Permissions() {
					names = append(names, string(p))
				}
				return nil, fmt.Errorf("unknown permission %q; the permissions are %s", want, strings.Join(names, ", "))
			}
		}
		format := *output
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			acct, err := accountOf(ctx, c, account)
			if err != nil {
				return err
			}
			held, err := c.Permissions.ListPermissions(ctx, &controlplanev1.ListPermissionsRequest{AccountId: acct})
			if err != nil {
				return err
			}
			if want == "" {
				return emit(stdout, format, held, func(w io.Writer) error {
					_, _ = fmt.Fprintf(w, "role: %s\n", held.GetRole())
					for _, p := range held.GetPermissions() {
						_, _ = fmt.Fprintln(w, p)
					}
					return nil
				})
			}
			if !slices.Contains(held.GetPermissions(), want) {
				return fmt.Errorf("no: your role (%s) does not hold %s", held.GetRole(), want)
			}
			return emit(stdout, format, held, func(w io.Writer) error { _, err := fmt.Fprintln(w, "yes"); return err })
		}, nil
	}
}

// getAudit lists the trail of the account, or of one agent, newest first.
func getAudit(name string, page *listFlags) (reader, error) {
	return func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error {
		size, err := page.pageSizeOr(defaultEventPageSize)
		if err != nil {
			return err
		}
		agent := ""
		if name != "" {
			if agent, err = agentOf(ctx, c, acct, name); err != nil {
				return err
			}
		}
		got, err := readPagesAdvice(page.all, page.token.value, eventsAdvice, func(token string) (pageResult[*controlplanev1.AuditEvent], error) {
			list, err := c.Audit.ListAuditEvents(ctx, &controlplanev1.ListAuditEventsRequest{AccountId: acct, AgentId: agent, PageSize: size, PageToken: token})
			return pageResult[*controlplanev1.AuditEvent]{rows: list.GetEvents(), next: list.GetNextPageToken()}, err
		})
		if err != nil {
			return err
		}
		list := &controlplanev1.ListAuditEventsResponse{Events: got.rows, NextPageToken: got.next}
		return emit(stdout, format, list, func(w io.Writer) error {
			if err := table(w, "TIME\tACTOR\tACTION\tRESOURCE\tTRACE", func(t *tabwriter.Writer) {
				for _, e := range list.GetEvents() {
					actor := e.GetActorUserId()
					if len(actor) > 8 {
						actor = actor[:8]
					}
					trace := e.GetTraceId()
					if len(trace) > 12 {
						trace = trace[:12]
					}
					_, _ = fmt.Fprintf(t, "%s\t%s\t%s\t%s/%s\t%s\n", formatTime(e.GetCreateTime()), orDash(actor), e.GetAction(), e.GetResourceType(), shortID(e.GetResourceId()), orDash(trace))
				}
			}); err != nil {
				return err
			}
			return pageFooterNoTotal(w, len(list.GetEvents()), list.GetNextPageToken())
		})
	}, nil
}

// getFleetEvents lists what the fleets reported about the account's releases, or about one agent's, newest first. It is
// not the audit trail: these are transitions made by machines and kept for weeks.
func getFleetEvents(name string, page *listFlags) (reader, error) {
	return func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error {
		size, err := page.pageSizeOr(defaultEventPageSize)
		if err != nil {
			return err
		}
		agent := ""
		if name != "" {
			if agent, err = agentOf(ctx, c, acct, name); err != nil {
				return err
			}
		}
		got, err := readPagesAdvice(page.all, page.token.value, eventsAdvice, func(token string) (pageResult[*controlplanev1.FleetEvent], error) {
			list, err := c.FleetEvents.ListFleetEvents(ctx, &controlplanev1.ListFleetEventsRequest{AccountId: acct, AgentId: agent, PageSize: size, PageToken: token})
			return pageResult[*controlplanev1.FleetEvent]{rows: list.GetEvents(), next: list.GetNextPageToken()}, err
		})
		if err != nil {
			return err
		}
		return emitFleetEvents(stdout, format, got)
	}, nil
}

// getFleets lists the fleets granted to the account with whether each is connected and what it reports. The platform's
// administrators list all fleets with `fleet list`.
func getFleets(string) (reader, error) {
	return func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error {
		list, err := c.AccountFleets.ListAccountFleets(ctx, &controlplanev1.ListAccountFleetsRequest{AccountId: acct})
		if err != nil {
			return err
		}
		return emit(stdout, format, list, func(w io.Writer) error { return writeFleets(w, list.GetFleets(), false) })
	}, nil
}

func shortID(id string) string {
	if uuidPattern.MatchString(id) {
		return id[:8]
	}
	return id
}

// environmentVersion reads the version of an environment, which a change of it must name.
func environmentVersion(ctx context.Context, c platformClients, acct, name string) (int32, error) {
	list, err := c.Deployments.ListEnvironments(ctx, &controlplanev1.ListEnvironmentsRequest{AccountId: acct})
	if err != nil {
		return 0, err
	}
	for _, e := range list.GetEnvironments() {
		if e.GetName() == name {
			return e.GetVersion(), nil
		}
	}
	return 0, fmt.Errorf("environment %q does not exist (dev, stg or prod)", name)
}

// buildRevoke stops an environment serving an agent. It is a verb over spec.revoked, as advance is over a step: the
// rollout keeps its version and its history, and serving again is an apply with a version.
func buildRevoke(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var account string
	var generation int64
	usage := "revoke rollout AGENT/ENVIRONMENT [--generation N] [--account ID] [-o text|json]\n   or: robotelos revoke secret ID VERSION [--account ID] [-o text|json]"
	cmd.Short = "Stop an environment serving an agent, or revoke a version of a secret"
	flags := cmd.Flags()
	output := outputFlag(flags)
	flags.StringVar(&account, "account", "", accountUsage)
	flags.Int64Var(&generation, "generation", -1, "the generation the stop is based on; refused if the rollout has moved")
	return func(positional []string) (platformInvocation, error) {
		if err := validateOutput(*output); err != nil {
			return nil, err
		}
		if len(positional) >= 1 && positional[0] == "secret" {
			if generation >= 0 {
				return nil, errors.New("revoke secret takes no --generation")
			}
			return revokeSecret(positional[1:], &account, *output, usage)
		}
		if len(positional) < 2 || len(positional) > 3 || positional[0] != "rollout" {
			return nil, fmt.Errorf("usage: robotelos %s", usage)
		}
		// AGENT/ENVIRONMENT, like the other rollout verbs, or AGENT ENVIRONMENT as two words.
		ref := positional[1]
		if len(positional) == 3 {
			ref += "/" + positional[2]
		}
		agent, env, err := splitName(ref, "agent/environment, for example support/dev")
		if err != nil {
			return nil, err
		}
		var expected *int64
		if generation >= 0 {
			expected = &generation
		}
		format := *output
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			acct, err := accountOf(ctx, c, account)
			if err != nil {
				return err
			}
			id, err := agentOf(ctx, c, acct, agent)
			if err != nil {
				return err
			}
			r, err := c.Rollouts.RevokeAgentRollout(ctx, &controlplanev1.RevokeAgentRolloutRequest{AccountId: acct, AgentId: id, Environment: env, ExpectedGeneration: expected})
			if err != nil {
				return err
			}
			return emit(stdout, format, r, func(w io.Writer) error {
				_, err := fmt.Fprintf(w, "agentrollout/%s/%s generation %d revoked\n", agent, env, r.GetGeneration())
				return err
			})
		}, nil
	}
}
