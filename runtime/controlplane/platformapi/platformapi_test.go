//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/metering/meteringtest"
	"github.com/robotelos/robotelos/runtime/controlplane/billing"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/usage"

	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/auth"
	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"github.com/jackc/pgx/v5"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/controlplane/apiserver"
	"github.com/robotelos/robotelos/runtime/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/controlplane/fleets"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/fleetstatus"
	"github.com/robotelos/robotelos/runtime/controlplane/platformapi"
	"github.com/robotelos/robotelos/runtime/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"
	"github.com/robotelos/robotelos/runtime/internal/domain/delegation"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

const platformAdmin = "00000000-0000-0000-0000-00000000ad01"

type api struct {
	s             *stack.Stack
	conn          *grpc.ClientConn
	agents        controlplanev1.AgentsClient
	deploys       controlplanev1.DeploymentsClient
	rollouts      controlplanev1.AgentRolloutsClient
	promos        controlplanev1.PromotionsClient
	fleets        controlplanev1.FleetsClient
	models        controlplanev1.ModelsClient
	prompts       controlplanev1.PromptsClient
	accountFleets controlplanev1.AccountFleetsClient
	skills        controlplanev1.SkillsClient
	mcpServers    controlplanev1.McpServersClient
	voices        controlplanev1.VoiceCatalogClient
	plans         controlplanev1.PlanAdminClient
	billing       controlplanev1.BillingClient
	subs          *meteringtest.Subscriptions
	catalog       *meteringtest.Catalog
	server        *grpc.Server
	gateway       http.Handler
	tn            stack.Tenant
	maintain      string
	addr          string // where the gRPC server listens: the engine connects here, as it does in production
}

// as returns a context that authenticates as the user, the way a bearer token would.
func as(userID string) context.Context {
	return metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer user:"+userID)
}

// serverHook changes how the server authenticates and may add server options.
type serverHook = func(stack.Tenant, auth.AuthFunc) (auth.AuthFunc, []grpc.ServerOption)

// newAPI serves the API on a stack built with the given platform options.
func newAPI(t *testing.T, opts ...platformtest.Option) *api {
	t.Helper()
	return serveAPI(t, stack.New(t, opts...), nil)
}

// newAPIWith serves the API; with a delegation verifier it also accepts the engine's assertions, as the product does.
func newAPIWith(t *testing.T, delegated *delegation.Verifier, hooks ...serverHook) *api {
	t.Helper()
	return serveAPI(t, stack.New(t), delegated, hooks...)
}

