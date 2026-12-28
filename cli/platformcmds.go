// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"go.yaml.in/yaml/v3"
	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"

	"github.com/spf13/cobra"
)

// platformClients are the services of the agent lifecycle API, over one connection.
type platformClients struct {
	Accounts    controlplanev1.AccountsClient
	Agents      controlplanev1.AgentsClient
	Deployments controlplanev1.DeploymentsClient
	Rollouts    controlplanev1.AgentRolloutsClient
	Permissions controlplanev1.PermissionsClient
	Audit       controlplanev1.AuditClient
	Promotions  controlplanev1.PromotionsClient
	Fleets      controlplanev1.FleetsClient
	FleetEvents controlplanev1.FleetEventsClient
	// AccountFleets is the fleets granted to the account; Fleets is the platform administrators' view of all of them.
	AccountFleets controlplanev1.AccountFleetsClient
	Models        controlplanev1.ModelsClient
	Prompts       controlplanev1.PromptsClient
	Skills        controlplanev1.SkillsClient
	McpServers    controlplanev1.McpServersClient
	Personas      controlplanev1.PersonasClient
	MockUsers     controlplanev1.MockUsersClient
	Channels      controlplanev1.ChannelsClient
	Voices        controlplanev1.VoiceCatalogClient
	// Usage is what an account has used of its allowance; UsageAdmin sets the allowance and is for platform administrators.
	Usage      controlplanev1.UsageClient
	UsageAdmin controlplanev1.UsageAdminClient
	// Plans is the plan catalog, for platform administrators.
	Plans controlplanev1.PlanAdminClient
	// Billing is the plan page and the moves between plans of an account.
	Billing controlplanev1.BillingClient
	// Secrets revokes secret versions and reads their state; it never carries a value.
	Secrets controlplanev1.SecretsClient
	// Intake writes credential values to the accounts server's intake over HTTP; the Control API never takes one.
	Intake *intakeClient
	Getenv func(string) string
}

type platformInvocation func(ctx context.Context, c platformClients, stdout io.Writer) error

// platformCommand is one CLI command of the agent lifecycle API. build validates the arguments
// without any I/O, so a usage error never opens a connection.
type platformCommand struct {
	path  string
	build commandBuilder[platformInvocation]
}

