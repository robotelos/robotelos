// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package models gives the conversation path its language models, through Genkit Go
// (docs/adr/0009-genkit-for-model-access-tools-and-skills.md). It implements the seams that
// other packages define (interaction.Model, narrator.Model) and keeps Genkit types out of
// them. A model proposes; it never gets tools here, and it is asked once per call: the
// retry policy belongs to the caller, so nothing is repeated behind the engine's back.
//
// Every call is limited to the JSON schema of its answer where the provider can do that.
// Genkit's Ollama plugin sends only "json", which measured much worse on a local model
// (the interpreter went from 28 of 28 to 22 of 28 exact, with five unusable answers), so
// the schema is put into the request by the transport (see schemaTransport) until the
// plugin can do it itself.
package models

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/core/tracing"
	"github.com/firebase/genkit/go/genkit"
	gollama "github.com/firebase/genkit/go/plugins/ollama"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/robotelos/robotelos/protocol/usage"
	"github.com/robotelos/robotelos/runtime/dataplane/foreign"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// Spec names one model and how it samples.
type Spec struct {
	Name        string  // for example qwen3:8b
	Temperature float64 // 0 for a classification
	NumCtx      int     // the context window an Ollama server is asked for, in tokens; 0: that of the Config
	// Seed is sent with the structured calls to Ollama; nil: none is sent. ReAct steps and Azure send none.
	Seed *int
}

// Config configures the models of the path. The interpreter and the narrator should be
// small and fast.
type Config struct {
	// Provider is ProviderOllama (the default when empty) or ProviderAzure.
	Provider  string
	OllamaURL string      // for example http://127.0.0.1:11434
	Azure     AzureConfig // read when Provider is ProviderAzure
	// NumCtx is the context window an Ollama server is asked for by every call whose Spec names none, in tokens; 0: the server's own.
	// One size serves every role, because Ollama loads a model again when the size changes between two calls.
	NumCtx      int
	Interpreter Spec
	Narrator    Spec
	// Planner is the model that proposes plans; it is optional, and Propose refuses to run
	// without it.
	Planner Spec
	// ReAct is the model used for tool-requesting agent steps.
	ReAct Spec
	// Timeout bounds one call; zero selects two minutes.
	Timeout time.Duration
	// Telemetry is where the calls are recorded; the zero value selects the process-wide providers.
	Telemetry obs.Providers
	// DigestKey keys the digest of each request on its span; without one there is no digest.
	DigestKey DigestKey
	// Usage records one row per call for the tenant's usage (ADR 0041). Nil records nothing; a platform
	// role that serves a tenant passes one, and a call with no origin is counted as unattributed.
	Usage UsageRecorder
	// Gate refuses a call before it reaches the provider when the origin's account or member has reached a limit (ADR 0041, slice
	// S6). Nil admits everything. A call with no origin is not gated, and a gate that cannot decide lets the call run.
	Gate usage.Gate
}

// Models are the language models of the path.
type Models struct {
	g   *genkit.Genkit
	cfg Config
	tel *callTelemetry
}

