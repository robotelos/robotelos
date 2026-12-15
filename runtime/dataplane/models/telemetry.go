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
}

// tokenBuckets are the bucket bounds of gen_ai.client.token.usage, the powers of 4 from 1 to 67108864
// that the GenAI semantic conventions advise.
var tokenBuckets = []float64{1, 4, 16, 64, 256, 1024, 4096, 16384, 65536, 262144, 1048576, 4194304, 16777216, 67108864}

func newCallTelemetry(p obs.Providers) *callTelemetry {
	m := p.MeterOf(obs.ScopeModels)
	calls, _ := m.Int64Counter("robotelos.model.calls", metric.WithDescription("Calls to a language model"), metric.WithUnit("{call}"))
	d, _ := m.Float64Histogram("robotelos.model.duration", metric.WithDescription("Time of a call to a language model"), metric.WithUnit("s"))
	// The GenAI histogram, with this project's bounded attribute names for role and provider instead of
	// the convention's (docs/architecture/observability.md).
	tokens, _ := m.Int64Histogram("gen_ai.client.token.usage", metric.WithDescription("Tokens of one call to a language model per direction, as the provider states them"),
		metric.WithUnit("{token}"), metric.WithExplicitBucketBoundaries(tokenBuckets...))
	return &callTelemetry{tracer: p.TracerOf(obs.ScopeModels), calls: calls, duration: d, tokens: tokens}
}

// observe runs one call as a span and records its numbers. The model name is the operator's
// configuration, not what a person said, so it may be an attribute. The digest ("" for none) goes on
// the span only. The call returns the usage that the provider stated, which counts only if it succeeded.
func (c *callTelemetry) observe(ctx context.Context, role, provider, model, digest string, call func(context.Context) (*ai.GenerationUsage, error)) error {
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
	attrs = append(attrs, obs.KeyResult.String(result))
	c.calls.Add(ctx, 1, metric.WithAttributes(attrs...))
	c.duration.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(obs.KeyRole.String(role), obs.KeyProvider.String(provider)))
	span.End()
	return err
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