// platformCommandForMethod maps every RPC of the agent lifecycle services to its one way in the
// CLI: "apply <Kind>", "get <kind>", a promotion decision, or a fleet command. The parity test
// fails when an RPC has no way in or the way does not exist.
var platformCommandForMethod = map[string]string{
	"Agents/CreateAgent":                      "apply Agent",
	"Agents/UpdateAgentDraft":                 "apply Agent",
	"Agents/GetAgent":                         "get agent",
	"Agents/ListAgents":                       "get agents",
	"Agents/GetAgentDraft":                    "get draft",
	"Agents/CreateAgentRelease":               "apply AgentRelease",
	"Agents/ListAgentReleases":                "get releases",
	"Agents/GetAgentRelease":                  "get release",
	"Agents/UpdateAgent":                      "agent update",
	"Agents/DuplicateAgent":                   "agent duplicate",
	"Agents/DeleteAgent":                      "delete agent",
	"Deployments/ListEnvironments":            "get environments",
	"Deployments/SetEnvironmentEnabled":       "apply Environment",
	"Deployments/SetPromotionPolicy":          "apply Environment",
	"Deployments/DeployAgentRelease":          "apply AgentRollout",
	"Deployments/RollbackDeployment":          "apply AgentRollout",
	"Deployments/GetDeploymentStatus":         "get rollout",
	"Deployments/ListDeployments":             "get revisions",
	"Deployments/RecordEvaluation":            "apply Evaluation",
	"AgentRollouts/ApplyAgentRollout":         "apply AgentRollout",
	"AgentRollouts/AdvanceAgentRollout":       "advance rollout",
	"AgentRollouts/RevokeAgentRollout":        "revoke rollout",
	"AgentRollouts/GetAgentRollout":           "get rollout",
	"AgentRollouts/ListAgentRolloutRevisions": "get revisions",
	"Audit/ListAuditEvents":                   "get audit",
	"Usage/GetUsage":                          "get usage",
	"Usage/ListMemberBudgets":                 "usage budget list",
	"Usage/SetMemberBudget":                   "usage budget set",
	"Usage/ClearMemberBudget":                 "usage budget clear",
	"UsageAdmin/GetUsageAllowance":            "usage allowance show",
	"UsageAdmin/SetUsageAllowance":            "usage allowance set",
	"UsageAdmin/SuspendUsageAllowance":        "usage allowance suspend",
	"PlanAdmin/ListPlans":                     "plan list",
	"PlanAdmin/GetPlan":                       "plan show",
	"PlanAdmin/CreatePlan":                    "plan create",
	"PlanAdmin/UpdatePlan":                    "plan update",
	"PlanAdmin/PublishPlan":                   "plan publish",
	"PlanAdmin/ArchivePlan":                   "plan archive",
	"PlanAdmin/CreatePlanVersion":             "plan new-version",
	"Billing/GetPlanPage":                     "get billing",
	"Billing/ListInvoices":                    "get invoices",
	"Billing/ExportFocus":                     "billing focus",
	"Billing/Subscribe":                       "billing subscribe",
	"Billing/ChangePlan":                      "billing change",
	"Billing/CancelSubscription":              "billing cancel",
	"Permissions/ListPermissions":             "can-i",
	"Promotions/RequestPromotion":             "apply AgentRollout",
	"Promotions/GetPromotion":                 "get promotion",
	"Promotions/ListPromotions":               "get promotions",
	"Promotions/ApprovePromotion":             "approve promotion",
	"Promotions/RejectPromotion":              "reject promotion",
	"Promotions/CancelPromotion":              "cancel promotion",
	"Fleets/CreateFleet":                      "fleet create",
	"Fleets/ListFleets":                       "fleet list",
	"Fleets/ListFleetEventsOfFleet":           "fleet events",
	"FleetEvents/ListFleetEvents":             "get fleet-events",
	"AccountFleets/ListAccountFleets":         "get fleets",
	"Fleets/RotateFleetCredential":            "fleet rotate-credential",
	"Fleets/GrantFleetAccount":                "fleet grant",
	"Fleets/RevokeFleetAccount":               "fleet revoke",
	"Fleets/PutRuntimePool":                   "pool put",
	"Fleets/GetRuntimePool":                   "pool get",
	"Fleets/ListRuntimePools":                 "pool list",
	"Fleets/DeleteRuntimePool":                "pool delete",
	// The authoring services (package authoring), under the verbs of the web migration: robotelos model ...
	"Models/ListModels":                         "model list",
	"Models/GetModel":                           "model show",
	"Models/CreateModel":                        "apply Model",
	"Models/UpdateModel":                        "apply Model",
	"Models/ArchiveModel":                       "model archive",
	"Models/UnarchiveModel":                     "model unarchive",
	"Models/DeleteModel":                        "delete model",
	"Models/CreateModelCredentialLink":          "model credential-link",
	"Prompts/ListPrompts":                       "prompt list",
	"Prompts/GetPrompt":                         "prompt show",
	"Prompts/ListPromptVersions":                "prompt versions",
	"Prompts/CreatePrompt":                      "apply Prompt",
	"Prompts/UpdatePrompt":                      "apply Prompt",
	"Prompts/DuplicatePrompt":                   "prompt duplicate",
	"Prompts/DeletePrompt":                      "delete prompt",
	"Skills/ListSkills":                         "skill list",
	"Skills/GetSkill":                           "skill show",
	"Skills/ListSkillVersions":                  "skill versions",
	"Skills/CreateSkill":                        "apply Skill",
	"Skills/UpdateSkill":                        "apply Skill",
	"Skills/DuplicateSkill":                     "skill duplicate",
	"Skills/DeleteSkill":                        "delete skill",
	"McpServers/ListMcpServers":                 "mcp-server list",
	"McpServers/GetMcpServer":                   "mcp-server show",
	"McpServers/CreateMcpServer":                "apply McpServer",
	"McpServers/UpdateMcpServer":                "mcp-server update",
	"McpServers/ArchiveMcpServer":               "mcp-server archive",
	"McpServers/UnarchiveMcpServer":             "mcp-server unarchive",
	"McpServers/DeleteMcpServer":                "delete mcp-server",
	"McpServers/SyncMcpServerTools":             "mcp-server sync-tools",
	"McpServers/CheckMcpServerHealth":           "mcp-server check-health",
	"McpServers/ListMcpBindings":                "mcp-server binding list",
	"McpServers/GetMcpBinding":                  "mcp-server binding show",
	"McpServers/CreateMcpBinding":               "mcp-server binding create",
	"McpServers/UpdateMcpBinding":               "mcp-server binding update",
	"McpServers/DeleteMcpBinding":               "mcp-server binding delete",
	"McpServers/CreateMcpBindingCredentialLink": "mcp-server binding credential-link",
	"McpServers/ListMcpTools":                   "mcp-tool list",
	"McpServers/GetMcpTool":                     "mcp-tool show",
	"McpServers/CallMcpTool":                    "mcp-tool call",
	"Personas/ListPersonas":                     "get personas",
	"Personas/GetPersona":                       "get persona",
	"Personas/CreatePersona":                    "apply Persona",
	"Personas/UpdatePersona":                    "apply Persona",
	"Personas/DuplicatePersona":                 "persona duplicate",
	"Personas/DeletePersona":                    "delete persona",
	"MockUsers/ListMockUsers":                   "mock-user list",
	"MockUsers/GetMockUser":                     "mock-user show",
	"MockUsers/CreateMockUser":                  "mock-user create",
	"MockUsers/UpdateMockUser":                  "mock-user update",
	"MockUsers/DuplicateMockUser":               "mock-user duplicate",
	"MockUsers/DeleteMockUser":                  "mock-user delete",
	"Channels/ListChannels":                     "channel list",
	"Channels/GetChannel":                       "channel show",
	"Channels/CreateChannel":                    "channel create",
	"Channels/UpdateChannel":                    "channel update",
	"Channels/DeleteChannel":                    "channel delete",
	"VoiceCatalog/ListSelectableVoices":         "voice list",
	"VoiceCatalog/ListVoiceCatalog":             "voice-catalog list",
	"VoiceCatalog/SetVoiceCuration":             "voice-catalog curate",
	"VoiceCatalog/SyncVoiceCatalog":             "voice-catalog sync",
	// The Secrets service, except IssueSecretIntakeGrant: no request or response carries a value.
	"Secrets/GetSecret":           "get secret",
	"Secrets/RevokeSecretVersion": "revoke secret",
}

