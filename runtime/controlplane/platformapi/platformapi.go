// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package platformapi adapts the agent lifecycle services to the versioned protobuf Control
// API. It holds no rule of its own: it takes the verified caller from the transport, calls one
// service operation, and maps its error vocabulary to gRPC status codes. The web gateway, the
// CLI and the MCP adapter all reach the same operations through it.
package platformapi

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/protoadapt"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/controlplane/billing"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/core/page"
	"github.com/robotelos/robotelos/runtime/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/controlplane/fleets"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/audit"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/channels"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/fleetevents"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/fleetstatus"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/intakegrants"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/mcpservers"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/platformadmin"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/prompts"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/secrets"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/skills"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/voicecatalog"
	"github.com/robotelos/robotelos/runtime/controlplane/models"
	"github.com/robotelos/robotelos/runtime/controlplane/testfixtures"
	"github.com/robotelos/robotelos/runtime/controlplane/usage"
	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// Services are the lifecycle services the API exposes.
type Services struct {
	Agents *agents.Service
	Deploy *deploy.Service
	Audit  *audit.Service
	// FleetEvents is what the fleets reported about the account's releases.
	FleetEvents *fleetevents.Service
	Fleets      *fleets.Service
	// AccountFleets is the fleets granted to the account, with their connection.
	AccountFleets *fleetstatus.Service
	// Models is the first of the authoring services: the resources an agent is built from, edited by people through
	// the web UI, the CLI and MCP. Every authoring service is listed in package authoring, and the CLI and the MCP
	// adapter must offer every one of its RPCs. CredentialLinks issues the one-time links of its credential intake.
	Models        *models.Service
	Prompts       *prompts.Service
	Skills        *skills.Service
	McpServers    *mcpservers.Service
	TestFixtures  *testfixtures.Service
	Channels      *channels.Service
	PlatformAdmin *platformadmin.Service
	VoiceCatalog  *voicecatalog.Service
	// Billing lets an account see its plan and change it. Optional.
	Billing *billing.Subscriptions
	// Usage answers what an account has used of its allowance and lets a platform administrator set the allowance.
	Usage *usage.Service
	// Plans is the plan catalog; only a platform administrator may manage it (ADR 0041, slice S2).
	Plans           *billing.Service
	CredentialLinks CredentialLinks
	// Secrets revokes secret versions and reports their state; IntakeGrants issues the signed intake grants. Either one
	// registers the Secrets API; the RPCs of the missing one are refused.
	Secrets      *secrets.Service
	IntakeGrants *intakegrants.Service
	// Pages seals the page tokens of the lists. A server that runs more than one replica states it, with keys every replica
	// has; without it each Register makes a key of its own, good for the tokens of this process only.
	Pages  *page.Codec
	Logger *slog.Logger
}

