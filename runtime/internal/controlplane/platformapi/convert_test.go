// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"reflect"
	"testing"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

func TestErrorKindsMapToStatusCodes(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	for err, want := range map[error]codes.Code{
		core.Errorf(core.ErrNotFound, "x"): codes.NotFound, core.Errorf(core.ErrInvalid, "x"): codes.InvalidArgument,
		core.Errorf(core.ErrForbidden, "x"): codes.PermissionDenied, core.Errorf(core.ErrConflict, "x"): codes.Aborted,
		core.Errorf(core.ErrFailedPrecondition, "x"): codes.FailedPrecondition,
		fmt.Errorf("wrapped: %w", core.ErrNotFound):  codes.NotFound,
		errors.New("connection refused to 10.1.2.3"): codes.Internal,
		status.Error(codes.Unauthenticated, "no"):    codes.Unauthenticated,
	} {
		got := toStatus(context.Background(), log, "op", err)
		if status.Code(got) != want {
			t.Errorf("%v: code = %v, want %v", err, status.Code(got), want)
		}
	}
	// An unexpected failure never leaks its detail to the caller.
	if msg := status.Convert(toStatus(context.Background(), log, "op", errors.New("password=hunter2 at db-7"))).Message(); msg != "the operation could not be completed" {
		t.Fatalf("an internal error leaked: %q", msg)
	}
	if toStatus(context.Background(), log, "op", nil) != nil {
		t.Fatal("nil must stay nil")
	}
}

func TestSpecSurvivesAWireRoundTrip(t *testing.T) {
	temp, steps, tokens := 0.25, 7, 900
	in := agents.Spec{
		ModelVersionID: "m", PromptVersionID: "p", PersonalityVersionID: "q", Temperature: &temp, MaxSteps: &steps, MaxOutputTokens: &tokens,
		ExecutionType: "state_machine", InterruptOn: map[string]any{"write": true}, RuntimeBehavior: map[string]any{"compaction": "on"},
		VoiceSettings: map[string]any{"jingle": true}, GuardrailsInput: []any{"pii"}, GuardrailsOutput: []any{map[string]any{"kind": "toxicity"}},
		SkillVersionIDs: []string{"s1", "s2"}, Servers: []agents.ServerPin{{ServerID: "srv", ServerVersionID: "ver", Tools: []string{"a", "b"}}}, SubAgentReleaseIDs: []string{"a1"},
	}
	out := specFromProto(specToProto(in))
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip changed the spec:\n in  %+v\n out %+v", in, out)
	}
	if got := specFromProto(nil); !reflect.DeepEqual(got, agents.Spec{}) {
		t.Fatalf("a nil spec = %+v", got)
	}
	empty := specFromProto(specToProto(agents.Spec{ModelVersionID: "m"}))
	if empty.Temperature != nil || empty.MaxSteps != nil || empty.InterruptOn != nil {
		t.Fatalf("absent values appeared: %+v", empty)
	}
}

func TestActorComesFromTheVerifiedPrincipalOnly(t *testing.T) {
	if _, err := actorFrom(context.Background(), "acct"); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("no principal = %v, want Unauthenticated", err)
	}
	ctx := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: "u1"})
	a, err := actorFrom(ctx, "acct-9")
	if err != nil || a.UserID != "u1" || a.AccountID != "acct-9" {
		t.Fatalf("actor = %+v, %v", a, err)
	}
	if _, err := adminFrom(context.Background()); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("no principal for an admin call = %v", err)
	}
	_ = controlplanev1.Agent{}
}

func TestAVersionConflictIsAbortedWithTheVersionsInTheErrorInfo(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st := status.Convert(toStatus(context.Background(), log, "update", fmt.Errorf("x: %w", core.NewVersionConflict("agent draft", 4, 2, "the draft is at revision %d, not %d", 4, 2))))
	if st.Code() != codes.Aborted {
		t.Fatalf("code = %v, want Aborted", st.Code())
	}
	var info *errdetails.ErrorInfo
	for _, d := range st.Details() {
		if i, ok := d.(*errdetails.ErrorInfo); ok {
			info = i
		}
	}
	if info == nil || info.GetReason() != "VERSION_CONFLICT" || info.GetDomain() != "robotelos.controlplane.v1" ||
		info.GetMetadata()["resource"] != "agent draft" || info.GetMetadata()["current_version"] != "4" || info.GetMetadata()["attempted_version"] != "2" {
		t.Fatalf("details = %v", st.Details())
	}
	// A conflict that is no stale version (a name that exists) stays a plain ABORTED without that reason.
	plain := status.Convert(toStatus(context.Background(), log, "create", core.Errorf(core.ErrConflict, "a fleet named x already exists")))
	if plain.Code() != codes.Aborted || len(plain.Details()) != 0 {
		t.Fatalf("plain conflict = %v %v", plain.Code(), plain.Details())
	}
}