// platformCommands are the commands of the lifecycle API. Desired state has one way in and one way
// out (ADR 0018): apply a resource, get a resource, and decide a promotion. Fleet administration
// keeps its own verbs until fleets and pools are resources too.
var platformCommands = []platformCommand{
	{"apply", buildApply},
	{"get", buildGet},
	{"delete", buildDelete},
	{"advance", buildAdvance},
	{"revoke", buildRevoke},
	{"approve", buildDecide("approve")},
	{"reject", buildDecide("reject")},
	{"cancel", buildDecide("cancel")},
	{"can-i", buildCanI},
	{"fleet create", buildFleetCreate},
	{"fleet list", buildFleetList},
	{"fleet events", buildFleetEvents},
	{"fleet rotate-credential", buildFleetRotate},
	{"fleet grant", buildFleetAccount(true)},
	{"fleet revoke", buildFleetAccount(false)},
	{"usage budget list", buildUsageBudgetList},
	{"usage budget set", buildUsageBudgetSet},
	{"usage budget clear", buildUsageBudgetClear},
	{"usage allowance show", buildUsageAllowanceShow},
	{"usage allowance set", buildUsageAllowanceSet},
	{"usage allowance suspend", buildUsageAllowanceSuspend},
	{"plan list", buildPlanList},
	{"plan show", buildPlanShow},
	{"plan create", buildPlanCreate},
	{"plan update", buildPlanUpdate},
	{"plan publish", buildPlanPublish},
	{"plan archive", buildPlanArchive},
	{"plan new-version", buildPlanNewVersion},
	{"billing focus", buildBillingFocus},
	{"billing subscribe", buildBillingSubscribe},
	{"billing change", buildBillingChange},
	{"billing cancel", buildBillingCancel},
	{"pool put", buildPoolPut},
	{"pool get", buildPoolGet},
	{"pool list", buildPoolList},
	{"pool delete", buildPoolDelete},
	{"agent update", buildAgentUpdate},
	{"agent duplicate", buildAgentDuplicate},
	{"model list", buildModelList},
	{"model show", buildModelShow},
	{"model archive", buildModelState("model archive", archiveModel)},
	{"model unarchive", buildModelState("model unarchive", unarchiveModel)},
	{"model credential-link", buildModelCredentialLink},
	{"prompt list", buildPromptList},
	{"prompt show", buildPromptShow},
	{"prompt versions", buildPromptVersions},
	{"prompt duplicate", buildPromptDuplicate},
	{"persona duplicate", buildPersonaDuplicate},
	{"mock-user list", buildMockUserList},
	{"mock-user show", buildMockUserShow},
	{"mock-user create", buildMockUserCreate},
	{"mock-user update", buildMockUserUpdate},
	{"mock-user duplicate", buildMockUserDuplicate},
	{"mock-user delete", buildMockUserDelete},
	{"channel list", buildChannelList},
	{"channel show", buildChannelShow},
	{"channel create", buildChannelCreate},
	{"channel update", buildChannelUpdate},
	{"channel delete", buildChannelDelete},
	{"voice list", buildVoiceList},
	{"voice-catalog list", buildVoiceCatalogList},
	{"voice-catalog curate", buildVoiceCatalogCurate},
	{"voice-catalog sync", buildVoiceCatalogSync},
	{"skill list", buildSkillList},
	{"skill show", buildSkillShow},
	{"skill versions", buildSkillVersions},
	{"skill duplicate", buildSkillDuplicate},
	{"mcp-server list", buildMcpServerList},
	{"mcp-server show", buildMcpServerShow},
	{"mcp-server update", buildMcpServerUpdate},
	{"mcp-server archive", buildMcpServerArchive},
	{"mcp-server unarchive", buildMcpServerUnarchive},
	{"mcp-server sync-tools", buildMcpServerSyncTools},
	{"mcp-server check-health", buildMcpServerCheckHealth},
	{"mcp-server binding list", buildMcpBindingList},
	{"mcp-server binding show", buildMcpBindingShow},
	{"mcp-server binding create", buildMcpBindingCreate},
	{"mcp-server binding update", buildMcpBindingUpdate},
	{"mcp-server binding delete", buildMcpBindingDelete},
	{"mcp-server binding credential-link", buildMcpBindingCredentialLink},
	{"mcp-tool list", buildMcpToolList},
	{"mcp-tool show", buildMcpToolShow},
	{"mcp-tool call", buildMcpToolCall},
	// The intake takes the value over HTTP, from a variable or a file, and so is no RPC of the Control API.
	{"model set-credential", buildModelSetCredential},
	{"model remove-credential", buildModelRemoveCredential},
	{"mcp-server binding set-credential", buildMcpBindingSetCredential},
	{"mcp-server binding remove-credential", buildMcpBindingRemoveCredential},
}

