// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync

import (
	"context"
	"crypto/x509"
	"errors"
	"log/slog"
	"time"

	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/auth"
	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/recovery"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
)

type identityKey struct{}

// maxWait bounds how long a fleet may hold a WaitRevision call open.
const maxWait = 60 * time.Second

// GRPCServer builds the gRPC server fleets dial. Every call is authenticated by the fleet's
// enrollment credential before it reaches a handler, and the handlers act for the fleet that
// credential names and for no other.
func (c *Coordinator) GRPCServer(logger *slog.Logger, options ...grpc.ServerOption) *grpc.Server {
	return c.grpcServer(logger, c.bindCertificate, options...)
}

// grpcServer is GRPCServer with the certificate rule chosen by the caller. The gateway checks the
// certificate itself, at the connection the fleet made, and its loopback server must not ask again of a
// peer that is the gateway.
func (c *Coordinator) grpcServer(logger *slog.Logger, bindCertificate bool, options ...grpc.ServerOption) *grpc.Server {
	if logger == nil {
		logger = slog.Default()
	}
	authenticate := func(ctx context.Context) (context.Context, error) {
		token, err := auth.AuthFromMD(ctx, "bearer")
		if err != nil {
			return nil, status.Error(codes.Unauthenticated, "a bearer credential is required")
		}
		id, err := c.Authenticate(ctx, token)
		if errors.Is(err, ErrUnauthenticated) {
			return nil, status.Error(codes.Unauthenticated, "the credential is unknown or revoked")
		}
		if err != nil {
			logger.ErrorContext(ctx, "authenticate fleet", "error", err)
			return nil, status.Error(codes.Internal, "authentication is unavailable")
		}
		if bindCertificate {
			if err := checkCertificate(ctx, id.ID); err != nil {
				return nil, err
			}
		}
		return context.WithValue(ctx, identityKey{}, id), nil
	}
	onPanic := recovery.WithRecoveryHandlerContext(func(ctx context.Context, p any) error {
		logger.ErrorContext(ctx, "panic in fleet coordinator", "panic", p)
		return status.Error(codes.Internal, "internal server error")
	})
	options = append([]grpc.ServerOption{
		grpc.ChainUnaryInterceptor(recovery.UnaryServerInterceptor(onPanic), auth.UnaryServerInterceptor(authenticate)),
		grpc.ChainStreamInterceptor(recovery.StreamServerInterceptor(onPanic), auth.StreamServerInterceptor(authenticate)),
	}, options...)
	options = append([]grpc.ServerOption{grpc.StatsHandler(otelgrpc.NewServerHandler())}, options...)
	server := grpc.NewServer(options...)
	svc := &grpcService{c: c, log: logger}
	fleetv1.RegisterFleetSyncServer(server, svc)
	fleetv1.RegisterFleetWatchServer(server, &watchService{c: c, svc: svc})
	fleetv1.RegisterFleetObserveServer(server, &observeService{c: c, svc: svc})
	return server
}

// checkCertificate verifies that the caller's verified client certificate names fleetID.
func checkCertificate(ctx context.Context, fleetID string) error {
	p, ok := peer.FromContext(ctx)
	if !ok {
		return status.Error(codes.Unauthenticated, "a client certificate is required")
	}
	info, ok := p.AuthInfo.(credentials.TLSInfo)
	if !ok {
		return status.Error(codes.Unauthenticated, "a verified client certificate is required")
	}
	return checkChain(info.State.VerifiedChains, fleetID)
}

// checkChain verifies that the leaf of a verified certificate chain names fleetID. It is the rule
// of mutual TLS for every transport: no verified certificate, or one for another fleet, is refused.
func checkChain(chains [][]*x509.Certificate, fleetID string) error {
	if len(chains) == 0 || len(chains[0]) == 0 {
		return status.Error(codes.Unauthenticated, "a verified client certificate is required")
	}
	named, ok := fleet.IDFromCertificate(chains[0][0])
	if !ok {
		return status.Error(codes.Unauthenticated, "the client certificate names no fleet")
	}
	if named != fleetID {
		return status.Error(codes.PermissionDenied, "the client certificate belongs to another fleet than the credential")
	}
	return nil
}