func serveAPI(t *testing.T, s *stack.Stack, delegated *delegation.Verifier, hooks ...serverHook) *api {
	t.Helper()
	s.SetPlatformAdmin(platformAdmin)
	tenant := s.NewTenant() // before the server, so a hook can register something for exactly this account
	fleetSvc, err := fleets.New(s.Env.Control, func(id string) bool { return id == platformAdmin })
	if err != nil {
		t.Fatal(err)
	}
	authenticate := func(ctx context.Context) (context.Context, error) {
		token, err := auth.AuthFromMD(ctx, "bearer")
		if err != nil || !strings.HasPrefix(token, "user:") {
			return nil, status.Error(codes.Unauthenticated, "authentication required")
		}
		return apiidentity.WithPrincipal(ctx, apiidentity.Principal{UserID: strings.TrimPrefix(token, "user:")}), nil
	}
	var options []grpc.ServerOption
	for _, hook := range hooks {
		var more []grpc.ServerOption
		authenticate, more = hook(tenant, authenticate)
		options = append(options, more...)
	}
	if delegated != nil {
		var more []grpc.ServerOption
		authenticate, more = apiserver.Delegated(authenticate, delegated)
		options = append(options, more...)
	}
	server := apiserver.New(authenticate, controlplanev1.UnimplementedAccountsServer{}, slog.New(slog.NewTextHandler(io.Discard, nil)), options...)
	accountFleets, err := fleetstatus.New(s.Env.App)
	if err != nil {
		t.Fatal(err)
	}
	usageSvc, err := usage.NewService(s.Env.App, s.Env.Control, meteringtest.NewMeter(), func(id string) bool { return id == platformAdmin })
	if err != nil {
		t.Fatal(err)
	}
	catalog := meteringtest.NewCatalog()
	plansSvc, err := billing.NewService(catalog, func(id string) bool { return id == platformAdmin })
	if err != nil {
		t.Fatal(err)
	}
	subs := meteringtest.NewSubscriptions()
	invoices := meteringtest.NewInvoices(
		billing.Invoice{ID: "g", Number: "GATHER-1", Status: "gathering", Currency: "EUR", Total: "49", Lines: []billing.InvoiceLine{{Name: "Base", Quantity: "1", Total: "49"}}},
		billing.Invoice{ID: "i1", Number: "INV-1", Status: "paid", Currency: "EUR", Total: "49", PeriodFrom: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), PeriodTo: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
			Lines: []billing.InvoiceLine{{Kind: "fee", Name: "Base", Quantity: "1", Total: "49"}}},
	)
	billingSvc, err := billing.NewSubscriptions(billing.SubscriptionsConfig{
		Plans: catalog, Store: subs, Invoices: invoices,
		Authorize: func(ctx context.Context, actor core.Actor, perm core.Permission) error {
			return core.InTx(ctx, s.Env.App, actor, perm, func(context.Context, pgx.Tx) error { return nil })
		},
		EnsureCustomer: func(context.Context, string) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	platformapi.Services{Billing: billingSvc, Plans: plansSvc, Usage: usageSvc, Agents: s.Agents, Deploy: s.Deploy, Audit: s.Audit, Fleets: fleetSvc, AccountFleets: accountFleets, Models: s.Models, Prompts: s.Prompts, Skills: s.Skills, McpServers: s.McpServers, TestFixtures: s.TestFixtures, Channels: s.Channels, VoiceCatalog: s.VoiceCatalog, CredentialLinks: s.Intake}.Register(server)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	mux := runtime.NewServeMux(apiserver.GatewayOptions()...)
	for _, register := range []func(context.Context, *runtime.ServeMux, *grpc.ClientConn) error{
		controlplanev1.RegisterAgentsHandler, controlplanev1.RegisterDeploymentsHandler, controlplanev1.RegisterAuditHandler, controlplanev1.RegisterPermissionsHandler, controlplanev1.RegisterAgentRolloutsHandler, controlplanev1.RegisterPromotionsHandler, controlplanev1.RegisterFleetsHandler, controlplanev1.RegisterAccountFleetsHandler, controlplanev1.RegisterModelsHandler, controlplanev1.RegisterPromptsHandler, controlplanev1.RegisterSkillsHandler, controlplanev1.RegisterMcpServersHandler, controlplanev1.RegisterPersonasHandler, controlplanev1.RegisterMockUsersHandler, controlplanev1.RegisterChannelsHandler, controlplanev1.RegisterVoiceCatalogHandler, controlplanev1.RegisterPlanAdminHandler, controlplanev1.RegisterBillingHandler,
	} {
		if err := register(context.Background(), mux, conn); err != nil {
			t.Fatal(err)
		}
	}
	return &api{
		s: s, conn: conn, addr: listener.Addr().String(), tn: tenant,
		agents: controlplanev1.NewAgentsClient(conn), deploys: controlplanev1.NewDeploymentsClient(conn), rollouts: controlplanev1.NewAgentRolloutsClient(conn),
		promos: controlplanev1.NewPromotionsClient(conn), fleets: controlplanev1.NewFleetsClient(conn), accountFleets: controlplanev1.NewAccountFleetsClient(conn), models: controlplanev1.NewModelsClient(conn), prompts: controlplanev1.NewPromptsClient(conn), skills: controlplanev1.NewSkillsClient(conn), mcpServers: controlplanev1.NewMcpServersClient(conn), voices: controlplanev1.NewVoiceCatalogClient(conn), plans: controlplanev1.NewPlanAdminClient(conn), billing: controlplanev1.NewBillingClient(conn), subs: subs, catalog: catalog, server: server, gateway: mux,
	}
}

func (a *api) spec() *controlplanev1.AgentSpec {
	return &controlplanev1.AgentSpec{
		ModelVersionId: a.tn.Deps.ModelVersionID, PromptVersionId: a.tn.Deps.PromptVersionID,
		SkillVersionIds: []string{a.tn.Deps.SkillVersionID}, McpServers: []*controlplanev1.McpServerPin{{ServerId: a.tn.Deps.ServerID, ServerVersionId: a.tn.Deps.ServerVersionID, Tools: []string{a.tn.Deps.ToolName}}},
	}
}

func code(err error) codes.Code { return status.Code(err) }

func TestTheWholeLifecycleOverTheAPI(t *testing.T) {
	a := newAPI(t)
	owner, dev := a.tn.Owner.UserID, a.tn.Developer.UserID
	acct := a.tn.Account.ID

	created, err := a.agents.CreateAgent(as(dev), &controlplanev1.CreateAgentRequest{AccountId: acct, Name: "support", Description: "first line", Spec: a.spec()})
	if err != nil {
		t.Fatalf("CreateAgent: %v", err)
	}
	if created.GetReceipt() != nil {
		t.Fatalf("direct human CreateAgent unexpectedly created a command receipt: %+v", created.GetReceipt())
	}
	agent, draft := created.GetAgent(), created.GetDraft()

	// Editing: a stale revision is refused with ABORTED; the same content again changes nothing.
	spec := draft.GetSpec()
	temp := 0.2
	spec.Temperature = &temp
	updated, err := a.agents.UpdateAgentDraft(as(dev), &controlplanev1.UpdateAgentDraftRequest{AccountId: acct, AgentId: agent.GetId(), ExpectedRevision: draft.GetRevision(), Spec: spec})
	if err != nil {
		t.Fatalf("UpdateAgentDraft: %v", err)
	}
	if _, err := a.agents.UpdateAgentDraft(as(dev), &controlplanev1.UpdateAgentDraftRequest{AccountId: acct, AgentId: agent.GetId(), ExpectedRevision: draft.GetRevision(), Spec: &controlplanev1.AgentSpec{ModelVersionId: spec.GetModelVersionId(), Temperature: ptr(0.9)}}); code(err) != codes.Aborted {
		t.Fatalf("a stale update = %v, want ABORTED", err)
	}
	same, err := a.agents.UpdateAgentDraft(as(dev), &controlplanev1.UpdateAgentDraftRequest{AccountId: acct, AgentId: agent.GetId(), ExpectedRevision: updated.GetRevision(), Spec: updated.GetSpec()})
	if err != nil || same.GetRevision() != updated.GetRevision() {
		t.Fatalf("an identical update = %+v, %v", same, err)
	}

	// Versioning: immutable release with a verifiable digest.
	v, err := a.agents.CreateAgentRelease(as(dev), &controlplanev1.CreateAgentReleaseRequest{AccountId: acct, AgentId: agent.GetId(), ExpectedRevision: updated.GetRevision()})
	if err != nil || v.GetNumber() != 1 || !strings.HasPrefix(v.GetDigest(), "sha256:") {
		t.Fatalf("CreateAgentRelease = %+v, %v", v, err)
	}
	rel, err := a.agents.GetAgentRelease(as(dev), &controlplanev1.GetAgentReleaseRequest{AccountId: acct, AgentId: agent.GetId(), Version: 1})
	if err != nil || !strings.Contains(rel.GetArtifact(), "You are a helpful assistant.") {
		t.Fatalf("GetAgentRelease = %v", err)
	}

	// Deployment to dev, production refused for a direct deploy.
	dep, err := a.deploys.DeployAgentRelease(as(dev), &controlplanev1.DeployAgentReleaseRequest{AccountId: acct, AgentId: agent.GetId(), Environment: "dev", Version: 1})
	if err != nil || dep.GetGeneration() != 1 {
		t.Fatalf("DeployAgentRelease = %+v, %v", dep, err)
	}
	if _, err := a.deploys.DeployAgentRelease(as(dev), &controlplanev1.DeployAgentReleaseRequest{AccountId: acct, AgentId: agent.GetId(), Environment: "prod", Version: 1}); code(err) != codes.FailedPrecondition {
		t.Fatalf("a direct deploy to prod = %v, want FAILED_PRECONDITION", err)
	}
	st, err := a.deploys.GetDeploymentStatus(as(dev), &controlplanev1.GetDeploymentStatusRequest{AccountId: acct, AgentId: agent.GetId(), Environment: "dev"})
	if err != nil || st.GetPhase() != "Accepted" || st.GetDesiredGeneration() != 1 || st.GetDigest() != v.GetDigest() {
		t.Fatalf("status = %+v, %v", st, err)
	}

	// Promotion: evidence, request, approval by someone else.
	if _, err := a.deploys.RecordEvaluation(as(dev), &controlplanev1.RecordEvaluationRequest{AccountId: acct, AgentId: agent.GetId(), Environment: "dev", Version: 1, Name: "smoke", Passed: true}); err != nil {
		t.Fatal(err)
	}
	p, err := a.promos.RequestPromotion(as(dev), &controlplanev1.RequestPromotionRequest{AccountId: acct, AgentId: agent.GetId(), Version: 1, FromEnvironment: "dev", ToEnvironment: "prod"})
	if err != nil || p.GetState() != "awaiting_approval" {
		t.Fatalf("RequestPromotion = %+v, %v", p, err)
	}
	if _, err := a.promos.ApprovePromotion(as(dev), &controlplanev1.DecidePromotionRequest{AccountId: acct, PromotionId: p.GetId()}); code(err) != codes.PermissionDenied {
		t.Fatalf("approval by a developer = %v, want PERMISSION_DENIED", err)
	}
	done, err := a.promos.ApprovePromotion(as(a.tn.Maintainer.UserID), &controlplanev1.DecidePromotionRequest{AccountId: acct, PromotionId: p.GetId(), Comment: "ok"})
	if err != nil || done.GetState() != "applying" {
		t.Fatalf("ApprovePromotion = %+v, %v", done, err)
	}
	hist, err := a.deploys.ListDeployments(as(owner), &controlplanev1.ListDeploymentsRequest{AccountId: acct, AgentId: agent.GetId(), Environment: "prod"})
	if err != nil || len(hist.GetDeployments()) != 1 || hist.GetDeployments()[0].GetDigest() != v.GetDigest() {
		t.Fatalf("prod history = %+v, %v", hist, err)
	}
}

func TestCreateAgentReceiptIsAtomicIdempotentAndReauthorized(t *testing.T) {
	a := newAPI(t)
	ctx := as(a.tn.Developer.UserID)
	request := &controlplanev1.CreateAgentRequest{
		AccountId: a.tn.Account.ID, Name: "receipt-agent", Description: "initial", Spec: a.spec(),
		CommandId: "4ab607e0-2957-4ce2-84ee-48b5636e8d1b",
	}

	created, err := a.agents.CreateAgent(ctx, request)
	if err != nil {
		t.Fatalf("CreateAgent: %v", err)
	}
	if created.GetReceipt() == nil || created.GetReceipt().GetCommandId() != request.GetCommandId() ||
		created.GetReceipt().GetAgentId() != created.GetAgent().GetId() || !strings.HasPrefix(created.GetReceipt().GetPayloadDigest(), "sha256:") {
		t.Fatalf("CreateAgent receipt = %+v, want a digest and the created agent id", created.GetReceipt())
	}
	read, err := a.agents.GetAgent(ctx, &controlplanev1.GetAgentRequest{AccountId: request.GetAccountId(), AgentId: created.GetAgent().GetId()})
	if err != nil || read.GetId() != created.GetReceipt().GetAgentId() {
		t.Fatalf("independent GetAgent read = %+v, %v", read, err)
	}

	replayed, err := a.agents.CreateAgent(ctx, request)
	if err != nil || replayed.GetAgent().GetId() != created.GetAgent().GetId() ||
		replayed.GetDraft().GetAgentId() != created.GetDraft().GetAgentId() ||
		replayed.GetReceipt().GetPayloadDigest() != created.GetReceipt().GetPayloadDigest() {
		t.Fatalf("same CreateAgent command replay = %+v, %v", replayed, err)
	}
	caseVariant := proto.Clone(request).(*controlplanev1.CreateAgentRequest)
	caseVariant.CommandId = strings.ToUpper(request.GetCommandId())
	replayed, err = a.agents.CreateAgent(ctx, caseVariant)
	if err != nil || replayed.GetAgent().GetId() != created.GetAgent().GetId() || replayed.GetReceipt().GetCommandId() != request.GetCommandId() {
		t.Fatalf("UUID case-variant replay = %+v, %v", replayed, err)
	}
	changed := proto.Clone(request).(*controlplanev1.CreateAgentRequest)
	changed.Description = "changed payload"
	if _, err := a.agents.CreateAgent(ctx, changed); code(err) != codes.Aborted {
		t.Fatalf("same command id with changed payload = %v, want ABORTED (the platform maps a conflict to it)", err)
	}

	// Losing agents.read after creation must make a receipt replay fail closed.
	a.s.Env.Exec(`DELETE FROM role_permissions WHERE role = 'developer' AND permission = 'agents.read'`)
	if _, err := a.agents.CreateAgent(ctx, request); code(err) != codes.PermissionDenied {
		t.Fatalf("replay after read permission was revoked = %v, want PERMISSION_DENIED", err)
	}
	a.s.Env.Exec(`INSERT INTO role_permissions (role, permission) VALUES ('developer', 'agents.read') ON CONFLICT DO NOTHING`)
}

func TestCreateAgentReceiptSerializesConcurrentRetriesAndDoesNotRecordFailures(t *testing.T) {
	a := newAPI(t)
	ctx := as(a.tn.Developer.UserID)
	request := &controlplanev1.CreateAgentRequest{
		AccountId: a.tn.Account.ID, Name: "concurrent-receipt-agent", Spec: a.spec(),
		CommandId: "84d5f165-98c7-4d8f-9d4a-17e37a8202df",
	}
	const callers = 8
	responses := make([]*controlplanev1.CreateAgentResponse, callers)
	errorsByCall := make([]error, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			retry := proto.Clone(request).(*controlplanev1.CreateAgentRequest)
			if i%2 == 1 {
				retry.CommandId = strings.ToUpper(request.GetCommandId())
			}
			responses[i], errorsByCall[i] = a.agents.CreateAgent(ctx, retry)
		}(i)
	}
	wg.Wait()
	for i, err := range errorsByCall {
		if err != nil {
			t.Fatalf("concurrent CreateAgent call %d: %v", i, err)
		}
		if responses[i].GetReceipt() == nil || responses[i].GetAgent().GetId() != responses[0].GetAgent().GetId() {
			t.Fatalf("concurrent CreateAgent call %d returned a different result: %+v", i, responses[i])
		}
	}
	if n := a.s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = $2`, a.tn.Account.ID, request.GetName()); n != 1 {
		t.Fatalf("concurrent retries created %d agents, want one", n)
	}

	failed := &controlplanev1.CreateAgentRequest{
		AccountId: a.tn.Account.ID, Name: "concurrent-receipt-agent", Spec: a.spec(),
		CommandId: "2263da9e-9a01-4ef3-b3e0-21d33b0348c9",
	}
	if _, err := a.agents.CreateAgent(ctx, failed); code(err) != codes.Aborted {
		t.Fatalf("create that fails on a duplicate name = %v, want ABORTED (the platform maps a conflict to it)", err)
	}
	if n := a.s.Env.Count(`SELECT count(*) FROM agent_create_command_receipts WHERE account_id = $1 AND subject_user_id = $2 AND command_id = $3`, a.tn.Account.ID, a.tn.Developer.UserID, failed.GetCommandId()); n != 0 {
		t.Fatalf("failed create left %d false receipts", n)
	}

	// Force the final receipt write to fail after the agent, draft, audit, and outbox writes have run.
	const rollbackCommand = "86bd249f-7a35-4f85-a683-f3308a1b22c5"
	a.s.Env.Exec(`CREATE OR REPLACE FUNCTION reject_test_create_receipt() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN IF NEW.command_id = '` + rollbackCommand + `'::uuid THEN RAISE EXCEPTION 'injected receipt write failure'; END IF; RETURN NEW; END $$`)
	a.s.Env.Exec(`CREATE TRIGGER reject_test_create_receipt BEFORE INSERT ON agent_create_command_receipts FOR EACH ROW EXECUTE FUNCTION reject_test_create_receipt()`)
	t.Cleanup(func() {
		a.s.Env.Exec(`DROP TRIGGER IF EXISTS reject_test_create_receipt ON agent_create_command_receipts`)
		a.s.Env.Exec(`DROP FUNCTION IF EXISTS reject_test_create_receipt()`)
	})
	rolledBack := &controlplanev1.CreateAgentRequest{
		AccountId: a.tn.Account.ID, Name: "receipt-rollback-agent", Spec: a.spec(), CommandId: rollbackCommand,
	}
	if _, err := a.agents.CreateAgent(ctx, rolledBack); err == nil {
		t.Fatal("CreateAgent succeeded after the receipt write was forced to fail")
	}
	for name, query := range map[string]string{
		"agent":   `SELECT count(*) FROM agents WHERE account_id = $1 AND name = 'receipt-rollback-agent'`,
		"receipt": `SELECT count(*) FROM agent_create_command_receipts WHERE account_id = $1 AND command_id = $2`,
		"outbox":  `SELECT count(*) FROM outbox_events WHERE account_id = $1 AND event_type = 'agent.created' AND payload->>'name' = 'receipt-rollback-agent'`,
		"audit":   `SELECT count(*) FROM audit_events WHERE account_id = $1 AND action = 'agent.create' AND detail->>'name' = 'receipt-rollback-agent'`,
	} {
		var n int64
		if name == "receipt" {
			n = a.s.Env.Count(query, a.tn.Account.ID, rollbackCommand)
		} else {
			n = a.s.Env.Count(query, a.tn.Account.ID)
		}
		if n != 0 {
			t.Errorf("receipt-write rollback left %d %s rows", n, name)
		}
	}
}

func TestCreateAgentReceiptIsScopedToAuthenticatedSubject(t *testing.T) {
	a := newAPI(t)
	commandID := "b449d183-1e8d-4ec2-8afe-b816055fd0f4"
	first, err := a.agents.CreateAgent(as(a.tn.Developer.UserID), &controlplanev1.CreateAgentRequest{
		AccountId: a.tn.Account.ID, Name: "subject-one-agent", Spec: a.spec(), CommandId: commandID,
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.agents.CreateAgent(as(a.tn.Owner.UserID), &controlplanev1.CreateAgentRequest{
		AccountId: a.tn.Account.ID, Name: "subject-two-agent", Spec: a.spec(), CommandId: commandID,
	})
	if err != nil {
		t.Fatalf("same command id under a different authenticated subject: %v", err)
	}
	if first.GetAgent().GetId() == second.GetAgent().GetId() || first.GetReceipt().GetAgentId() == second.GetReceipt().GetAgentId() {
		t.Fatalf("different subjects shared a receipt: first=%+v second=%+v", first, second)
	}
}

func TestCreateAgentReceiptSurvivesAgentDeletionWithoutRecreation(t *testing.T) {
	a := newAPI(t)
	ctx := as(a.tn.Developer.UserID)
	request := &controlplanev1.CreateAgentRequest{
		AccountId: a.tn.Account.ID, Name: "deleted-receipt-agent", Spec: a.spec(),
		CommandId: "8fa98786-8e99-4c70-9cd4-01d4594e2d64",
	}
	created, err := a.agents.CreateAgent(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	expectedVersion := created.GetAgent().GetVersion()
	if _, err := a.agents.DeleteAgent(ctx, &controlplanev1.DeleteAgentRequest{
		AccountId: a.tn.Account.ID, AgentId: created.GetAgent().GetId(), ExpectedVersion: &expectedVersion,
	}); err != nil {
		t.Fatalf("DeleteAgent: %v", err)
	}

	replayed, err := a.agents.CreateAgent(ctx, request)
	if err != nil {
		t.Fatalf("replay after deletion: %v", err)
	}
	if replayed.GetAgent() != nil || replayed.GetDraft() != nil || replayed.GetReceipt() == nil ||
		replayed.GetReceipt().GetAgentId() != created.GetReceipt().GetAgentId() ||
		replayed.GetReceipt().GetPayloadDigest() != created.GetReceipt().GetPayloadDigest() {
		t.Fatalf("replay after deletion = %+v; expected the retained receipt without resource data", replayed)
	}
	if _, err := a.agents.GetAgent(ctx, &controlplanev1.GetAgentRequest{AccountId: a.tn.Account.ID, AgentId: created.GetAgent().GetId()}); code(err) != codes.NotFound {
		t.Fatalf("independent read after deletion = %v, want NOT_FOUND", err)
	}
	if n := a.s.Env.Count(`SELECT count(*) FROM agents WHERE id = $1`, created.GetAgent().GetId()); n != 0 {
		t.Fatalf("replaying a deleted create recreated %d agents", n)
	}
}

func TestAgentStrategyDefaultsToGoalTaskAndSupportsExplicitStrategies(t *testing.T) {
	a := newAPI(t)
	acct, dev := a.tn.Account.ID, a.tn.Developer.UserID

	for _, tc := range []struct {
		name     string
		strategy controlplanev1.AgentStrategy
	}{
		{name: "goal task", strategy: controlplanev1.AgentStrategy_AGENT_STRATEGY_GOAL_TASK},
		{name: "react", strategy: controlplanev1.AgentStrategy_AGENT_STRATEGY_REACT},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := a.spec()
			spec.Strategy = &tc.strategy
			created, err := a.agents.CreateAgent(as(dev), &controlplanev1.CreateAgentRequest{AccountId: acct, Name: "strategy-" + strings.ReplaceAll(tc.name, " ", "-"), Spec: spec})
			if err != nil {
				t.Fatalf("CreateAgent: %v", err)
			}
			agentID := created.GetAgent().GetId()
			if got := created.GetDraft().GetSpec().GetStrategy(); got != tc.strategy {
				t.Fatalf("created draft strategy = %v, want %v", got, tc.strategy)
			}
			draft, err := a.agents.GetAgentDraft(as(dev), &controlplanev1.GetAgentDraftRequest{AccountId: acct, AgentId: agentID})
			if err != nil || draft.GetSpec().GetStrategy() != tc.strategy {
				t.Fatalf("GetAgentDraft strategy = %v, %v", draft.GetSpec().GetStrategy(), err)
			}

			// An explicit strategy cannot be combined with the state_machine execution type.
			conflictingLegacySpec := a.spec()
			explicitGoal := controlplanev1.AgentStrategy_AGENT_STRATEGY_GOAL_TASK
			conflictingLegacySpec.Strategy = &explicitGoal
			conflictingLegacySpec.ExecutionType = "state_machine"
			if _, err := a.agents.UpdateAgentDraft(as(dev), &controlplanev1.UpdateAgentDraftRequest{
				AccountId: acct, AgentId: agentID, ExpectedRevision: draft.GetRevision(), Spec: conflictingLegacySpec,
			}); code(err) != codes.InvalidArgument {
				t.Fatalf("state_machine with an explicit strategy = %v, want INVALID_ARGUMENT", err)
			}

			omittedStrategy := a.spec()
			omittedStrategy.Temperature = ptr(0.3)
			updated, err := a.agents.UpdateAgentDraft(as(dev), &controlplanev1.UpdateAgentDraftRequest{
				AccountId: acct, AgentId: agentID, ExpectedRevision: draft.GetRevision(), Spec: omittedStrategy,
			})
			if err != nil || updated.GetSpec().GetStrategy() != controlplanev1.AgentStrategy_AGENT_STRATEGY_GOAL_TASK {
				t.Fatalf("UpdateAgentDraft omitted strategy = %v, err %v; want goal_task", updated.GetSpec().GetStrategy(), err)
			}
			changedStrategy := controlplanev1.AgentStrategy_AGENT_STRATEGY_GOAL_TASK
			if tc.strategy == changedStrategy {
				changedStrategy = controlplanev1.AgentStrategy_AGENT_STRATEGY_REACT
			}
			explicitUpdate := updated.GetSpec()
			explicitUpdate.Strategy = &changedStrategy
			explicitUpdate.Temperature = ptr(0.4)
			if changedStrategy == controlplanev1.AgentStrategy_AGENT_STRATEGY_REACT {
				// A react release is published on an Ollama model only (releaseadmit.CheckPublish).
				explicitUpdate.ModelVersionId = a.tn.Account.NewOllamaModelVersion("ollama-"+strings.ReplaceAll(tc.name, " ", "-"), "llama3")
			}
			updated, err = a.agents.UpdateAgentDraft(as(dev), &controlplanev1.UpdateAgentDraftRequest{
				AccountId: acct, AgentId: agentID, ExpectedRevision: updated.GetRevision(), Spec: explicitUpdate,
			})
			if err != nil || updated.GetSpec().GetStrategy() != changedStrategy {
				t.Fatalf("UpdateAgentDraft strategy = %v, err %v; want %v", updated.GetSpec().GetStrategy(), err, changedStrategy)
			}

			version, err := a.agents.CreateAgentRelease(as(dev), &controlplanev1.CreateAgentReleaseRequest{
				AccountId: acct, AgentId: agentID, ExpectedRevision: updated.GetRevision(),
			})
			if err != nil {
				t.Fatalf("CreateAgentRelease: %v", err)
			}
			release, err := a.agents.GetAgentRelease(as(dev), &controlplanev1.GetAgentReleaseRequest{AccountId: acct, AgentId: agentID, Version: version.GetNumber()})
			if err != nil {
				t.Fatalf("GetAgentRelease: %v", err)
			}
			var artifact struct {
				SchemaVersion int `json:"schemaVersion"`
				Settings      struct {
					Strategy string `json:"strategy"`
				} `json:"settings"`
			}
			if err := json.Unmarshal([]byte(release.GetArtifact()), &artifact); err != nil {
				t.Fatal(err)
			}
			wantStrategy := "goal_task"
			if changedStrategy == controlplanev1.AgentStrategy_AGENT_STRATEGY_REACT {
				wantStrategy = "react"
			}
			if artifact.SchemaVersion != 4 || artifact.Settings.Strategy != wantStrategy {
				t.Fatalf("published strategy = schema %d, strategy %q", artifact.SchemaVersion, artifact.Settings.Strategy)
			}
			if got := a.s.Env.Count(`SELECT count(*) FROM agent_versions WHERE id = $1 AND execution_strategy = $2`, version.GetId(), wantStrategy); got != 1 {
				t.Fatalf("immutable version stored strategy row count = %d, want 1", got)
			}
		})
	}

	created, err := a.agents.CreateAgent(as(dev), &controlplanev1.CreateAgentRequest{AccountId: acct, Name: "strategy-default", Spec: a.spec()})
	if err != nil {
		t.Fatalf("CreateAgent with omitted strategy: %v", err)
	}
	if created.GetDraft().GetSpec().GetStrategy() != controlplanev1.AgentStrategy_AGENT_STRATEGY_GOAL_TASK {
		t.Fatalf("draft with omitted strategy = %v, want goal_task", created.GetDraft().GetSpec().GetStrategy())
	}
}

func TestUnknownExplicitAgentStrategyIsRejectedBeforeCreation(t *testing.T) {
	a := newAPI(t)
	for name, value := range map[string]controlplanev1.AgentStrategy{
		"unknown value":        controlplanev1.AgentStrategy(99),
		"explicit unspecified": controlplanev1.AgentStrategy_AGENT_STRATEGY_UNSPECIFIED,
	} {
		t.Run(name, func(t *testing.T) {
			strategy := value
			spec := a.spec()
			spec.Strategy = &strategy
			_, err := a.agents.CreateAgent(as(a.tn.Developer.UserID), &controlplanev1.CreateAgentRequest{
				AccountId: a.tn.Account.ID, Name: "invalid-strategy-" + strings.ReplaceAll(name, " ", "-"), Spec: spec,
			})
			if code(err) != codes.InvalidArgument {
				t.Fatalf("invalid strategy error = %v, want INVALID_ARGUMENT", err)
			}
			if n := a.s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = $2`, a.tn.Account.ID, "invalid-strategy-"+strings.ReplaceAll(name, " ", "-")); n != 0 {
				t.Fatalf("invalid strategy created %d agents", n)
			}
		})
	}
}

