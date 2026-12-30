// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
)

// GRPCControl is a Control that talks to the control plane's fleet coordinator over gRPC. The
// agent dials out and presents its enrollment credential on every call.
type GRPCControl struct {
	client fleetv1.FleetSyncClient
	// watch and observe are the stream clients of a gRPC connection; nil for another transport.
	watch   fleetv1.FleetWatchClient
	observe fleetv1.FleetObserveClient
	// closer releases a client that is not a gRPC connection.
	closer io.Closer
}

var _ Control = (*GRPCControl)(nil)

type bearer struct {
	token  string
	secure bool
}

func (b bearer) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"authorization": "Bearer " + b.token}, nil
}
func (b bearer) RequireTransportSecurity() bool { return b.secure }

// DialOptions describes the connection to the coordinator.
type DialOptions struct {
	// Address is host:port of the coordinator.
	Address string
	// Credential is the fleet's enrollment credential.
	Credential string
	// TLS enables transport security; without it the credential travels in the clear, which is
	// acceptable only on a loopback address.
	TLS *tls.Config
}

// Clients are the gRPC clients of the coordinator's services over one connection.
type Clients struct {
	Sync    fleetv1.FleetSyncClient
	Watch   fleetv1.FleetWatchClient
	Observe fleetv1.FleetObserveClient
	Closer  io.Closer
}

// DialAll connects to the coordinator over gRPC and returns the clients of all its services. It is
// for a caller that chooses between transports (package fleetlink); use Dial for a Control.
func DialAll(o DialOptions) (*Clients, error) {
	if o.Address == "" || o.Credential == "" {
		return nil, errors.New("an address and a credential are required")
	}
	transport := grpc.WithTransportCredentials(insecure.NewCredentials())
	if o.TLS != nil {
		transport = grpc.WithTransportCredentials(credentials.NewTLS(o.TLS))
	}
	conn, err := grpc.NewClient(o.Address, transport, grpc.WithPerRPCCredentials(bearer{token: o.Credential, secure: o.TLS != nil}),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler())) // continues the agent's trace in the coordinator
	if err != nil {
		return nil, fmt.Errorf("connect to the coordinator: %w", err)
	}
	return &Clients{Sync: fleetv1.NewFleetSyncClient(conn), Watch: fleetv1.NewFleetWatchClient(conn), Observe: fleetv1.NewFleetObserveClient(conn), Closer: conn}, nil
}

// Control returns a Control over the gRPC connection with its streams.
func (c *Clients) Control() *GRPCControl {
	return &GRPCControl{client: c.Sync, watch: c.Watch, observe: c.Observe, closer: c.Closer}
}

// DialClient is DialAll for the unary client only.
func DialClient(o DialOptions) (fleetv1.FleetSyncClient, io.Closer, error) {
	c, err := DialAll(o)
	if err != nil {
		return nil, nil, err
	}
	return c.Sync, c.Closer, nil
}

// Dial connects to the coordinator. The connection is lazy: it is made on the first call.
func Dial(o DialOptions) (*GRPCControl, error) {
	c, err := DialAll(o)
	if err != nil {
		return nil, err
	}
	return &GRPCControl{client: c.Sync, watch: c.Watch, observe: c.Observe, closer: c.Closer}, nil
}

// NewClientControl returns a Control over any FleetSync client: another transport of the same
// operations (WebSocket, HTTP+SSE, or several chosen between), whose results are mapped exactly as
// those of a gRPC connection. closer, which may be nil, is closed by Close.
func NewClientControl(client fleetv1.FleetSyncClient, closer io.Closer) *GRPCControl {
	return &GRPCControl{client: client, closer: closer}
}

// NewStreamControl returns a Control over a transport that holds a revision stream but no observation
// stream (the coordinator's HTTP/1.1 endpoint): Watch works, Observe says fleet.ErrNoStream.
func NewStreamControl(client fleetv1.FleetSyncClient, watch fleetv1.FleetWatchClient) *GRPCControl {
	return &GRPCControl{client: client, watch: watch}
}

// Close closes the connection.
func (g *GRPCControl) Close() error {
	if g.closer != nil {
		return g.closer.Close()
	}
	return nil
}