// Register adds the services to a gRPC server that already authenticates every call.
func (s Services) Register(server *grpc.Server) {
	if s.Logger == nil {
		s.Logger = slog.Default()
	}
	pages := s.Pages
	if pages == nil {
		pages = page.RandomCodec()
	}
	if s.Agents != nil {
		controlplanev1.RegisterAgentsServer(server, &agentsServer{svc: s.Agents, pages: pages, log: s.Logger})
	}
	if s.Deploy != nil {
		controlplanev1.RegisterDeploymentsServer(server, &deploymentsServer{svc: s.Deploy, log: s.Logger})
		controlplanev1.RegisterPermissionsServer(server, &permissionsServer{svc: s.Deploy, log: s.Logger})
		controlplanev1.RegisterAgentRolloutsServer(server, &rolloutsServer{svc: s.Deploy, log: s.Logger})
		controlplanev1.RegisterPromotionsServer(server, &promotionsServer{svc: s.Deploy, log: s.Logger})
	}
	if s.Audit != nil {
		controlplanev1.RegisterAuditServer(server, &auditServer{svc: s.Audit, log: s.Logger})
	}
	if s.FleetEvents != nil {
		controlplanev1.RegisterFleetEventsServer(server, &fleetEventsServer{svc: s.FleetEvents, log: s.Logger})
	}
	if s.AccountFleets != nil {
		controlplanev1.RegisterAccountFleetsServer(server, &accountFleetsServer{svc: s.AccountFleets, log: s.Logger})
	}
	if s.Fleets != nil {
		controlplanev1.RegisterFleetsServer(server, &fleetsServer{svc: s.Fleets, log: s.Logger})
	}
	if s.Models != nil {
		controlplanev1.RegisterModelsServer(server, &modelsServer{svc: s.Models, links: s.CredentialLinks, pages: pages, log: s.Logger})
	}
	if s.Prompts != nil {
		controlplanev1.RegisterPromptsServer(server, &promptsServer{svc: s.Prompts, pages: pages, log: s.Logger})
	}
	if s.Skills != nil {
		controlplanev1.RegisterSkillsServer(server, &skillsServer{svc: s.Skills, pages: pages, log: s.Logger})
	}
	if s.McpServers != nil {
		controlplanev1.RegisterMcpServersServer(server, &mcpServersServer{svc: s.McpServers, links: s.CredentialLinks, pages: pages, log: s.Logger})
	}
	if s.TestFixtures != nil {
		fixtureServer := &testFixturesServer{svc: s.TestFixtures, pages: pages, log: s.Logger}
		controlplanev1.RegisterPersonasServer(server, fixtureServer)
		controlplanev1.RegisterMockUsersServer(server, fixtureServer)
	}
	if s.PlatformAdmin != nil {
		controlplanev1.RegisterPlatformAdminServer(server, &platformAdminServer{svc: s.PlatformAdmin, log: s.Logger})
	}
	if s.Channels != nil {
		controlplanev1.RegisterChannelsServer(server, &channelsServer{svc: s.Channels, pages: pages, log: s.Logger})
	}
	if s.VoiceCatalog != nil {
		controlplanev1.RegisterVoiceCatalogServer(server, &voiceCatalogServer{svc: s.VoiceCatalog, log: s.Logger})
	}
	if s.Billing != nil {
		controlplanev1.RegisterBillingServer(server, &billingServer{svc: s.Billing, log: s.Logger})
	}
	if s.Usage != nil {
		controlplanev1.RegisterUsageServer(server, &usageServer{svc: s.Usage, log: s.Logger})
		controlplanev1.RegisterUsageAdminServer(server, &usageAdminServer{svc: s.Usage, log: s.Logger})
	}
	if s.Plans != nil {
		controlplanev1.RegisterPlanAdminServer(server, &planAdminServer{svc: s.Plans, log: s.Logger})
	}
	if s.Secrets != nil || s.IntakeGrants != nil {
		controlplanev1.RegisterSecretsServer(server, &secretsServer{svc: s.Secrets, grants: s.IntakeGrants, log: s.Logger})
	}
}

// RegisterGateway adds the REST handlers of the registered services to a grpc-gateway mux that
// forwards to conn.
func (s Services) RegisterGateway(ctx context.Context, mux *runtime.ServeMux, conn *grpc.ClientConn) error {
	var registers []func(context.Context, *runtime.ServeMux, *grpc.ClientConn) error
	if s.Agents != nil {
		registers = append(registers, controlplanev1.RegisterAgentsHandler)
	}
	if s.Deploy != nil {
		registers = append(registers, controlplanev1.RegisterDeploymentsHandler, controlplanev1.RegisterPermissionsHandler, controlplanev1.RegisterAgentRolloutsHandler, controlplanev1.RegisterPromotionsHandler)
	}
	if s.Audit != nil {
		registers = append(registers, controlplanev1.RegisterAuditHandler)
	}
	if s.FleetEvents != nil {
		registers = append(registers, controlplanev1.RegisterFleetEventsHandler)
	}
	if s.AccountFleets != nil {
		registers = append(registers, controlplanev1.RegisterAccountFleetsHandler)
	}
	if s.Fleets != nil {
		registers = append(registers, controlplanev1.RegisterFleetsHandler)
	}
	if s.Models != nil {
		registers = append(registers, controlplanev1.RegisterModelsHandler)
	}
	if s.Prompts != nil {
		registers = append(registers, controlplanev1.RegisterPromptsHandler)
	}
	if s.Skills != nil {
		registers = append(registers, controlplanev1.RegisterSkillsHandler)
	}
	if s.McpServers != nil {
		registers = append(registers, controlplanev1.RegisterMcpServersHandler)
	}
	if s.TestFixtures != nil {
		registers = append(registers, controlplanev1.RegisterPersonasHandler, controlplanev1.RegisterMockUsersHandler)
	}
	if s.PlatformAdmin != nil {
		registers = append(registers, controlplanev1.RegisterPlatformAdminHandler)
	}
	if s.Channels != nil {
		registers = append(registers, controlplanev1.RegisterChannelsHandler)
	}
	if s.VoiceCatalog != nil {
		registers = append(registers, controlplanev1.RegisterVoiceCatalogHandler)
	}
	if s.Billing != nil {
		registers = append(registers, controlplanev1.RegisterBillingHandler)
	}
	if s.Usage != nil {
		registers = append(registers, controlplanev1.RegisterUsageHandler, controlplanev1.RegisterUsageAdminHandler)
	}
	if s.Plans != nil {
		registers = append(registers, controlplanev1.RegisterPlanAdminHandler)
	}
	if s.Secrets != nil || s.IntakeGrants != nil {
		registers = append(registers, controlplanev1.RegisterSecretsHandler)
	}
	for _, register := range registers {
		if err := register(ctx, mux, conn); err != nil {
			return err
		}
	}
	return nil
}