// A state_machine agent chose no strategy. It can still be created and released: the release pins goal_task, which is
// how it always ran.
func TestAStateMachineAgentWithoutAStrategyIsStillCreated(t *testing.T) {
	a := newAPI(t)
	spec := a.spec()
	spec.ExecutionType = "state_machine"
	created, err := a.agents.CreateAgent(as(a.tn.Developer.UserID), &controlplanev1.CreateAgentRequest{
		AccountId: a.tn.Account.ID, Name: "legacy-flow", Spec: spec,
	})
	if err != nil {
		t.Fatalf("CreateAgent state_machine without a strategy: %v", err)
	}
	if got := created.GetDraft().GetSpec(); got.GetExecutionType() != "state_machine" || got.Strategy != nil {
		t.Fatalf("draft = %v, want state_machine with no strategy chosen", got)
	}
}

func TestDuplicateAgentPreservesExplicitStrategy(t *testing.T) {
	a := newAPI(t)
	strategy := controlplanev1.AgentStrategy_AGENT_STRATEGY_REACT
	spec := a.spec()
	spec.Strategy = &strategy
	created, err := a.agents.CreateAgent(as(a.tn.Developer.UserID), &controlplanev1.CreateAgentRequest{
		AccountId: a.tn.Account.ID, Name: "strategy-source", Spec: spec,
	})
	if err != nil {
		t.Fatalf("CreateAgent: %v", err)
	}
	duplicated, err := a.agents.DuplicateAgent(as(a.tn.Developer.UserID), &controlplanev1.DuplicateAgentRequest{
		AccountId: a.tn.Account.ID, AgentId: created.GetAgent().GetId(),
	})
	if err != nil || duplicated.GetDraft().GetSpec().GetStrategy() != strategy {
		t.Fatalf("DuplicateAgent strategy = %v, err %v", duplicated.GetDraft().GetSpec().GetStrategy(), err)
	}
}

