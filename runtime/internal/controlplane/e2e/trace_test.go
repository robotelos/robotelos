//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/obstest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

func spanValue(attrs []attribute.KeyValue, key string) string {
	for _, a := range attrs {
		if string(a.Key) == key {
			return a.Value.String()
		}
	}
	return ""
}

// One pass of an agent is one trace that crosses the network: the agent's reconcile span, its calls
// to the coordinator and the coordinator's own spans (and their database work) all share a trace id,
// so an operator following a slow or failed sync sees both sides.
func TestAnAgentPassAndTheCoordinatorsWorkAreOneTraceOverTheNetwork(t *testing.T) {
	rec := obstest.Install(t)
	s := stack.New(t)
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	srv := startCoordinator(t, s, "127.0.0.1:0")
	a, _ := s.Publish(t, tn, "support")
	if _, err := s.Deploy.Deploy(s.Env.Ctx(), tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	control, err := fleet.Dial(fleet.DialOptions{Address: srv.addr, Credential: fl.Token})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = control.Close() })
	rt, err := fleet.NewDirRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	agent, err := fleet.New(control, rt, nil, nil, fleet.Options{WaitTimeout: 100 * time.Millisecond, MinBackoff: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if err := agent.Reconcile(s.Env.Ctx()); err != nil {
		t.Fatal(err)
	}

	reconcile, ok := rec.Span("robotelos.fleet.reconcile")
	if !ok {
		t.Fatalf("the agent produced no reconcile span; spans: %d", len(rec.Spans()))
	}
	traceID := reconcile.SpanContext.TraceID()
	var server trace.SpanContext
	for _, sp := range rec.Spans() {
		if sp.SpanKind == trace.SpanKindServer && spanValue(sp.Attributes, "rpc.method") == "robotelos.fleet.v1.FleetSync/GetSnapshot" {
			server = sp.SpanContext
		}
	}
	if !server.IsValid() {
		t.Fatalf("the coordinator produced no server span for GetSnapshot; spans: %d", len(rec.Spans()))
	}
	if server.TraceID() != traceID {
		t.Fatalf("the coordinator's span is in trace %s, the agent's pass in %s: the trace does not cross the network", server.TraceID(), traceID)
	}
	var apply bool
	for _, sp := range rec.Spans() {
		if sp.Name == "robotelos.fleet.apply" && sp.SpanContext.TraceID() == traceID && spanValue(sp.Attributes, "robotelos.environment") == "dev" {
			apply = true
		}
	}
	if !apply {
		t.Fatal("the release the agent activated is not in the same trace")
	}
}