// Open starts model access, in the entry point. A server calls it once per process. The e2e runner calls it twice when it has both a model
// user and a judge, which differ in server and model: each call is a genkit.Init of its own and installs its own handler for interrupt
// signals. In Genkit's developer mode every Init also starts a reflection server, and genkit panics when that cannot start, or when the
// context ends meanwhile (genkit v1.14.0, genkit.go); Open returns that as an error.
func Open(ctx context.Context, cfg Config) (*Models, error) {
	if cfg.Provider == "" {
		cfg.Provider = ProviderOllama
	}
	switch {
	case cfg.Provider == ProviderOllama && cfg.OllamaURL == "":
		return nil, errors.New("models: the address of the Ollama server is required")
	case cfg.Provider == ProviderAzure && len(checkAzure(cfg.Azure)) > 0:
		return nil, errors.New("models: the Azure endpoint and key are required: " + strings.Join(checkAzure(cfg.Azure), "; "))
	case cfg.Provider != ProviderOllama && cfg.Provider != ProviderAzure:
		return nil, fmt.Errorf("models: unknown provider %q", cfg.Provider)
	case cfg.Interpreter.Name == "" && cfg.Narrator.Name == "" && cfg.Planner.Name == "" && cfg.ReAct.Name == "":
		return nil, errors.New("models: at least one model must be configured")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	// Genkit's own spans carry the whole prompt and answer, and it sends them to the global tracer
	// provider unless told otherwise, so it gets one that records nothing. This is process-wide
	// and must stay non-nil: nil restores the default. The spans of this package are not Genkit's.
	tracing.SetInstrumentation(&tracing.OTelInstrumentation{TracerProvider: noop.NewTracerProvider()})
	if cfg.Provider == ProviderAzure {
		g, err := initGenkit(ctx, genkit.WithPlugins(azurePlugin(cfg.Azure, timeout), azureReActPlugin(cfg.Azure, timeout)))
		if err != nil {
			return nil, err
		}
		return &Models{g: g, cfg: cfg, tel: newCallTelemetry(cfg.Telemetry, cfg.Usage, cfg.Gate)}, nil
	}
	plugin := &gollama.Ollama{
		ServerAddress: cfg.OllamaURL, Timeout: int(timeout.Seconds()),
		HTTPClient: &http.Client{Transport: schemaTransport{base: http.DefaultTransport}},
	}
	g, err := initGenkit(ctx, genkit.WithPlugins(plugin))
	if err != nil {
		return nil, err
	}
	return &Models{g: g, cfg: cfg, tel: newCallTelemetry(cfg.Telemetry, cfg.Usage, cfg.Gate)}, nil
}

// settingName matches the name of an environment variable: genkit's panics may carry one, and an error of
// this package names none.
var settingName = regexp.MustCompile(`\b[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+\b`)

// initGenkit is genkit.Init with its panic, which is how it reports a failure, turned into an error.
func initGenkit(ctx context.Context, opts ...genkit.GenkitOption) (g *genkit.Genkit, err error) {
	defer func() {
		p := recover()
		if p == nil {
			return
		}
		cause := settingName.ReplaceAllString(fmt.Sprint(p), "a setting")
		if done := ctx.Err(); done != nil {
			err = fmt.Errorf("models: start model access: %w (%s)", done, cause)
			return
		}
		err = errors.New("models: start model access: " + cause)
	}()
	return genkit.Init(ctx, opts...), nil
}

// WithPlannerSeed is m with a seed for the calls of the planner model; m is not changed and both share the model access.
func (m *Models) WithPlannerSeed(seed int) *Models {
	out := *m
	out.cfg.Planner.Seed = &seed
	return &out
}

// Interpreter returns the model of the interaction interpreter.
func (m *Models) Interpreter() interaction.Model { return interpreterModel{m} }

// Narrator returns the model of the narrator.
func (m *Models) Narrator() narrator.Model { return narratorModel{m} }

// Chooser returns the model that picks which piece of work a wish is about. It uses the model of the interpreter: the question is as short
// and as structured, and runs on the same path of a person who is waiting.
func (m *Models) Chooser() interaction.ChooserModel { return chooserModel{m} }

type interpreterModel struct{ m *Models }

type chooserModel struct{ m *Models }

// Choose implements interaction.ChooserModel.
func (c chooserModel) Choose(ctx context.Context, req interaction.ChooseRequest) (json.RawMessage, error) {
	if err := configured(c.m.cfg.Interpreter, "interpreter"); err != nil {
		return nil, err
	}
	return c.m.generate(ctx, "chooser", c.m.cfg.Interpreter, req.SystemPrompt, interaction.RenderChoose(req), chooserSchema(req.Candidates))
}

// Infer implements interaction.Model.
func (i interpreterModel) Infer(ctx context.Context, req interaction.Request) (json.RawMessage, error) {
	if err := configured(i.m.cfg.Interpreter, "interpreter"); err != nil {
		return nil, err
	}
	return i.m.generate(ctx, "interpreter", i.m.cfg.Interpreter, req.SystemPrompt, interaction.Render(req), interpretationSchema(req.AsksDate(), req.AsksTime()))
}

type narratorModel struct{ m *Models }

// Generate implements narrator.Model.
func (n narratorModel) Generate(ctx context.Context, req narrator.Request) (json.RawMessage, error) {
	if err := configured(n.m.cfg.Narrator, "narrator"); err != nil {
		return nil, err
	}
	// The schema offers only the kinds the facts allow. None allowed is a fault of the request, not of
	// the provider: nothing is sent and it is not an outage.
	kinds := narrator.AllowedAsserts(req.Facts)
	if len(kinds) == 0 {
		return nil, errors.New("models: the narrator's facts allow no kind of assertion")
	}
	return n.m.generate(ctx, "narrator", n.m.cfg.Narrator, req.Prompt.Text, narrator.Render(req), messageSchema(kinds))
}

// Contacts returns the model that says which contact details a person asked for: the narrator's, for the answer is part of its message.
func (m *Models) Contacts() narrator.ContactModel { return contactModel{m} }

type contactModel struct{ m *Models }

// Contacts implements narrator.ContactModel.
func (c contactModel) Contacts(ctx context.Context, words string) ([]string, error) {
	if err := configured(c.m.cfg.Narrator, "narrator"); err != nil {
		return nil, err
	}
	raw, err := c.m.generate(ctx, "contacts", c.m.cfg.Narrator, prompts.ContactRequest().Text, narrator.RenderWords(words), contactSchema())
	if err != nil {
		return nil, err
	}
	var asked map[string]bool
	if err := json.Unmarshal(raw, &asked); err != nil {
		return nil, fmt.Errorf("models: the contact details asked for: %w", err)
	}
	return slices.DeleteFunc(foreign.ContactKinds(), func(kind string) bool { return !asked[kind] }), nil
}

// ErrEndless means that a model did not stop writing within the limit of its role (answerLimits). It is a call that failed.
var ErrEndless = errors.New("models: the answer did not end within its limit")

// answerLimits are the most tokens an answer may have, by role. A small model sometimes does not stop, and would write until its context
// window is full while the person waits (robotelos/robotelos#921). Each limit is several times what the longest good answer needs: a
// message has at most narrator.MaxTextRunes characters, a plan a few steps.
var answerLimits = map[string]int{"narrator": 2048, "interpreter": 1024, "chooser": 512, "contacts": 512, "planner": 4096}

// defaultAnswerLimit is the limit of a role that has none of its own.
const defaultAnswerLimit = 2048

func answerLimit(role string) int { return cmp.Or(answerLimits[role], defaultAnswerLimit) }

// generate asks one model once and returns its answer as raw JSON. Thinking is off: these
// are short, structured answers on the path of a person who is waiting.
func (m *Models) generate(ctx context.Context, role string, spec Spec, system, user string, schema any) (json.RawMessage, error) {
	var out json.RawMessage
	digest := requestDigest(m.cfg.DigestKey, spec, system, user, schema)
	err := m.tel.observe(ctx, role, m.cfg.Provider, spec.Name, digest, func(ctx context.Context) (usage *ai.GenerationUsage, err error) {
		out, usage, err = m.generateRaw(ctx, spec, system, user, schema, answerLimit(role))
		return usage, err
	})
	return out, err
}

// ollamaOptions are the options of one call to Ollama.
func (m *Models) ollamaOptions(spec Spec) *gollama.GenerateContentConfig {
	temperature := spec.Temperature
	options := &gollama.GenerateContentConfig{Think: gollama.ThinkEnabled(false), Temperature: &temperature, Seed: spec.Seed}
	if n := cmp.Or(spec.NumCtx, m.cfg.NumCtx); n > 0 {
		options.NumCtx = &n
	}
	return options
}

func (m *Models) generateRaw(ctx context.Context, spec Spec, system, user string, schema any, limit int) (json.RawMessage, *ai.GenerationUsage, error) {
	temperature := spec.Temperature
	if m.cfg.Provider == ProviderAzure {
		resp, err := genkit.Generate(withTemperature(withSchema(ctx, schema), temperature), m.g,
			ai.WithModelName("openai/"+spec.Name), ai.WithSystem(system), ai.WithPrompt(user))
		if err != nil {
			return nil, nil, fmt.Errorf("models: generate with %s: %w", spec.Name, err)
		}
		return json.RawMessage(resp.Text()), resp.Usage, nil
	}
	options := m.ollamaOptions(spec)
	options.NumPredict = &limit
	resp, err := genkit.Generate(withSchema(ctx, schema), m.g,
		ai.WithModelName("ollama/"+spec.Name), ai.WithSystem(system), ai.WithPrompt(user),
		ai.WithConfig(options),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("models: generate with %s: %w", spec.Name, err)
	}
	// The plugin does not say why an answer ended; one that is as long as it may be was cut off, or ended just there.
	if resp.Usage != nil && resp.Usage.OutputTokens >= limit {
		return nil, resp.Usage, fmt.Errorf("%w: %s wrote %d tokens", ErrEndless, spec.Name, resp.Usage.OutputTokens)
	}
	return json.RawMessage(resp.Text()), resp.Usage, nil
}

// ProposeRequest is one structured call: the instruction, the data and the schema that the
// answer must follow. The caller owns the prompt and the schema, so this package needs
// neither the planner nor the engine.
type ProposeRequest struct {
	System string
	User   string
	Schema json.RawMessage
	// Unwrap names a member of the root object whose value is the answer. Providers that
	// accept structured output only for an object at the root get a wrapper; it is removed here.
	Unwrap string
}

// Propose asks the planner model once and returns its answer as raw JSON, limited by the
// schema. It never retries: a repair is a new call decided by the caller.
func (m *Models) Propose(ctx context.Context, req ProposeRequest) (json.RawMessage, error) {
	if err := configured(m.cfg.Planner, "planner"); err != nil {
		return nil, err
	}
	if len(req.Schema) == 0 {
		return nil, errors.New("models: a proposal must be limited by a schema")
	}
	raw, err := m.generate(ctx, "planner", m.cfg.Planner, req.System, req.User, req.Schema)
	if err != nil {
		return nil, err
	}
	if req.Unwrap == "" {
		return raw, nil
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("models: the answer is not an object: %w", err)
	}
	inner, ok := root[req.Unwrap]
	if !ok {
		return nil, fmt.Errorf("models: the answer has no %q member", req.Unwrap)
	}
	return inner, nil
}