func TestErrorsMapToTheirStatusCodes(t *testing.T) {
	a := newAPI(t)
	acct, dev := a.tn.Account.ID, a.tn.Developer.UserID
	stranger := a.s.NewTenant().Owner.UserID

	cases := []struct {
		name string
		ctx  context.Context
		call func(ctx context.Context) error
		want codes.Code
	}{
		{"no credentials", context.Background(), func(ctx context.Context) error {
			_, err := a.agents.ListAgents(ctx, &controlplanev1.ListAgentsRequest{AccountId: acct})
			return err
		}, codes.Unauthenticated},
		{"a non-member", as(stranger), func(ctx context.Context) error {
			_, err := a.agents.ListAgents(ctx, &controlplanev1.ListAgentsRequest{AccountId: acct})
			return err
		}, codes.PermissionDenied},
		{"an unknown agent", as(dev), func(ctx context.Context) error {
			_, err := a.agents.GetAgent(ctx, &controlplanev1.GetAgentRequest{AccountId: acct, AgentId: "00000000-0000-0000-0000-000000000000"})
			return err
		}, codes.NotFound},
		{"an invalid name", as(dev), func(ctx context.Context) error {
			_, err := a.agents.CreateAgent(ctx, &controlplanev1.CreateAgentRequest{AccountId: acct, Name: "Bad Name", Spec: a.spec()})
			return err
		}, codes.InvalidArgument},
		{"a foreign model version", as(dev), func(ctx context.Context) error {
			other := a.s.NewTenant().Deps
			_, err := a.agents.CreateAgent(ctx, &controlplanev1.CreateAgentRequest{AccountId: acct, Name: "ok", Spec: &controlplanev1.AgentSpec{ModelVersionId: other.ModelVersionID}})
			return err
		}, codes.InvalidArgument},
		{"a tenant calling the fleet administration", as(a.tn.Owner.UserID), func(ctx context.Context) error {
			_, err := a.fleets.ListFleets(ctx, &controlplanev1.ListFleetsRequest{})
			return err
		}, codes.PermissionDenied},
	}
	for _, c := range cases {
		if got := code(c.call(c.ctx)); got != c.want {
			t.Errorf("%s: code = %v, want %v", c.name, got, c.want)
		}
	}
	// A message about the caller's own mistake is shown; an internal failure never leaks its detail.
	_, err := a.agents.CreateAgent(as(dev), &controlplanev1.CreateAgentRequest{AccountId: acct, Name: "Bad Name", Spec: a.spec()})
	// The rule is declared on the request (protovalidate), as for every other resource, so the message names the field and
	// the rule it breaks; the service's own "agent names are ..." text is for callers inside the process.
	if msg := status.Convert(err).Message(); !strings.Contains(msg, "name") || !strings.Contains(msg, "^[a-z0-9]([a-z0-9-]*[a-z0-9])?$") {
		t.Errorf("an invalid argument must explain itself, naming the field and the rule: %q", msg)
	}
}

