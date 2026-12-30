// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/firebase/genkit/go/ai"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	protocoltelemetry "github.com/robotelos/robotelos/protocol/telemetry"
	"github.com/robotelos/robotelos/protocol/usage"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// The GenAI semantic conventions of OpenTelemetry for a call to a model. The content of the call (the
// prompt, the facts, the answer) is never recorded: docs/architecture/observability.md, principle 3.
const (
	keyGenAIOperation = attribute.Key("gen_ai.operation.name")
	keyGenAIModel     = attribute.Key("gen_ai.request.model")
	keyGenAIInput     = attribute.Key("gen_ai.usage.input_tokens")
	keyGenAIOutput    = attribute.Key("gen_ai.usage.output_tokens")
)

type callTelemetry struct {
	tracer   trace.Tracer
	calls    metric.Int64Counter     // robotelos.model.calls by role, provider, result and error type
	duration metric.Float64Histogram // robotelos.model.duration by role and provider
	tokens   metric.Int64Histogram   // gen_ai.client.token.usage by role, provider and token type
	// usage records one row per call for the tenant's usage (ADR 0041); nil records nothing.
	usage        UsageRecorder
	unattributed metric.Int64Counter // robotelos.usage.unattributed: a call that ran with no origin
	// gate refuses a call before the provider; nil admits all.
	gate       usage.Gate
	refused    metric.Int64Counter // robotelos.usage.refused: a call the gate refused, by reason
	gateFailed metric.Int64Counter // robotelos.usage.gate_failed: a call the gate could not decide, which ran
}

// tokenBuckets are the bucket bounds of gen_ai.client.token.usage, the powers of 4 from 1 to 67108864
// that the GenAI semantic conventions advise.
var tokenBuckets = []float64{1, 4, 16, 64, 256, 1024, 4096, 16384, 65536, 262144, 1048576, 4194304, 16777216, 67108864}

// UsageCall is what a tenant's usage needs of one model call: identifiers and counts, never content.
type UsageCall struct {
	Origin     *usage.Origin
	SourceKey  string
	OccurredAt time.Time
	Provider   string
	Model      string
	// Input counts every input token, the cached ones included. Output and Reasoning do not overlap.
	Input, Output, Cached, Reasoning int64
	// Status is "ok", "failed" (zero tokens) or "unmetered" (the provider stated no usage).
	Status string
}

// UsageRecorder stores the usage of a call. It must not fail the call: a recorder that cannot write
// counts and logs the failure itself.
type UsageRecorder interface {
	RecordUsage(ctx context.Context, call UsageCall)
}

func newCallTelemetry(p obs.Providers, recorder UsageRecorder, gate usage.Gate) *callTelemetry {
	m := p.MeterOf(obs.ScopeModels)
	calls, _ := m.Int64Counter("robotelos.model.calls", metric.WithDescription("Calls to a language model"), metric.WithUnit("{call}"))
	d, _ := m.Float64Histogram("robotelos.model.duration", metric.WithDescription("Time of a call to a language model"), metric.WithUnit("s"))
	// The GenAI histogram, with this project's bounded attribute names for role and provider instead of
	// the convention's (docs/architecture/observability.md).
	tokens, _ := m.Int64Histogram("gen_ai.client.token.usage", metric.WithDescription("Tokens of one call to a language model per direction, as the provider states them"),
		metric.WithUnit("{token}"), metric.WithExplicitBucketBoundaries(tokenBuckets...))
	unattributed, _ := m.Int64Counter("robotelos.usage.unattributed", metric.WithDescription("Model calls that ran with no origin and so recorded no usage"), metric.WithUnit("{call}"))
	refused, _ := m.Int64Counter("robotelos.usage.refused", metric.WithDescription("Model calls the usage gate refused before they reached the provider"), metric.WithUnit("{call}"))
	gateFailed, _ := m.Int64Counter("robotelos.usage.gate_failed", metric.WithDescription("Model calls the usage gate could not decide, which ran"), metric.WithUnit("{call}"))
	return &callTelemetry{tracer: p.TracerOf(obs.ScopeModels), calls: calls, duration: d, tokens: tokens, usage: recorder, unattributed: unattributed, gate: gate, refused: refused, gateFailed: gateFailed}
}