type grpcService struct {
	fleetv1.UnimplementedFleetSyncServer
	c   *Coordinator
	log *slog.Logger
	// snapshot, when set, builds the fleet's snapshot instead of c.Snapshot: the seam the transport tests use to serve
	// a snapshot the database cannot yet hold.
	snapshot func(ctx context.Context, fleetID string) (fleet.Snapshot, error)
}

func identityOf(ctx context.Context) Identity {
	id, _ := ctx.Value(identityKey{}).(Identity)
	return id
}

func (s *grpcService) fail(ctx context.Context, op string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, core.ErrForbidden):
		return status.Error(codes.PermissionDenied, err.Error())
	case errors.Is(err, core.ErrInvalid):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, ErrUnauthenticated):
		return status.Error(codes.Unauthenticated, "unauthenticated fleet")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return status.FromContextError(err).Err()
	}
	s.log.ErrorContext(ctx, "fleet coordinator operation failed", "operation", op, "error", err)
	return status.Error(codes.Internal, "the operation could not be completed")
}

func (s *grpcService) WaitRevision(ctx context.Context, r *fleetv1.WaitRevisionRequest) (*fleetv1.WaitRevisionResponse, error) {
	wait := time.Duration(r.GetMaxWaitMs()) * time.Millisecond
	if wait <= 0 || wait > maxWait {
		wait = maxWait
	}
	rev, err := s.c.WaitRevision(ctx, identityOf(ctx).ID, r.GetAfter(), wait)
	if err != nil {
		return nil, s.fail(ctx, "WaitRevision", err)
	}
	return &fleetv1.WaitRevisionResponse{Revision: rev}, nil
}

// GetSnapshot answers the fleet's snapshot. An agent that did not say it handles secret revocations gets the snapshot
// with the revocations removed first and the digest computed over what is left, so its Verify, which knows only items
// and pools, matches; it never receives a list it would drop, nor a digest it cannot recompute.
func (s *grpcService) GetSnapshot(ctx context.Context, r *fleetv1.GetSnapshotRequest) (*fleetv1.Snapshot, error) {
	build := s.snapshot
	if build == nil {
		build = s.c.Snapshot
	}
	snap, err := build(ctx, identityOf(ctx).ID)
	if err != nil {
		return nil, s.fail(ctx, "GetSnapshot", err)
	}
	if !r.GetSupportsSecretRevocations() {
		snap = snap.WithoutSecretRevocations()
	}
	return SnapshotToProto(snap), nil
}

func (s *grpcService) ReportStatus(ctx context.Context, r *fleetv1.ReportStatusRequest) (*fleetv1.ReportStatusResponse, error) {
	reports := make([]fleet.StatusReport, 0, len(r.GetReports()))
	for _, x := range r.GetReports() {
		reports = append(reports, fleet.StatusReport{
			AccountID: x.GetAccountId(), AgentID: x.GetAgentId(), Environment: x.GetEnvironment(),
			Generation: x.GetGeneration(), Phase: x.GetPhase(), Digest: x.GetDigest(), Message: x.GetMessage(),
			CandidateDigest: x.GetCandidateDigest(), CandidatePercent: int(x.GetCandidatePercent()),
		})
	}
	if r.GetEpoch() != "" {
		acked, err := s.c.ReportStatusSeq(ctx, identityOf(ctx).ID, r.GetEpoch(), r.GetSeq(), reports)
		if err != nil {
			return nil, s.fail(ctx, "ReportStatus", err)
		}
		return &fleetv1.ReportStatusResponse{AckedSeq: acked}, nil
	}
	if err := s.c.ReportStatus(ctx, identityOf(ctx).ID, reports); err != nil {
		return nil, s.fail(ctx, "ReportStatus", err)
	}
	return &fleetv1.ReportStatusResponse{}, nil
}