func TestPlatformAdministrationOverTheAPI(t *testing.T) {
	a := newAPI(t)
	admin := as(platformAdmin)
	created, err := a.fleets.CreateFleet(admin, &controlplanev1.CreateFleetRequest{Name: "nonprod-1", FleetClass: "nonprod"})
	if err != nil || created.GetCredential() == "" {
		t.Fatalf("CreateFleet = %+v, %v", created, err)
	}
	fleetID := created.GetFleet().GetId()
	if _, err := a.fleets.GrantFleetAccount(admin, &controlplanev1.FleetAccountRequest{FleetId: fleetID, AccountId: a.tn.Account.ID}); err != nil {
		t.Fatal(err)
	}
	profile, _ := structpb.NewStruct(map[string]any{"image": "robotelos/harness:1"})
	pool, err := a.fleets.PutRuntimePool(admin, &controlplanev1.PutRuntimePoolRequest{FleetId: fleetID, Name: "shared", Profile: profile, ReplicasMin: 1, ReplicasMax: 3})
	if err != nil || pool.GetGeneration() != 1 || pool.GetProfile().GetFields()["image"].GetStringValue() != "robotelos/harness:1" {
		t.Fatalf("PutRuntimePool = %+v, %v", pool, err)
	}
	if _, err := a.fleets.PutRuntimePool(admin, &controlplanev1.PutRuntimePoolRequest{FleetId: fleetID, Name: "bad", Profile: profile, ReplicasMin: 5, ReplicasMax: 1}); code(err) != codes.InvalidArgument {
		t.Fatalf("an invalid pool = %v, want INVALID_ARGUMENT", err)
	}
	if _, err := a.fleets.PutRuntimePool(admin, &controlplanev1.PutRuntimePoolRequest{FleetId: fleetID, Name: "3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b", Profile: profile, ReplicasMin: 1, ReplicasMax: 1}); code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "must not look like an id") {
		// The CEL rule name.not_uuid refuses it before the service runs.
		t.Fatalf("a pool named like an id = %v, want INVALID_ARGUMENT naming the rule", err)
	}
	list, err := a.fleets.ListRuntimePools(admin, &controlplanev1.ListRuntimePoolsRequest{FleetId: fleetID})
	if err != nil || len(list.GetPools()) != 1 {
		t.Fatalf("ListRuntimePools = %+v, %v", list, err)
	}
}