// observe runs one call as a span and records its numbers. The model name is the operator's
// configuration, not what a person said, so it may be an attribute. The digest ("" for none) goes on
// the span only. The call returns the usage that the provider stated, which counts only if it succeeded.
func (c *callTelemetry) observe(ctx context.Context, role, provider, model, digest string, call func(context.Context) (*ai.GenerationUsage, error)) error {
	if err := c.admit(ctx, provider); err != nil {
		return err
	}
	ctx, span := c.tracer.Start(ctx, "chat "+model, trace.WithSpanKind(trace.SpanKindClient), trace.WithAttributes(
		keyGenAIOperation.String("chat"), keyGenAIModel.String(model), obs.KeyRole.String(role), obs.KeyProvider.String(provider)))
	if digest != "" {
		span.SetAttributes(obs.KeyRequestDigest.String(digest))
	}
	start := time.Now()
	usage, err := call(ctx)
	result := "ok"
	attrs := []attribute.KeyValue{obs.KeyRole.String(role), obs.KeyProvider.String(provider)}
	if err != nil {
		result = "error"
		kind := errorType(err)
		attrs = append(attrs, obs.KeyErrorType.String(kind))
		span.SetAttributes(obs.KeyErrorType.String(kind))
		// The text of an error can hold what a person said, so the span says only that it failed.
		span.SetStatus(codes.Error, "the call failed")
	}
	var used int
	if err == nil && usage != nil {
		for _, t := range []struct {
			kind string
			key  attribute.Key
			n    int
		}{{"input", keyGenAIInput, usage.InputTokens}, {"output", keyGenAIOutput, usage.OutputTokens}} {
			if t.n > 0 {
				used += t.n
				span.SetAttributes(t.key.Int(t.n))
				c.tokens.Record(ctx, int64(t.n), metric.WithAttributes(obs.KeyRole.String(role), obs.KeyProvider.String(provider), obs.KeyTokenType.String(t.kind)))
			}
		}
	}
	protocoltelemetry.AddModelCall(ctx, int64(used))
	c.recordUsage(ctx, provider, model, start, usage, err)
	attrs = append(attrs, obs.KeyResult.String(result))
	c.calls.Add(ctx, 1, metric.WithAttributes(attrs...))
	c.duration.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(obs.KeyRole.String(role), obs.KeyProvider.String(provider)))
	span.End()
	return err
}

// admit asks the gate before the provider is reached. A refusal is final and costs nothing; a gate that cannot decide lets the
// call run, because the platform's own calls must not stop for a fault in the limit state. A call with no origin names no account
// and is not gated.
func (c *callTelemetry) admit(ctx context.Context, provider string) error {
	if c.gate == nil {
		return nil
	}
	o, ok := usage.From(ctx)
	if !ok {
		return nil
	}
	err := c.gate.Admit(ctx, o)
	if err == nil {
		return nil
	}
	if limit, ok := errors.AsType[*usage.LimitError](err); ok {
		c.refused.Add(ctx, 1, metric.WithAttributes(obs.KeyProvider.String(provider), attribute.String("reason", limit.Reason)))
		return err
	}
	c.gateFailed.Add(ctx, 1, metric.WithAttributes(obs.KeyProvider.String(provider)))
	return nil
}

// recordUsage hands the call to the usage recorder. A call without an origin cannot be attributed to
// an account, so it is counted and not written.
func (c *callTelemetry) recordUsage(ctx context.Context, provider, model string, at time.Time, u *ai.GenerationUsage, callErr error) {
	if c.usage == nil {
		return
	}
	o, ok := usage.From(ctx)
	if !ok {
		c.unattributed.Add(ctx, 1, metric.WithAttributes(obs.KeyProvider.String(provider)))
		return
	}
	call := UsageCall{Origin: o, SourceKey: o.SourceKey(), OccurredAt: at.UTC(), Provider: provider, Model: model, Status: "ok"}
	switch {
	case callErr != nil:
		call.Status = "failed"
	case u == nil || u.InputTokens+u.OutputTokens+u.ThoughtsTokens == 0:
		call.Status = "unmetered"
	default:
		call.Input, call.Output, call.Cached, call.Reasoning = int64(u.InputTokens), int64(u.OutputTokens), int64(u.CachedContentTokens), int64(u.ThoughtsTokens)
	}
	c.usage.RecordUsage(ctx, call)
}

// requestDigest is HMAC-SHA256, cut to 128 bits, over what decides the answer: model, system message,
// user message, compacted schema and temperature, each preceded by its length so that no two requests
// share an encoding. Equal requests share a digest; without the key nobody can test a guess of the
// text against it. It returns "" without a key, or if the schema is not JSON.
func requestDigest(key DigestKey, spec Spec, system, user string, schema any) string {
	if key == "" {
		return ""
	}
	compact, err := json.Marshal(schema) // compacts raw JSON and sorts the keys of a map
	if err != nil {
		return "" // the call itself reports the unusable schema
	}
	mac := hmac.New(sha256.New, []byte(key))
	for _, field := range []string{spec.Name, system, user, string(compact), strconv.FormatFloat(spec.Temperature, 'g', -1, 64)} {
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(len(field)))
		_, _ = mac.Write(n[:])
		_, _ = mac.Write([]byte(field))
	}
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

func errorType(err error) string {
	switch {
	case IsOutage(err):
		return "unavailable"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "canceled"
	}
	return "request"
}