func runPlatformCommand(ctx context.Context, invoke platformInvocation, stdout io.Writer, getenv func(string) string, explicit string, d deps) error {
	opened, ctx, cancel, err := openSession(ctx, getenv, explicit, d)
	if err != nil {
		return err
	}
	defer cancel()
	defer opened.closeAll()
	conn := opened.conn
	clients := platformClients{
		Accounts: controlplanev1.NewAccountsClient(conn), Agents: controlplanev1.NewAgentsClient(conn),
		Deployments: controlplanev1.NewDeploymentsClient(conn), Rollouts: controlplanev1.NewAgentRolloutsClient(conn), Permissions: controlplanev1.NewPermissionsClient(conn), Audit: controlplanev1.NewAuditClient(conn), Promotions: controlplanev1.NewPromotionsClient(conn),
		Fleets: controlplanev1.NewFleetsClient(conn), FleetEvents: controlplanev1.NewFleetEventsClient(conn), AccountFleets: controlplanev1.NewAccountFleetsClient(conn),
		Models: controlplanev1.NewModelsClient(conn), Prompts: controlplanev1.NewPromptsClient(conn), Skills: controlplanev1.NewSkillsClient(conn), McpServers: controlplanev1.NewMcpServersClient(conn), Personas: controlplanev1.NewPersonasClient(conn), MockUsers: controlplanev1.NewMockUsersClient(conn), Channels: controlplanev1.NewChannelsClient(conn), Voices: controlplanev1.NewVoiceCatalogClient(conn), Usage: controlplanev1.NewUsageClient(conn), UsageAdmin: controlplanev1.NewUsageAdminClient(conn), Plans: controlplanev1.NewPlanAdminClient(conn), Billing: controlplanev1.NewBillingClient(conn), Secrets: controlplanev1.NewSecretsClient(conn), Intake: newIntakeClient(opened), Getenv: getenv,
	}
	if err := invoke(ctx, clients, stdout); err != nil {
		return apiError(err)
	}
	return nil
}

// ---- shared helpers -------------------------------------------------------------------------------

const accountUsage = "account id; default: your active account (robotelos account use)"

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// errAgentNotFound marks the error of agentOf for a name that no agent of the account has.
var errAgentNotFound = errors.New("was not found in this account")

// errNoActiveAccount is the user having no active account while no --account was given. robotelos test run maps it to a usage error.
var errNoActiveAccount = errors.New("no account selected: pass --account or run `robotelos account use <account-id>`")

// accountOf returns the account a command acts in: the flag, or the caller's active account.
func accountOf(ctx context.Context, c platformClients, flagValue string) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}
	user, err := c.Accounts.GetCurrentUser(ctx, &controlplanev1.GetCurrentUserRequest{})
	if err != nil {
		return "", err
	}
	if user.GetActiveAccountId() == "" {
		return "", errNoActiveAccount
	}
	return user.GetActiveAccountId(), nil
}

// agentOf resolves an agent given by name or id.
func agentOf(ctx context.Context, c platformClients, account, ref string) (string, error) {
	if uuidPattern.MatchString(ref) {
		return ref, nil
	}
	a, err := agentByName(ctx, c, account, ref)
	if err != nil {
		return "", err
	}
	return a.GetId(), nil
}

