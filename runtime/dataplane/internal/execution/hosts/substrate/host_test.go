// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package substrate

import (
	"context"
	"errors"
	"strings"
	"testing"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/robotelos/robotelos/api/robotelos/execution"
)

// fakeControl implements only the ateapi.ControlClient methods the provider
// calls; any other method panics because the embedded interface is nil.
type fakeControl struct {
	ateapi.ControlClient

	created    *ateapi.CreateActorRequest
	createErr  error
	getActor   *ateapi.Actor
	getErr     error
	resumeErr  error
	suspendErr error
	resumed    *ateapi.ObjectRef
	suspended  *ateapi.ObjectRef
}

func (f *fakeControl) CreateActor(_ context.Context, req *ateapi.CreateActorRequest, _ ...grpc.CallOption) (*ateapi.Actor, error) {
	f.created = req
	if f.createErr != nil {
		return nil, f.createErr
	}
	return req.GetActor(), nil
}

func (f *fakeControl) GetActor(_ context.Context, _ *ateapi.GetActorRequest, _ ...grpc.CallOption) (*ateapi.Actor, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	return f.getActor, nil
}

func (f *fakeControl) ResumeActor(_ context.Context, req *ateapi.ResumeActorRequest, _ ...grpc.CallOption) (*ateapi.ResumeActorResponse, error) {
	f.resumed = req.GetActor()
	return &ateapi.ResumeActorResponse{}, f.resumeErr
}

func (f *fakeControl) SuspendActor(_ context.Context, req *ateapi.SuspendActorRequest, _ ...grpc.CallOption) (*ateapi.SuspendActorResponse, error) {
	f.suspended = req.GetActor()
	return &ateapi.SuspendActorResponse{}, f.suspendErr
}

func newTestHost(t *testing.T, client ateapi.ControlClient) *Host {
	t.Helper()
	p, err := New(client, Config{Atespace: "team-a", TemplateAtespace: "templates", TemplateName: "counter"})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestEnsureCreatesActorFromTemplate(t *testing.T) {
	fake := &fakeControl{}
	p := newTestHost(t, fake)

	id, err := p.Ensure(context.Background(), "run-1")
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if want := actorName("run-1"); string(id) != want {
		t.Fatalf("actor ID = %q, want %q", id, want)
	}
	actor := fake.created.GetActor()
	if got := actor.GetMetadata().GetAtespace(); got != "team-a" {
		t.Fatalf("actor atespace = %q, want team-a", got)
	}
	if got := actor.GetActorTemplate(); got.GetAtespace() != "templates" || got.GetName() != "counter" {
		t.Fatalf("actor template = %+v, want templates/counter", got)
	}
}

func TestEnsureReusesExistingActor(t *testing.T) {
	fake := &fakeControl{
		createErr: status.Error(codes.AlreadyExists, "exists"),
		getActor: &ateapi.Actor{Metadata: &ateapi.ResourceMetadata{
			Atespace: "team-a", Name: actorName("run-1"),
		}},
	}
	p := newTestHost(t, fake)

	id, err := p.Ensure(context.Background(), "run-1")
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if string(id) != actorName("run-1") {
		t.Fatalf("actor ID = %q, want %q", id, actorName("run-1"))
	}
}

func TestEnsureRejectsIDsThatOverflowActorName(t *testing.T) {
	p := newTestHost(t, &fakeControl{})

	// 26 bytes is the longest ID that fits a 63-character DNS label with the Robotelos prefix.
	if _, err := p.Ensure(context.Background(), execution.ExecutionID(strings.Repeat("a", 26))); err != nil {
		t.Fatalf("26-byte ID rejected: %v", err)
	}
	_, err := p.Ensure(context.Background(), execution.ExecutionID(strings.Repeat("a", 27)))
	if !errors.Is(err, execution.ErrInvalidRequest) {
		t.Fatalf("27-byte ID error = %v, want ErrInvalidRequest", err)
	}
}

func TestResourceExhaustionMapsToNoCapacity(t *testing.T) {
	fake := &fakeControl{resumeErr: status.Error(codes.ResourceExhausted, "no worker")}
	p := newTestHost(t, fake)

	err := p.Resume(context.Background(), "robotelos-00")
	if !errors.Is(err, execution.ErrNoCapacity) {
		t.Fatalf("Resume error = %v, want ErrNoCapacity", err)
	}
}

func TestResumeAndSuspendUseAtespaceReference(t *testing.T) {
	fake := &fakeControl{}
	p := newTestHost(t, fake)

	if err := p.Resume(context.Background(), "robotelos-00"); err != nil {
		t.Fatal(err)
	}
	if err := p.Suspend(context.Background(), "robotelos-00"); err != nil {
		t.Fatal(err)
	}
	for name, ref := range map[string]*ateapi.ObjectRef{"resume": fake.resumed, "suspend": fake.suspended} {
		if ref.GetAtespace() != "team-a" || ref.GetName() != "robotelos-00" {
			t.Fatalf("%s ref = %+v, want team-a/robotelos-00", name, ref)
		}
	}
}

func TestInspectMapsActorStates(t *testing.T) {
	cases := map[ateapi.ActorState]execution.State{
		ateapi.ActorState_ACTOR_STATE_RUNNING:   execution.StateRunning,
		ateapi.ActorState_ACTOR_STATE_SUSPENDED: execution.StateWaiting,
		ateapi.ActorState_ACTOR_STATE_CRASHED:   execution.StateUnknown,
	}
	for state, want := range cases {
		fake := &fakeControl{getActor: &ateapi.Actor{Status: &ateapi.ActorStatus{State: state}}}
		got, err := newTestHost(t, fake).Inspect(context.Background(), "robotelos-00")
		if err != nil {
			t.Fatal(err)
		}
		if got.State != want {
			t.Fatalf("state %v mapped to %q, want %q", state, got.State, want)
		}
	}
}

func TestEndpointTunnelsToHarnessPortWithTargetActorHeader(t *testing.T) {
	p, err := New(&fakeControl{}, Config{Atespace: "team-a", TemplateAtespace: "templates", TemplateName: "counter", IngressAddress: "ingress.atenet:8444"})
	if err != nil {
		t.Fatal(err)
	}

	ep, err := p.Endpoint(context.Background(), "robotelos-run")
	if err != nil {
		t.Fatal(err)
	}
	if ep.Address != "ingress.atenet:8444" || ep.Tunnel == nil {
		t.Fatalf("endpoint = %+v", ep)
	}
	if ep.Tunnel.Authority != "robotelos-run:9090" || ep.Tunnel.Headers[TargetActorHeader] != "team-a/robotelos-run" {
		t.Fatalf("tunnel = %+v", ep.Tunnel)
	}
	if len(ep.Metadata) != 0 {
		t.Fatalf("unexpected per-call metadata: %v", ep.Metadata)
	}
}

func TestEndpointRequiresIngressAddress(t *testing.T) {
	p := newTestHost(t, &fakeControl{})

	if _, err := p.Endpoint(context.Background(), "robotelos-run"); err == nil {
		t.Fatal("expected an error without an ingress address")
	}
}