// pageRequest is the page.Request of a list call: the list, who asks, the filters (as name=value, always in the same
// order) and the paging parameters as they arrived.
func pageRequest(resource string, actor core.Actor, filters []string, orderBy string, size int32, token string) page.Request {
	return page.Request{Resource: resource, Account: actor.AccountID, Principal: actor.UserID, Filters: filters, OrderBy: orderBy, PageSize: size, PageToken: token}
}

func actorFrom(ctx context.Context, accountID string) (core.Actor, error) {
	p, ok := apiidentity.FromContext(ctx)
	if !ok {
		return core.Actor{}, status.Error(codes.Unauthenticated, "authentication required")
	}
	if p.Claimed() {
		// The membership of this caller is a claim of a verified token, which is for one account. The role is carried to the
		// database for that account alone; another account is refused here as well as by the interceptor.
		if accountID != p.Account {
			return core.Actor{}, status.Error(codes.PermissionDenied, "the token is for another account")
		}
		return core.Actor{UserID: p.UserID, AccountID: accountID, ClaimedRole: p.Role}, nil
	}
	return core.Actor{UserID: p.UserID, AccountID: accountID}, nil
}

// toStatus maps the service error vocabulary to a gRPC status. Unexpected errors are logged and
// reported without their detail.
func toStatus(ctx context.Context, log *slog.Logger, op string, err error) error {
	if err == nil {
		return nil
	}
	if _, ok := status.FromError(err); ok {
		return err
	}
	switch {
	case errors.Is(err, core.ErrNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, core.ErrInvalid):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, core.ErrForbidden):
		return status.Error(codes.PermissionDenied, err.Error())
	case errors.Is(err, core.ErrConflict):
		return conflictStatus(err)
	case errors.Is(err, core.ErrFailedPrecondition):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, billing.ErrUnavailable):
		log.WarnContext(ctx, "control API operation: the plan catalog is unavailable", "operation", op, "error", err)
		return status.Error(codes.Unavailable, "the plans are not available right now; try again shortly")
	case errors.Is(err, usage.ErrUnavailable):
		log.WarnContext(ctx, "control API operation: the metering service is unavailable", "operation", op, "error", err)
		return status.Error(codes.Unavailable, "the usage figures are not available right now; try again shortly")
	case errors.Is(err, pglock.ErrLockTimeout):
		// Another session held a lock past the bound. Nothing was applied, so the caller may retry.
		log.WarnContext(ctx, "control API operation waited too long for a lock", "operation", op, "error", err)
		return status.Error(codes.Unavailable, "the resource is busy, retry the request")
	}
	log.ErrorContext(ctx, "control API operation failed", "operation", op, "error", err)
	return status.Error(codes.Internal, "the operation could not be completed")
}

// tpbPtr is tpb of a time that may be unset.
func tpbPtr(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return tpb(*t)
}

func tpb(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

func structOf(m map[string]any) *structpb.Struct {
	if len(m) == 0 {
		return nil
	}
	s, err := structpb.NewStruct(m)
	if err != nil {
		return nil
	}
	return s
}

func valuesOf(in []any) []*structpb.Value {
	out := make([]*structpb.Value, 0, len(in))
	for _, v := range in {
		if pv, err := structpb.NewValue(v); err == nil {
			out = append(out, pv)
		}
	}
	return out
}

func anyValues(in []*structpb.Value) []any {
	if len(in) == 0 {
		return nil
	}
	out := make([]any, 0, len(in))
	for _, v := range in {
		out = append(out, v.AsInterface())
	}
	return out
}

func mapOf(s *structpb.Struct) map[string]any {
	if s == nil || len(s.GetFields()) == 0 {
		return nil
	}
	return s.AsMap()
}

// conflictStatus is ABORTED. A stale version also carries ErrorInfo with the reason VERSION_CONFLICT and both versions
// in the metadata (the form every Control API uses), so a client can show the change that won and offer to force.
func conflictStatus(err error) error {
	st := status.New(codes.Aborted, err.Error())
	var conflict *core.VersionConflict
	if !errors.As(err, &conflict) {
		return st.Err()
	}
	with, werr := st.WithDetails(protoadapt.MessageV1Of(&errdetails.ErrorInfo{
		Reason: "VERSION_CONFLICT", Domain: "robotelos.controlplane.v1",
		Metadata: map[string]string{
			"resource":          conflict.Resource,
			"current_version":   strconv.FormatInt(conflict.Current, 10),
			"attempted_version": strconv.FormatInt(conflict.Attempted, 10),
		},
	}))
	if werr != nil {
		return st.Err()
	}
	return with.Err()
}