// agentByName returns the agent of that exact name.
func agentByName(ctx context.Context, c platformClients, account, ref string) (*controlplanev1.Agent, error) {
	agentsOf, err := allPages(ctx, func(ctx context.Context, token string) (pageResult[*controlplanev1.Agent], error) {
		page, err := c.Agents.ListAgents(ctx, &controlplanev1.ListAgentsRequest{AccountId: account, PageSize: 100, PageToken: token})
		return pageResult[*controlplanev1.Agent]{page.GetAgents(), page.GetNextPageToken(), page.GetTotalSize()}, err
	})
	if err != nil {
		return nil, err
	}
	for _, a := range agentsOf {
		if a.GetName() == ref {
			return a, nil
		}
	}
	return nil, fmt.Errorf("agent %q %w", ref, errAgentNotFound)
}

func versionArg(s string) (int32, error) {
	n, err := strconv.ParseInt(s, 10, 32)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("version must be a positive number, got %q", s)
	}
	return int32(n), nil
}

func table(w io.Writer, header string, rows func(*tabwriter.Writer)) error {
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(t, header)
	rows(t)
	return t.Flush()
}

func short(s string) string {
	if len(s) > 19 && strings.HasPrefix(s, "sha256:") {
		return s[:19]
	}
	return s
}

func agentLine(w io.Writer, a *controlplanev1.Agent) error {
	_, err := fmt.Fprintf(w, "%s  %s  current release: %s\n", a.GetId(), a.GetName(), orDash(a.GetCurrentReleaseId()))
	return err
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// ---- agent file ---------------------------------------------------------------------------------------

// agentServer is one MCP server pin of an agent file.
type agentServer struct {
	Server  string   `yaml:"server"`
	Version string   `yaml:"version"`
	Tools   []string `yaml:"tools"`
}

// agentCapability says which tool of the agent carries out a product capability.
type agentCapability struct {
	Capability string `yaml:"capability"`
	// Server is the id or the name of one of spec.servers; Tool is one of its tools.
	Server string            `yaml:"server"`
	Tool   string            `yaml:"tool"`
	Access string            `yaml:"access,omitempty"`
	Input  map[string]string `yaml:"input,omitempty"`
	Output map[string]string `yaml:"output,omitempty"`
}

// agentFile is the declarative form of an agent, as `robotelos apply -f` reads it.
type agentFile struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	Metadata   struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
		Category    string `yaml:"category"`
		// Scope is team (the default) or personal; it is read when the agent is created and never changes.
		Scope string `yaml:"scope"`
	} `yaml:"metadata"`
	Spec struct {
		Model           string   `yaml:"model"`
		Prompt          string   `yaml:"prompt"`
		Personality     string   `yaml:"personality"`
		Temperature     *float64 `yaml:"temperature"`
		MaxSteps        *int32   `yaml:"maxSteps"`
		MaxOutputTokens *int32   `yaml:"maxOutputTokens"`
		ExecutionType   string   `yaml:"executionType"`
		Strategy        *string  `yaml:"strategy"`
		Skills          []string `yaml:"skills"`
		// Servers pin the MCP servers the agent uses: the server (id or name), optionally the version of it (an id; the
		// current one when empty) and the names of the tools used from its catalog.
		Servers []agentServer `yaml:"servers"`
		// Capabilities are the product capabilities that tools of the servers carry out (ADR 0058).
		Capabilities    []agentCapability `yaml:"capabilities"`
		SubAgents       []string          `yaml:"subAgents"`
		InterruptOn     map[string]any    `yaml:"interruptOn"`
		RuntimeBehavior map[string]any    `yaml:"runtimeBehavior"`
		VoiceSettings   map[string]any    `yaml:"voiceSettings"`
	} `yaml:"spec"`
	// Status is what `get agent -o yaml` writes for people to read; apply ignores it.
	Status any `yaml:"status"`
}

func loadAgentFile(path string) (*agentFile, *controlplanev1.AgentSpec, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", path, err)
	}
	return parseAgent(path, raw)
}