func (s *grpcService) ReportPools(ctx context.Context, r *fleetv1.ReportPoolsRequest) (*fleetv1.ReportPoolsResponse, error) {
	reports := make([]fleet.PoolStatus, 0, len(r.GetReports()))
	for _, x := range r.GetReports() {
		reports = append(reports, fleet.PoolStatus{
			PoolID: x.GetPoolId(), ObservedGeneration: x.GetObservedGeneration(), SourceDigest: x.GetSourceDigest(),
			ReadyReplicas: int(x.GetReadyReplicas()), Conditions: x.GetConditionsJson(),
		})
	}
	if r.GetEpoch() != "" {
		acked, err := s.c.ReportPoolsSeq(ctx, identityOf(ctx).ID, r.GetEpoch(), r.GetSeq(), reports)
		if err != nil {
			return nil, s.fail(ctx, "ReportPools", err)
		}
		return &fleetv1.ReportPoolsResponse{AckedSeq: acked}, nil
	}
	if err := s.c.ReportPools(ctx, identityOf(ctx).ID, reports); err != nil {
		return nil, s.fail(ctx, "ReportPools", err)
	}
	return &fleetv1.ReportPoolsResponse{}, nil
}

func (s *grpcService) GetUsageLimits(ctx context.Context, _ *fleetv1.GetUsageLimitsRequest) (*fleetv1.UsageLimits, error) {
	state, err := s.c.GetUsageLimits(ctx, identityOf(ctx).ID)
	if err != nil {
		return nil, s.fail(ctx, "GetUsageLimits", err)
	}
	out := &fleetv1.UsageLimits{}
	if !state.ComputedAt.IsZero() {
		out.ComputedAt = state.ComputedAt.UTC().Format(time.RFC3339Nano)
	}
	for _, l := range state.Limits {
		out.Limits = append(out.Limits, &fleetv1.AccountUsageLimit{AccountId: l.AccountID, Reason: l.Reason, BlockedMembers: l.BlockedMembers})
	}
	return out, nil
}

func (s *grpcService) ReportUsage(ctx context.Context, r *fleetv1.ReportUsageRequest) (*fleetv1.ReportUsageResponse, error) {
	rows := make([]fleet.UsageRow, 0, len(r.GetRows()))
	for _, x := range r.GetRows() {
		at, err := time.Parse(time.RFC3339Nano, x.GetOccurredAt())
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "occurred_at must be RFC 3339")
		}
		rows = append(rows, fleet.UsageRow{
			SourceKey: x.GetSourceKey(), AccountID: x.GetAccountId(), OccurredAt: at, ConversationID: x.GetConversationId(), TurnID: x.GetTurnId(),
			Attempt: int(x.GetAttempt()), AgentID: x.GetAgentId(), MemberID: x.GetMemberId(), Provider: x.GetProvider(), Model: x.GetModel(),
			InputTokens: x.GetInputTokens(), OutputTokens: x.GetOutputTokens(), CachedInputTokens: x.GetCachedInputTokens(),
			ReasoningTokens: x.GetReasoningTokens(), TrafficClass: x.GetTrafficClass(), Status: x.GetStatus(), Environment: x.GetEnvironment(),
			VoiceSeconds: x.GetVoiceSeconds(),
		})
	}
	committed, refused, err := s.c.ReportUsage(ctx, identityOf(ctx).ID, r.GetEpoch(), r.GetSeq(), rows)
	if err != nil {
		return nil, s.fail(ctx, "ReportUsage", err)
	}
	return &fleetv1.ReportUsageResponse{Committed: committed, Refused: refused}, nil
}

