// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package substrate adapts Agent Substrate's actor control API to Robotelos's
// execution host contract.
package substrate

import (
	"context"
	"errors"
	"fmt"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/robotelos/robotelos/api/robotelos/execution"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/execution/hosts"
)

// Config identifies the pre-provisioned Substrate atespace and immutable actor
// template used for Robotelos execution actors.
type Config struct {
	Atespace         string
	TemplateAtespace string
	TemplateName     string
	// HarnessPort is the port the actor Harness listens on. Calls reach it
	// through an HTTP CONNECT tunnel whose authority names this port.
	HarnessPort int
	// IngressAddress is atenet-router's CONNECT listener (port 8444 in the
	// Substrate install). Required only by Endpoint.
	IngressAddress string
}

// TargetActorHeader selects the actor at Substrate's ingress. Its value is
// "<atespace>/<actor>". This is ate-api's atenet.TargetActorHeader.
const TargetActorHeader = "ate-target-actor"

const DefaultHarnessPort = 9090

// maxActorNameLen is the Kubernetes DNS-label limit Substrate actor names
// must respect. actorName spends nine bytes on its prefix and two hex digits
// per execution ID byte, so execution IDs are limited to 27 bytes.
const maxActorNameLen = 63

var _ hosts.ExecutionHost = (*Host)(nil)

type Host struct {
	client ateapi.ControlClient
	cfg    Config
}

func New(client ateapi.ControlClient, cfg Config) (*Host, error) {
	if client == nil {
		return nil, errors.New("substrate control client is required")
	}
	if cfg.Atespace == "" || cfg.TemplateAtespace == "" || cfg.TemplateName == "" {
		return nil, errors.New("atespace and actor template references are required")
	}
	if cfg.HarnessPort == 0 {
		cfg.HarnessPort = DefaultHarnessPort
	}
	if cfg.HarnessPort < 1 || cfg.HarnessPort > 65535 {
		return nil, errors.New("harness port must be between 1 and 65535")
	}
	return &Host{client: client, cfg: cfg}, nil
}

func (p *Host) Ensure(ctx context.Context, id execution.ExecutionID) (execution.ActorID, error) {
	if id == "" {
		return "", errors.New("execution ID is required")
	}
	name := actorName(id)
	if len(name) > maxActorNameLen {
		return "", fmt.Errorf("%w: execution ID %q is too long for a Substrate actor name", execution.ErrInvalidRequest, id)
	}
	ref := &ateapi.ObjectRef{Atespace: p.cfg.Atespace, Name: name}
	actor, err := p.client.CreateActor(ctx, &ateapi.CreateActorRequest{Actor: &ateapi.Actor{
		Metadata:      &ateapi.ResourceMetadata{Atespace: p.cfg.Atespace, Name: name},
		ActorTemplate: &ateapi.ObjectRef{Atespace: p.cfg.TemplateAtespace, Name: p.cfg.TemplateName},
	}})
	if status.Code(err) == codes.AlreadyExists {
		actor, err = p.client.GetActor(ctx, &ateapi.GetActorRequest{Actor: ref})
	}
	if err != nil {
		return "", fmt.Errorf("ensure Substrate actor %q: %w", name, mapError(err))
	}
	if actor == nil || actor.GetMetadata() == nil || actor.GetMetadata().GetName() == "" {
		return "", errors.New("substrate returned an actor without a name")
	}
	return execution.ActorID(actor.GetMetadata().GetName()), nil
}

func (p *Host) Resume(ctx context.Context, id execution.ActorID) error {
	_, err := p.client.ResumeActor(ctx, &ateapi.ResumeActorRequest{Actor: p.ref(id)})
	if err != nil {
		return fmt.Errorf("resume Substrate actor %q: %w", id, mapError(err))
	}
	return nil
}

func (p *Host) Suspend(ctx context.Context, id execution.ActorID) error {
	_, err := p.client.SuspendActor(ctx, &ateapi.SuspendActorRequest{Actor: p.ref(id)})
	if err != nil {
		return fmt.Errorf("suspend Substrate actor %q: %w", id, mapError(err))
	}
	return nil
}

func (p *Host) Inspect(ctx context.Context, id execution.ActorID) (execution.Status, error) {
	actor, err := p.client.GetActor(ctx, &ateapi.GetActorRequest{Actor: p.ref(id)})
	if err != nil {
		return execution.Status{}, fmt.Errorf("inspect Substrate actor %q: %w", id, mapError(err))
	}
	if actor == nil || actor.GetStatus() == nil {
		return execution.Status{}, errors.New("substrate returned actor without status")
	}
	return execution.Status{ActorID: id, State: actorState(actor.GetStatus().GetState())}, nil
}

// Endpoint returns a CONNECT tunnel through atenet-router's CONNECT listener to
// the Harness port of one actor. The routing header and the port are sent on
// the CONNECT request, as Substrate's router expects for non-default ports.
func (p *Host) Endpoint(_ context.Context, id execution.ActorID) (hosts.Endpoint, error) {
	if p.cfg.IngressAddress == "" {
		return hosts.Endpoint{}, errors.New("substrate ingress address is not configured")
	}
	if id == "" {
		return hosts.Endpoint{}, errors.New("actor ID is required")
	}
	target := p.cfg.Atespace + "/" + string(id)
	return hosts.Endpoint{
		Address: p.cfg.IngressAddress,
		Tunnel: &hosts.Tunnel{
			Authority: fmt.Sprintf("%s:%d", id, p.cfg.HarnessPort),
			Headers:   map[string]string{TargetActorHeader: target},
		},
	}, nil
}

func (p *Host) ref(id execution.ActorID) *ateapi.ObjectRef {
	return &ateapi.ObjectRef{Atespace: p.cfg.Atespace, Name: string(id)}
}

func actorName(id execution.ExecutionID) string {
	// Substrate names are DNS-label-like; escape arbitrary Robotelos IDs reversibly
	// enough for lookup by using a stable hex encoding.
	const hex = "0123456789abcdef"
	b := []byte(id)
	out := make([]byte, len(b)*2)
	for i, v := range b {
		out[2*i], out[2*i+1] = hex[v>>4], hex[v&15]
	}
	return "robotelos-" + string(out)
}

func actorState(state ateapi.ActorState) execution.State {
	switch state {
	case ateapi.ActorState_ACTOR_STATE_RUNNING:
		return execution.StateRunning
	case ateapi.ActorState_ACTOR_STATE_SUSPENDED:
		return execution.StateWaiting
	case ateapi.ActorState_ACTOR_STATE_CRASHED:
		return execution.StateUnknown
	default:
		return execution.StateAccepted
	}
}

func mapError(err error) error {
	if status.Code(err) == codes.ResourceExhausted {
		return fmt.Errorf("%w: %w", execution.ErrNoCapacity, err)
	}
	return err
}