// parseAgent reads one agent document strictly: unknown fields are errors.
func parseAgent(path string, raw []byte) (*agentFile, *controlplanev1.AgentSpec, error) {
	var f agentFile
	dec := yaml.NewDecoder(strings.NewReader(string(raw)))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return nil, nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if f.Kind != "" && f.Kind != "Agent" {
		return nil, nil, fmt.Errorf("%s: kind must be Agent, got %q", path, f.Kind)
	}
	if f.Metadata.Name == "" {
		return nil, nil, fmt.Errorf("%s: metadata.name is required", path)
	}
	spec := &controlplanev1.AgentSpec{
		ModelVersionId: f.Spec.Model, PromptVersionId: f.Spec.Prompt, PersonalityVersionId: f.Spec.Personality,
		Temperature: f.Spec.Temperature, MaxSteps: f.Spec.MaxSteps, MaxOutputTokens: f.Spec.MaxOutputTokens, ExecutionType: f.Spec.ExecutionType,
		SkillVersionIds: f.Spec.Skills, SubAgentReleaseIds: f.Spec.SubAgents,
	}
	if s := f.Spec.Strategy; s != nil {
		switch *s {
		case "goal_task":
			spec.Strategy = new(controlplanev1.AgentStrategy_AGENT_STRATEGY_GOAL_TASK)
		case "react":
			spec.Strategy = new(controlplanev1.AgentStrategy_AGENT_STRATEGY_REACT)
		default:
			return nil, nil, fmt.Errorf("%s: spec.strategy must be goal_task or react, got %q", path, *s)
		}
	}
	for _, p := range f.Spec.Servers {
		if p.Server == "" {
			return nil, nil, fmt.Errorf("%s: spec.servers: every entry names a server", path)
		}
		spec.McpServers = append(spec.McpServers, &controlplanev1.McpServerPin{ServerId: p.Server, ServerVersionId: p.Version, Tools: p.Tools})
	}
	for _, c := range f.Spec.Capabilities {
		if c.Capability == "" || c.Server == "" || c.Tool == "" {
			return nil, nil, fmt.Errorf("%s: spec.capabilities: every entry names a capability, a server and a tool", path)
		}
		spec.Capabilities = append(spec.Capabilities, &controlplanev1.AgentCapability{
			Capability: c.Capability, ServerId: c.Server, Tool: c.Tool, Access: c.Access, Input: c.Input, Output: c.Output,
		})
	}
	for field, m := range map[string]map[string]any{"interruptOn": f.Spec.InterruptOn, "runtimeBehavior": f.Spec.RuntimeBehavior, "voiceSettings": f.Spec.VoiceSettings} {
		if len(m) == 0 {
			continue
		}
		s, err := structpb.NewStruct(m)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: spec.%s: %w", path, field, err)
		}
		switch field {
		case "interruptOn":
			spec.InterruptOn = s
		case "runtimeBehavior":
			spec.RuntimeBehavior = s
		default:
			spec.VoiceSettings = s
		}
	}
	return &f, spec, nil
}

// ---- agents -----------------------------------------------------------------------------------------------

// ---- environments, deployments, evaluations -----------------------------------------------------------

func deploymentLine(w io.Writer, d *controlplanev1.Deployment) error {
	_, err := fmt.Fprintf(w, "%s %s v%d generation %d  %s  %s\n", d.GetEnvironment(), d.GetKind(), d.GetVersion(), d.GetGeneration(), d.GetStatus(), short(d.GetDigest()))
	return err
}

// ---- promotions --------------------------------------------------------------------------------------------------

func promotionLine(w io.Writer, p *controlplanev1.Promotion) error {
	state := p.GetState()
	if state == "awaiting_approval" && p.GetApprovalsNeeded() > 1 {
		state += fmt.Sprintf(" (%d of %d approvals)", p.GetApprovals(), p.GetApprovalsNeeded())
	}
	_, err := fmt.Fprintf(w, "%s  v%d %s -> %s  %s  %s\n", p.GetId(), p.GetVersion(), p.GetFromEnvironment(), p.GetToEnvironment(), state, short(p.GetDigest()))
	if err == nil && p.GetFailureReason() != "" {
		_, err = fmt.Fprintf(w, "  reason: %s\n", p.GetFailureReason())
	}
	return err
}

// ---- fleets and pools (platform administrators) --------------------------------------------------------------------

func buildFleetCreate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var class string
	output := commandOutput(cmd, "fleet create <name> --class nonprod|prod [-o text|json]", 1)
	{
		f := cmd.Flags()
		f.StringVar(&class, "class", "", "nonprod (serves dev and stg) or prod")
	}
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if class == "" {
			return nil, errors.New("--class is required")
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			r, err := c.Fleets.CreateFleet(ctx, &controlplanev1.CreateFleetRequest{Name: positional[0], FleetClass: class})
			if err != nil {
				return err
			}
			return emit(stdout, format, r, func(w io.Writer) error {
				_, err := fmt.Fprintf(w, "fleet %s (%s) created: %s\ncredential (shown once, store it in a secret): %s\n", r.GetFleet().GetName(), r.GetFleet().GetFleetClass(), r.GetFleet().GetId(), r.GetCredential())
				return err
			})
		}, nil
	}
}

func buildFleetList(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "fleet list [-o text|json]", 0)
	return func(_ []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			list, err := c.Fleets.ListFleets(ctx, &controlplanev1.ListFleetsRequest{})
			if err != nil {
				return err
			}
			return emit(stdout, format, list, func(w io.Writer) error { return writeFleets(w, list.GetFleets(), true) })
		}, nil
	}
}