// ---- the same operations through the REST gateway -----------------------------------------------------

func (a *api) rest(t *testing.T, method, path, user string, body any) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Authorization", "Bearer user:"+user)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.gateway.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestTheRESTGatewayServesTheSameOperations(t *testing.T) {
	a := newAPI(t)
	acct, dev := a.tn.Account.ID, a.tn.Developer.UserID
	base := "/api/v1/accounts/" + acct

	code, out := a.rest(t, http.MethodPost, base+"/agents", dev, map[string]any{"name": "support", "spec": map[string]any{
		"modelVersionId": a.tn.Deps.ModelVersionID, "promptVersionId": a.tn.Deps.PromptVersionID,
	}})
	if code != http.StatusOK {
		t.Fatalf("POST agents = %d %v", code, out)
	}
	agent := out["agent"].(map[string]any)["id"].(string)
	draft := out["draft"].(map[string]any)

	code, out = a.rest(t, http.MethodPost, base+"/agents/"+agent+"/releases", dev, map[string]any{"expectedRevision": draft["revision"]})
	if code != http.StatusOK || out["number"] != float64(1) || !strings.HasPrefix(out["digest"].(string), "sha256:") {
		t.Fatalf("POST releases = %d %v", code, out)
	}
	code, out = a.rest(t, http.MethodPost, base+"/agents/"+agent+"/environments/dev/deployments", dev, map[string]any{"version": 1})
	if code != http.StatusOK || out["generation"] != "1" { // int64 is a JSON string, as protobuf JSON specifies
		t.Fatalf("POST deployments = %d %v", code, out)
	}
	code, out = a.rest(t, http.MethodGet, base+"/agents/"+agent+"/environments/dev/status", dev, nil)
	if code != http.StatusOK || out["phase"] != "Accepted" {
		t.Fatalf("GET status = %d %v", code, out)
	}
	code, out = a.rest(t, http.MethodPost, base+"/agents/"+agent+"/environments/prod/deployments", dev, map[string]any{"version": 1})
	if code != http.StatusBadRequest && code != http.StatusPreconditionFailed {
		t.Fatalf("a direct prod deploy = %d %v, want a precondition failure", code, out)
	}
	code, _ = a.rest(t, http.MethodGet, base+"/agents", "00000000-0000-0000-0000-00000000dead", nil)
	if code != http.StatusForbidden {
		t.Fatalf("a non-member listing = %d, want 403", code)
	}
}