// WaitRevision implements Control.
func (g *GRPCControl) WaitRevision(ctx context.Context, after int64, maxWait time.Duration) (int64, error) {
	// The call must outlive the server's wait.
	ctx, cancel := context.WithTimeout(ctx, maxWait+15*time.Second)
	defer cancel()
	r, err := g.client.WaitRevision(ctx, &fleetv1.WaitRevisionRequest{After: after, MaxWaitMs: int32(maxWait / time.Millisecond)})
	if err != nil {
		return 0, err
	}
	return r.GetRevision(), nil
}

// Snapshot implements Control. It says the agent handles secret revocations, so the control plane sends them and the
// digest covers them.
func (g *GRPCControl) Snapshot(ctx context.Context) (Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	r, err := g.client.GetSnapshot(ctx, &fleetv1.GetSnapshotRequest{SupportsSecretRevocations: true, SupportsEffectiveRevisions: true})
	if err != nil {
		return Snapshot{}, err
	}
	return SnapshotFromProto(r), nil
}

// SnapshotFromProto decodes the wire form of a snapshot. The digest is not checked here: Verify does that.
func SnapshotFromProto(r *fleetv1.Snapshot) Snapshot {
	snap := Snapshot{FleetID: r.GetFleetId(), Revision: r.GetRevision(), Digest: r.GetDigest(), ControlEpoch: r.GetControlEpoch(), Items: []Item{}, Pools: []Pool{}}
	for _, i := range r.GetItems() {
		snap.Items = append(snap.Items, Item{
			AccountID: i.GetAccountId(), AgentID: i.GetAgentId(), Environment: i.GetEnvironment(), Generation: i.GetGeneration(),
			State: i.GetState(), ReleaseID: i.GetReleaseId(), Digest: i.GetDigest(), SchemaVersion: int(i.GetSchemaVersion()), Artifact: i.GetArtifact(),
			Candidate: candidateFromProto(i.GetCandidate()), Connections: connectionsFromProto(i.GetConnections()),
			AllowedPrincipal: i.GetAllowedSubject(), EffectiveRevision: i.GetEffectiveRevision(),
		})
	}
	for _, p := range r.GetPools() {
		snap.Pools = append(snap.Pools, Pool{
			ID: p.GetId(), Name: p.GetName(), Generation: p.GetGeneration(), Digest: p.GetDigest(), State: p.GetState(),
			ReplicasMin: int(p.GetReplicasMin()), ReplicasMax: int(p.GetReplicasMax()), Profile: p.GetProfileJson(), Placement: p.GetPlacementJson(),
		})
	}
	// Revocations are kept exactly as sent, in their order, because the digest covers them; none decodes to nil, which
	// the digest treats as no revocations.
	for _, x := range r.GetSecretRevocations() {
		snap.SecretRevocations = append(snap.SecretRevocations, SecretRevocation{
			AccountID: x.GetAccountId(), Environment: x.GetEnvironment(), SecretRef: x.GetSecretRef(), VersionID: x.GetVersionId(),
		})
	}
	return snap
}

func connectionsFromProto(cs []*fleetv1.Connection) []Connection {
	if len(cs) == 0 {
		return nil
	}
	out := make([]Connection, 0, len(cs))
	for _, c := range cs {
		out = append(out, Connection{
			ServerID: c.GetServerId(), ServerName: c.GetServerName(), ServerVersionID: c.GetServerVersionId(),
			BindingVersionID: c.GetBindingVersionId(), TransportType: c.GetTransportType(), AuthType: c.GetAuthType(),
			URL: c.GetUrl(), SecretRef: c.GetSecretRef(), Slot: c.GetSlot(),
		})
	}
	return out
}

// ReportStatus implements Control.
func (g *GRPCControl) ReportStatus(ctx context.Context, reports []StatusReport) error {
	return g.ReportStatusSeq(ctx, "", 0, reports)
}

