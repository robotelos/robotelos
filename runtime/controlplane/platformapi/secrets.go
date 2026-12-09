// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/intakegrants"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/secrets"
)

// secretsServer serves the Secrets API: the intake grant (intakegrants.Issue), the revocation of a version and its
// state. No response carries a value; the grant's token is the only credential, and it is returned to the caller only.
type secretsServer struct {
	controlplanev1.UnimplementedSecretsServer
	svc    *secrets.Service
	grants *intakegrants.Service
	log    *slog.Logger
}

func (s *secretsServer) IssueSecretIntakeGrant(ctx context.Context, r *controlplanev1.IssueSecretIntakeGrantRequest) (*controlplanev1.SecretIntakeGrant, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	if s.grants == nil {
		return nil, status.Error(codes.FailedPrecondition, "this server has no signing key for intake grants")
	}
	tok, err := s.grants.Issue(ctx, actor, intakegrants.Request{FleetID: r.GetFleetId(), Environment: r.GetEnvironment(), SecretRef: r.GetSecretRef()})
	if err != nil {
		return nil, toStatus(ctx, s.log, "IssueSecretIntakeGrant", err)
	}
	return &controlplanev1.SecretIntakeGrant{
		Token: tok.Value, VersionId: tok.Claims.VersionID, FleetId: tok.Claims.Fleet, Environment: tok.Claims.Environment,
		SecretRef: tok.Claims.SecretRef, ExpiresAt: tpb(tok.Claims.ExpiresAt),
	}, nil
}

func (s *secretsServer) RevokeSecretVersion(ctx context.Context, r *controlplanev1.RevokeSecretVersionRequest) (*controlplanev1.SecretVersion, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	if s.svc == nil {
		return nil, status.Error(codes.Unimplemented, "secret revocation is not served here")
	}
	v, err := s.svc.Revoke(ctx, actor, r.GetId(), r.GetVersionId())
	if err != nil {
		return nil, toStatus(ctx, s.log, "RevokeSecretVersion", err)
	}
	return secretVersionToProto(v), nil
}

func (s *secretsServer) GetSecret(ctx context.Context, r *controlplanev1.GetSecretRequest) (*controlplanev1.Secret, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	if s.svc == nil {
		return nil, status.Error(codes.Unimplemented, "secret state is not served here")
	}
	got, err := s.svc.Get(ctx, actor, r.GetId())
	if err != nil {
		return nil, toStatus(ctx, s.log, "GetSecret", err)
	}
	out := &controlplanev1.Secret{Id: got.ID}
	for _, v := range got.Versions {
		out.Versions = append(out.Versions, secretVersionToProto(v))
	}
	return out, nil
}

func secretVersionToProto(v secrets.Version) *controlplanev1.SecretVersion {
	return &controlplanev1.SecretVersion{VersionId: v.VersionID, Environment: v.Environment, State: secretStateToProto(v.State)}
}

func secretStateToProto(state string) controlplanev1.SecretVersionState {
	switch state {
	case secrets.StateGranted:
		return controlplanev1.SecretVersionState_SECRET_VERSION_STATE_GRANTED
	case secrets.StatePending:
		return controlplanev1.SecretVersionState_SECRET_VERSION_STATE_PENDING
	case secrets.StateRevoked:
		return controlplanev1.SecretVersionState_SECRET_VERSION_STATE_REVOKED
	case secrets.StateUnresolved:
		return controlplanev1.SecretVersionState_SECRET_VERSION_STATE_UNRESOLVED
	default:
		return controlplanev1.SecretVersionState_SECRET_VERSION_STATE_UNSPECIFIED
	}
}