func ptr[T any](v T) *T { return &v }

var (
	_ = agents.ValidName
	_ = deploy.PhaseReady
)

func TestAStaleDraftSaveCarriesTheCurrentRevisionInTheErrorInfo(t *testing.T) {
	a := newAPI(t)
	acct, dev := a.tn.Account.ID, a.tn.Developer.UserID
	created, err := a.agents.CreateAgent(as(dev), &controlplanev1.CreateAgentRequest{AccountId: acct, Name: "conflicts", Spec: a.spec()})
	if err != nil {
		t.Fatal(err)
	}
	draft := created.GetDraft()
	spec := draft.GetSpec()
	spec.Temperature = ptr(0.2)
	if _, err := a.agents.UpdateAgentDraft(as(dev), &controlplanev1.UpdateAgentDraftRequest{AccountId: acct, AgentId: created.GetAgent().GetId(), ExpectedRevision: draft.GetRevision(), Spec: spec}); err != nil {
		t.Fatal(err)
	}
	spec.Temperature = ptr(0.9)
	_, err = a.agents.UpdateAgentDraft(as(dev), &controlplanev1.UpdateAgentDraftRequest{AccountId: acct, AgentId: created.GetAgent().GetId(), ExpectedRevision: draft.GetRevision(), Spec: spec})
	st := status.Convert(err)
	if st.Code() != codes.Aborted {
		t.Fatalf("code = %v, want Aborted", st.Code())
	}
	for _, d := range st.Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok {
			if info.GetReason() != "VERSION_CONFLICT" || info.GetMetadata()["attempted_version"] != strconv.FormatInt(draft.GetRevision(), 10) || info.GetMetadata()["current_version"] == info.GetMetadata()["attempted_version"] {
				t.Fatalf("details = %v", info)
			}
			return
		}
	}
	t.Fatal("no ErrorInfo VERSION_CONFLICT in the details")
}