// ReportStatusSeq implements SequencedReporter. With an epoch the reports are the whole set of releases, ordered by seq
// within the epoch.
func (g *GRPCControl) ReportStatusSeq(ctx context.Context, epoch string, seq int64, reports []StatusReport) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req := &fleetv1.ReportStatusRequest{Epoch: epoch, Seq: seq}
	for _, r := range reports {
		req.Reports = append(req.Reports, &fleetv1.StatusReport{
			AccountId: r.AccountID, AgentId: r.AgentID, Environment: r.Environment,
			Generation: r.Generation, Phase: r.Phase, Digest: r.Digest, Message: r.Message,
			CandidateDigest: r.CandidateDigest, CandidatePercent: int32(r.CandidatePercent),
			EffectiveRevision: r.EffectiveRevision, CandidateEffectiveRevision: r.CandidateEffectiveRevision,
		})
	}
	_, err := g.client.ReportStatus(ctx, req)
	return err
}

// ReportPools implements Control.
func (g *GRPCControl) ReportPools(ctx context.Context, reports []PoolStatus) error {
	return g.ReportPoolsSeq(ctx, "", 0, reports)
}

// ReportPoolsSeq implements SequencedReporter: see ReportStatusSeq.
func (g *GRPCControl) ReportPoolsSeq(ctx context.Context, epoch string, seq int64, reports []PoolStatus) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req := &fleetv1.ReportPoolsRequest{Epoch: epoch, Seq: seq}
	for _, r := range reports {
		req.Reports = append(req.Reports, &fleetv1.PoolStatus{
			PoolId: r.PoolID, ObservedGeneration: r.ObservedGeneration, SourceDigest: r.SourceDigest,
			ReadyReplicas: int32(r.ReadyReplicas), ConditionsJson: r.Conditions,
		})
	}
	_, err := g.client.ReportPools(ctx, req)
	return err
}

// GetUsageLimits implements LimitsControl.
func (g *GRPCControl) GetUsageLimits(ctx context.Context) (UsageLimits, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	resp, err := g.client.GetUsageLimits(ctx, &fleetv1.GetUsageLimitsRequest{})
	if err != nil {
		return UsageLimits{}, fmt.Errorf("get usage limits: %w", err)
	}
	var out UsageLimits
	if s := resp.GetComputedAt(); s != "" {
		if out.ComputedAt, err = time.Parse(time.RFC3339Nano, s); err != nil {
			return UsageLimits{}, fmt.Errorf("get usage limits: computed_at is not RFC 3339: %w", err)
		}
	}
	for _, l := range resp.GetLimits() {
		out.Limits = append(out.Limits, UsageLimit{AccountID: l.GetAccountId(), Reason: l.GetReason(), BlockedMembers: l.GetBlockedMembers()})
	}
	return out, nil
}

// ReportUsage implements UsageReporter.
func (g *GRPCControl) ReportUsage(ctx context.Context, epoch string, seq int64, rows []UsageRow) (committed, refused []string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req := &fleetv1.ReportUsageRequest{Epoch: epoch, Seq: seq, Rows: make([]*fleetv1.UsageRow, 0, len(rows))}
	for _, r := range rows {
		req.Rows = append(req.Rows, &fleetv1.UsageRow{
			SourceKey: r.SourceKey, AccountId: r.AccountID, OccurredAt: r.OccurredAt.UTC().Format(time.RFC3339Nano),
			ConversationId: r.ConversationID, TurnId: r.TurnID, Attempt: int32(r.Attempt), AgentId: r.AgentID, MemberId: r.MemberID,
			Provider: r.Provider, Model: r.Model, InputTokens: r.InputTokens, OutputTokens: r.OutputTokens,
			CachedInputTokens: r.CachedInputTokens, ReasoningTokens: r.ReasoningTokens, TrafficClass: r.TrafficClass, Status: r.Status, Environment: r.Environment,
			VoiceSeconds: r.VoiceSeconds,
		})
	}
	resp, err := g.client.ReportUsage(ctx, req)
	if err != nil {
		return nil, nil, fmt.Errorf("report usage: %w", err)
	}
	return resp.GetCommitted(), resp.GetRefused(), nil
}

func candidateFromProto(c *fleetv1.Candidate) *Candidate {
	if c == nil {
		return nil
	}
	return &Candidate{
		ReleaseID: c.GetReleaseId(), Digest: c.GetDigest(), SchemaVersion: int(c.GetSchemaVersion()),
		Artifact: c.GetArtifact(), Percent: int(c.GetPercent()), Match: c.GetMatch(), Connections: connectionsFromProto(c.GetConnections()),
		EffectiveRevision: c.GetEffectiveRevision(),
	}
}
