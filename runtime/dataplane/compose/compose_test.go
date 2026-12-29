// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package compose_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/runtime/dataplane/compose"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

type nopInterp struct{}

func (nopInterp) Infer(context.Context, interaction.Request) (json.RawMessage, error) {
	return nil, nil
}

type nopNarrator struct{}

func (nopNarrator) Generate(context.Context, narrator.Request) (json.RawMessage, error) {
	return nil, nil
}

type nopPlanner struct{}

func (nopPlanner) Complete(context.Context, engine.ModelRequest) (json.RawMessage, error) {
	return nil, nil
}

type nopProvider struct{}

func (nopProvider) Invoke(context.Context, engine.Call) (json.RawMessage, error) { return nil, nil }
func (nopProvider) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

func models() compose.Models {
	return compose.Models{Interpreter: nopInterp{}, Narrator: nopNarrator{}, Planner: nopPlanner{}}
}

func TestAgentNeedsEveryModelAndItsStore(t *testing.T) {
	good := compose.AgentConfig{
		Conversations: memstore.New(), DB: &sql.DB{}, AgentID: "concierge", Models: models(), Capabilities: []string{"a.b"},
	}
	if _, _, err := compose.Agent(good); err != nil {
		t.Fatalf("a complete configuration must build: %v", err)
	}
	for name, mutate := range map[string]func(*compose.AgentConfig){
		"no store":       func(c *compose.AgentConfig) { c.Conversations = nil },
		"no database":    func(c *compose.AgentConfig) { c.DB = nil },
		"no agent id":    func(c *compose.AgentConfig) { c.AgentID = "" },
		"no interpreter": func(c *compose.AgentConfig) { c.Models.Interpreter = nil },
		"no narrator":    func(c *compose.AgentConfig) { c.Models.Narrator = nil },
	} {
		c := good
		mutate(&c)
		if _, _, err := compose.Agent(c); err == nil {
			t.Errorf("%s: a configuration without it must be refused, not built half-way", name)
		}
	}
}

func engineConfig() compose.EngineConfig {
	return compose.EngineConfig{
		DB: &sql.DB{}, Owner: "engine-1", Conversations: memstore.New(), Models: models(),
		Catalog: emptyCatalog{}, Policy: allowAll{},
		Providers: map[string]engine.Provider{"reminder.create": nopProvider{}},
	}
}

type allowAll struct{}

func (allowAll) Authorize(context.Context, taskplanner.Question) (taskplanner.Ruling, error) {
	return taskplanner.Ruling{}, nil
}

func TestEngineRegistersThePlatformCapabilitiesAndRefusesToLetADomainProviderTakeTheirPlace(t *testing.T) {
	e, err := compose.Engine(engineConfig())
	if err != nil {
		t.Fatalf("a complete configuration must build: %v", err)
	}
	if got := e.Capabilities; !has(got, engine.ReportCapability) || !has(got, "reminder.create") {
		t.Errorf("registered %v: want the domain capability and the platform report capability", got)
	}
	if has(e.Capabilities, engine.ProgressCapability) {
		t.Errorf("progress is registered without presence and a bus: nobody could hear it")
	}

	for _, reserved := range []string{engine.ReportCapability, engine.ProgressCapability} {
		c := engineConfig()
		c.Providers[reserved] = nopProvider{}
		if _, err := compose.Engine(c); err == nil || !strings.Contains(err.Error(), reserved) {
			t.Errorf("a domain provider for %s must be refused by name, got %v", reserved, err)
		}
	}
}

func has(list []string, s string) bool { return slices.Contains(list, s) }

type emptyCatalog struct{}

func (emptyCatalog) Lookup(string) (taskplanner.CapabilityDef, bool) {
	return taskplanner.CapabilityDef{}, false
}

func (emptyCatalog) List() []taskplanner.CapabilityDef { return nil }

type nopStepModel struct{}

func (nopStepModel) Step(context.Context, engine.StepRequest) (engine.StepResult, error) {
	return engine.StepResult{}, nil
}

func TestConversationSayIsRegisteredOnlyWithAStepModel(t *testing.T) {
	b, err := compose.Engine(engineConfig())
	if err != nil {
		t.Fatal(err)
	}
	if has(b.Capabilities, steps.CapSay) {
		t.Errorf("without a step model nothing says an answer: %v", b.Capabilities)
	}

	c := engineConfig()
	c.StepModel = nopStepModel{}
	if b, err = compose.Engine(c); err != nil {
		t.Fatal(err)
	}
	if !has(b.Capabilities, steps.CapSay) {
		t.Errorf("with a step model %s must be registered: %v", steps.CapSay, b.Capabilities)
	}
	if has(b.Capabilities, steps.CapModelStep) {
		t.Errorf("a model step is not a capability provider: %v", b.Capabilities)
	}
}

func TestADomainProviderCannotTakeTheModelStepOrTheAnswer(t *testing.T) {
	for _, reserved := range []string{steps.CapModelStep, steps.CapSay} {
		for name, sm := range map[string]engine.StepModel{"with a step model": nopStepModel{}, "without one": nil} {
			c := engineConfig()
			c.StepModel = sm
			c.Providers[reserved] = nopProvider{}
			if _, err := compose.Engine(c); err == nil || !strings.Contains(err.Error(), reserved) {
				t.Errorf("%s: a domain provider for %s must be refused by name, got %v", name, reserved, err)
			}
		}
	}
}

func TestProgressIsRegisteredOnlyWhereSomeoneCanHearIt(t *testing.T) {
	c := engineConfig()
	c.Presence, c.Bus = memstore.NewPresence(time.Now), memstore.NewBus()
	b, err := compose.Engine(c)
	if err != nil {
		t.Fatal(err)
	}
	if !has(b.Capabilities, engine.ProgressCapability) || b.Emitter == nil {
		t.Errorf("with presence and a bus the progress capability must be registered: %v", b.Capabilities)
	}
	b.Wait() // nothing in flight: returns at once

	c = engineConfig()
	c.Presence = memstore.NewPresence(time.Now) // a bus is missing
	if b, err = compose.Engine(c); err != nil || b.Emitter != nil {
		t.Errorf("presence without a bus must not register progress: %v %v", b, err)
	}
	b.Wait() // no emitter: still safe
	start := time.Now()
	if !b.StopProgress(time.Minute) {
		t.Error("without an emitter StopProgress must report that every line ended")
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("StopProgress without an emitter waited %s", took)
	}
}

func TestEngineRefusesAnIncompleteConfiguration(t *testing.T) {
	for name, mutate := range map[string]func(*compose.EngineConfig){
		"no store to post results to": func(c *compose.EngineConfig) { c.Conversations = nil },
		"no narrator":                 func(c *compose.EngineConfig) { c.Models.Narrator = nil },
		"no planner":                  func(c *compose.EngineConfig) { c.Models.Planner = nil },
		"no owner":                    func(c *compose.EngineConfig) { c.Owner = "" },
		"no database":                 func(c *compose.EngineConfig) { c.DB = nil },
	} {
		c := engineConfig()
		mutate(&c)
		if _, err := compose.Engine(c); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
}