func buildFleetRotate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "fleet rotate-credential <fleet-id> [-o text|json]", 1)
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			r, err := c.Fleets.RotateFleetCredential(ctx, &controlplanev1.RotateFleetCredentialRequest{FleetId: positional[0]})
			if err != nil {
				return err
			}
			return emit(stdout, format, r, func(w io.Writer) error {
				_, err := fmt.Fprintf(w, "new credential (shown once; the old one no longer works): %s\n", r.GetCredential())
				return err
			})
		}, nil
	}
}

func buildFleetAccount(grant bool) commandBuilder[platformInvocation] {
	verb := map[bool]string{true: "grant", false: "revoke"}[grant]
	return func(cmd *cobra.Command) argumentBuilder[platformInvocation] {
		output := commandOutput(cmd, "fleet "+verb+" <fleet-id> <account-id> [-o text|json]", 2)
		return func(positional []string) (platformInvocation, error) {
			format, err := output()
			if err != nil {
				return nil, err
			}
			return func(ctx context.Context, c platformClients, stdout io.Writer) error {
				req := &controlplanev1.FleetAccountRequest{FleetId: positional[0], AccountId: positional[1]}
				var resp *controlplanev1.FleetAccountResponse
				var err error
				if grant {
					resp, err = c.Fleets.GrantFleetAccount(ctx, req)
				} else {
					resp, err = c.Fleets.RevokeFleetAccount(ctx, req)
				}
				if err != nil {
					return err
				}
				return emit(stdout, format, resp, func(w io.Writer) error {
					_, err := fmt.Fprintf(w, "fleet %s: %s account %s\n", positional[0], verb, positional[1])
					return err
				})
			}, nil
		}
	}
}

// poolFile is the declarative form of a runtime pool.
type poolFile struct {
	Profile  map[string]any `yaml:"profile"`
	Replicas struct {
		Min int32 `yaml:"min"`
		Max int32 `yaml:"max"`
	} `yaml:"replicas"`
	Placement map[string]any `yaml:"placement"`
}

func buildPoolPut(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var file string
	output := commandOutput(cmd, "pool put <fleet-id> <name> -f pool.yaml [-o text|json]", 2)
	{
		f := cmd.Flags()
		f.StringVarP(&file, "f", "f", "", "a pool file with profile, replicas {min,max} and optional placement")
	}
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if file == "" {
			return nil, errors.New("usage: robotelos pool put <fleet-id> <name> -f pool.yaml")
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", file, err)
		}
		var pf poolFile
		dec := yaml.NewDecoder(strings.NewReader(string(raw)))
		dec.KnownFields(true)
		if err := dec.Decode(&pf); err != nil {
			return nil, fmt.Errorf("parse %s: %w", file, err)
		}
		profile, err := structpb.NewStruct(pf.Profile)
		if err != nil {
			return nil, fmt.Errorf("%s: profile: %w", file, err)
		}
		var placement *structpb.Struct
		if len(pf.Placement) > 0 {
			if placement, err = structpb.NewStruct(pf.Placement); err != nil {
				return nil, fmt.Errorf("%s: placement: %w", file, err)
			}
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			p, err := c.Fleets.PutRuntimePool(ctx, &controlplanev1.PutRuntimePoolRequest{
				FleetId: positional[0], Name: positional[1], Profile: profile,
				ReplicasMin: pf.Replicas.Min, ReplicasMax: pf.Replicas.Max, Placement: placement,
			})
			if err != nil {
				return err
			}
			return emit(stdout, format, p, poolLine(p))
		}, nil
	}
}

func poolLine(p *controlplanev1.RuntimePool) func(io.Writer) error {
	return func(w io.Writer) error {
		_, err := fmt.Fprintf(w, "pool %s  generation %d (observed %d, in sync: %t)  replicas %d-%d (ready %d)  %s\n", p.GetName(), p.GetGeneration(), p.GetObservedGeneration(), p.GetInSync(), p.GetReplicasMin(), p.GetReplicasMax(), p.GetReadyReplicas(), p.GetState())
		return err
	}
}

func buildPoolGet(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "pool get <fleet-id> <name> [-o text|json]", 2)
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			p, err := c.Fleets.GetRuntimePool(ctx, &controlplanev1.RuntimePoolRequest{FleetId: positional[0], Name: positional[1]})
			if err != nil {
				return err
			}
			return emit(stdout, format, p, poolLine(p))
		}, nil
	}
}

func buildPoolList(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "pool list <fleet-id> [-o text|json]", 1)
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			list, err := c.Fleets.ListRuntimePools(ctx, &controlplanev1.ListRuntimePoolsRequest{FleetId: positional[0]})
			if err != nil {
				return err
			}
			return emit(stdout, format, list, func(w io.Writer) error {
				for _, p := range list.GetPools() {
					if err := poolLine(p)(w); err != nil {
						return err
					}
				}
				return nil
			})
		}, nil
	}
}