func TestAForcedDraftSaveOverTheAPIIsStoredAndCarriesNoRevision(t *testing.T) {
	a := newAPI(t)
	acct, dev := a.tn.Account.ID, a.tn.Developer.UserID
	created, err := a.agents.CreateAgent(as(dev), &controlplanev1.CreateAgentRequest{AccountId: acct, Name: "forced", Spec: a.spec()})
	if err != nil {
		t.Fatal(err)
	}
	spec := created.GetDraft().GetSpec()
	spec.Temperature = ptr(0.4)
	forced, err := a.agents.UpdateAgentDraft(as(dev), &controlplanev1.UpdateAgentDraftRequest{AccountId: acct, AgentId: created.GetAgent().GetId(), Spec: spec, Force: true})
	if err != nil || forced.GetSpec().GetTemperature() != 0.4 {
		t.Fatalf("forced save = %v, %v", forced, err)
	}
	if _, err := a.agents.UpdateAgentDraft(as(dev), &controlplanev1.UpdateAgentDraftRequest{AccountId: acct, AgentId: created.GetAgent().GetId(), Spec: &controlplanev1.AgentSpec{ModelVersionId: spec.GetModelVersionId(), Temperature: ptr(0.7)}}); code(err) != codes.Aborted {
		t.Fatalf("a save with no revision and no force = %v, want ABORTED", err)
	}
}