// ReportSecrets applies the fleet's whole set of secret reports (plan-secrets-3b.md, step 0d). The fleet is the one the
// credential names (identityOf), never one from the request, and a report is always sequenced: without an epoch or with
// a sequence below 1 it is InvalidArgument. A state that is not APPLIED or UNRESOLVED becomes an entry that the
// validation refuses; a refused entry is logged and skipped, it never fails the call.
//
// Secret reports use the agent's one channel: the stream's sequence, or nextUnarySeq with the unary epoch, in the same
// observation session as its release and pool reports. A unary ReportSecrets with another epoch than a live stream
// supersedes that stream (joinSession, sequenced.go), as ReportStatus and ReportPools do.
func (s *grpcService) ReportSecrets(ctx context.Context, r *fleetv1.ReportSecretsRequest) (*fleetv1.ReportSecretsResponse, error) {
	if r.GetEpoch() == "" || r.GetSeq() < 1 {
		return nil, status.Error(codes.InvalidArgument, "a secret report needs an epoch and a sequence of 1 or more")
	}
	entries := make([]SecretReportEntry, 0, len(r.GetReports()))
	for _, x := range r.GetReports() {
		entries = append(entries, SecretReportEntry{
			Environment: x.GetEnvironment(), SecretRef: x.GetSecretRef(), VersionID: x.GetVersionId(), State: secretStateFromProto(x.GetState()),
		})
	}
	acked, err := s.c.ReportSecretsSeq(ctx, identityOf(ctx).ID, r.GetEpoch(), r.GetSeq(), entries)
	if err != nil {
		return nil, s.fail(ctx, "ReportSecrets", err)
	}
	return &fleetv1.ReportSecretsResponse{AckedSeq: acked}, nil
}

// secretStateFromProto maps the wire state; anything but APPLIED or UNRESOLVED is no state, which validation refuses.
func secretStateFromProto(st fleetv1.SecretRevocationState) string {
	switch st {
	case fleetv1.SecretRevocationState_SECRET_REVOCATION_STATE_APPLIED:
		return SecretStateApplied
	case fleetv1.SecretRevocationState_SECRET_REVOCATION_STATE_UNRESOLVED:
		return SecretStateUnresolved
	default:
		return ""
	}
}

// SnapshotToProto converts a snapshot to its wire form.
func SnapshotToProto(s fleet.Snapshot) *fleetv1.Snapshot {
	out := &fleetv1.Snapshot{FleetId: s.FleetID, Revision: s.Revision, Digest: s.Digest, ControlEpoch: s.ControlEpoch}
	for _, i := range s.Items {
		out.Items = append(out.Items, &fleetv1.Item{
			AccountId: i.AccountID, AgentId: i.AgentID, Environment: i.Environment, Generation: i.Generation,
			State: i.State, ReleaseId: i.ReleaseID, Digest: i.Digest, SchemaVersion: int32(i.SchemaVersion), Artifact: i.Artifact,
			Candidate: candidateToProto(i.Candidate), Connections: connectionsToProto(i.Connections),
			AllowedSubject: i.AllowedSubject,
		})
	}
	for _, p := range s.Pools {
		out.Pools = append(out.Pools, &fleetv1.Pool{
			Id: p.ID, Name: p.Name, Generation: p.Generation, Digest: p.Digest, State: p.State,
			ReplicasMin: int32(p.ReplicasMin), ReplicasMax: int32(p.ReplicasMax), ProfileJson: p.Profile, PlacementJson: p.Placement,
		})
	}
	for _, r := range s.SecretRevocations {
		out.SecretRevocations = append(out.SecretRevocations, &fleetv1.SecretRevocation{
			AccountId: r.AccountID, Environment: r.Environment, SecretRef: r.SecretRef, VersionId: r.VersionID,
		})
	}
	return out
}

func candidateToProto(c *fleet.Candidate) *fleetv1.Candidate {
	if c == nil {
		return nil
	}
	return &fleetv1.Candidate{
		ReleaseId: c.ReleaseID, Digest: c.Digest, SchemaVersion: int32(c.SchemaVersion),
		Artifact: c.Artifact, Percent: int32(c.Percent), Match: c.Match, Connections: connectionsToProto(c.Connections),
	}
}

func connectionsToProto(cs []fleet.Connection) []*fleetv1.Connection {
	out := make([]*fleetv1.Connection, 0, len(cs))
	for _, c := range cs {
		out = append(out, &fleetv1.Connection{
			ServerId: c.ServerID, ServerName: c.ServerName, ServerVersionId: c.ServerVersionID, BindingVersionId: c.BindingVersionID,
			TransportType: c.TransportType, AuthType: c.AuthType, Url: c.URL, SecretRef: c.SecretRef, Slot: c.Slot,
		})
	}
	return out
}