func buildPoolDelete(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "pool delete <fleet-id> <name> [-o text|json]", 2)
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			r, err := c.Fleets.DeleteRuntimePool(ctx, &controlplanev1.RuntimePoolRequest{FleetId: positional[0], Name: positional[1]})
			if err != nil {
				return err
			}
			return emit(stdout, format, r, func(w io.Writer) error {
				_, err := fmt.Fprintf(w, "pool %s marked for deletion; the fleet removes its infrastructure\n", positional[1])
				return err
			})
		}, nil
	}
}

// buildFleetEvents lists what one fleet reported, including what concerns the fleet itself (its pools and its connection).
// It is for the platform's administrators; an account reads the events about its own releases with get fleet-events.
func buildFleetEvents(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var page listFlags
	output := commandOutput(cmd, "fleet events <fleet-id> [--page-size N] [--page-token T] [--all] [-o text|json]", 1)
	page.registerPaging(cmd.Flags(), maxEventPageSize)
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		size, err := page.pageSizeOr(defaultEventPageSize)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			got, err := readPagesAdvice(page.all, page.token.value, eventsAdvice, func(token string) (pageResult[*controlplanev1.FleetEvent], error) {
				list, err := c.Fleets.ListFleetEventsOfFleet(ctx, &controlplanev1.ListFleetEventsOfFleetRequest{FleetId: positional[0], PageSize: size, PageToken: token})
				return pageResult[*controlplanev1.FleetEvent]{rows: list.GetEvents(), next: list.GetNextPageToken()}, err
			})
			if err != nil {
				return err
			}
			return emitFleetEvents(stdout, format, got)
		}, nil
	}
}

const (
	// defaultEventPageSize is the page of audit and fleet events when --page-size is not given.
	defaultEventPageSize = 50
	eventsAdvice         = "follow --page-token by hand"
)

// emitFleetEvents prints the pages read of a list of fleet events: the table and, when the list goes on, how to continue.
func emitFleetEvents(stdout io.Writer, format string, got pageResult[*controlplanev1.FleetEvent]) error {
	list := &controlplanev1.ListFleetEventsResponse{Events: got.rows, NextPageToken: got.next}
	return emit(stdout, format, list, func(w io.Writer) error {
		if err := writeFleetEvents(w, list.GetEvents()); err != nil {
			return err
		}
		return pageFooterNoTotal(w, len(list.GetEvents()), list.GetNextPageToken())
	})
}

func writeFleetEvents(w io.Writer, events []*controlplanev1.FleetEvent) error {
	return table(w, "TIME\tKIND\tRELEASE\tGEN\tPHASE\tMESSAGE", func(t *tabwriter.Writer) {
		for _, e := range events {
			release := "-"
			if e.GetAgentId() != "" {
				release = shortID(e.GetAgentId()) + "/" + e.GetEnvironment()
			}
			phase := orDash(e.GetPhase())
			if e.GetCandidateDigest() != "" {
				phase += fmt.Sprintf(" (+%d%%)", e.GetCandidatePercent())
			}
			_, _ = fmt.Fprintf(t, "%s\t%s\t%s\t%d\t%s\t%s\n", formatTime(e.GetCreateTime()), e.GetKind(), release, e.GetGeneration(), phase, e.GetMessage())
		}
	})
}

// writeFleets prints fleets with whether each is connected and what it reports. withID adds the id, which the platform's
// administrators need to grant and rotate; an account's view has no use for it.
func writeFleets(w io.Writer, fleets []*controlplanev1.Fleet, withID bool) error {
	header := "NAME\tCLASS\tSTATUS\tCONNECTED\tLAST SEEN\tAGENT\tRELEASES\tPOOLS READY"
	if withID {
		header = "ID\t" + header
	}
	return table(w, header, func(t *tabwriter.Writer) {
		for _, f := range fleets {
			o := f.GetObservation()
			connected, seen := "no", "never"
			if o.GetConnected() {
				connected = "yes"
			}
			if o.GetLastSeenTime() != nil {
				seen = o.GetLastSeenTime().AsTime().UTC().Format(time.RFC3339)
			}
			phases := make([]string, 0, len(o.GetReleasesByPhase()))
			for phase, n := range o.GetReleasesByPhase() {
				phases = append(phases, fmt.Sprintf("%s=%d", phase, n))
			}
			sort.Strings(phases)
			releases := "-"
			if len(phases) > 0 {
				releases = strings.Join(phases, ",")
			}
			row := fmt.Sprintf("%s\t%s\t%s\t%s\t%s\t%s\t%s\t%d/%d", f.GetName(), f.GetFleetClass(), f.GetStatus(), connected, seen, o.GetAgentVersion(), releases, o.GetPoolsReady(), o.GetPools())
			if withID {
				row = f.GetId() + "\t" + row
			}
			_, _ = fmt.Fprintln(t, row)
		}
	})
}
