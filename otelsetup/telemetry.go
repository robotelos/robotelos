// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package otelsetup installs the OpenTelemetry SDK for a Robotelos process: the
// resource, the trace, metric and log pipelines, and the logger that feeds them.
// The libraries only use the OpenTelemetry API (ADR 0006); this is the one place
// that chooses what happens to the data.
//
// Configuration is the standard OpenTelemetry environment:
//
//	OTEL_SDK_DISABLED=true                    install nothing
//	OTEL_SERVICE_NAME, OTEL_RESOURCE_ATTRIBUTES
//	OTEL_EXPORTER_OTLP_ENDPOINT (and _PROTOCOL, _HEADERS, per-signal variants)
//	OTEL_TRACES_EXPORTER, OTEL_METRICS_EXPORTER, OTEL_LOGS_EXPORTER
//	                                          otlp, console, none (and prometheus for metrics)
//	OTEL_TRACES_SAMPLER, OTEL_TRACES_SAMPLER_ARG
//
// A signal is exported only if it is asked for: its *_EXPORTER variable is set,
// or an OTLP endpoint is. With no configuration at all, nothing leaves the
// process and the logs go to standard output as JSON.
package otelsetup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/contrib/exporters/autoexport"
	"go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// Config says who the process is.
type Config struct {
	ServiceName    string    // for example "robotelos-gateway"; OTEL_SERVICE_NAME overrides it
	ServiceVersion string    // the build version
	Stdout         io.Writer // where JSON logs go; os.Stdout if nil
	LogLevel       slog.Level

	// Sampler overrides the sampler the OTEL_TRACES_SAMPLER variables select.
	Sampler sdktrace.Sampler
	// SpanFilter, if set, decides which finished spans are exported: return false
	// to drop one. It sees the whole span, so it can filter by name, attribute or
	// status. A panic in it is treated as "keep".
	SpanFilter func(sdktrace.ReadOnlySpan) bool
	// SpanProcessors see every span as it starts and ends, in order, before the
	// exporter. They can add attributes at start (an enricher); they cannot drop
	// a span, which is what SpanFilter is for.
	SpanProcessors []sdktrace.SpanProcessor
	// ResourceAttributes are added to the process's resource (for example the
	// deployment environment), after the ones from OTEL_RESOURCE_ATTRIBUTES.
	ResourceAttributes []attribute.KeyValue
}

// Telemetry is what Setup installed.
type Telemetry struct {
	// Logger writes JSON to standard output and, when logs are exported, to the
	// OpenTelemetry logs pipeline with the trace and span ids of the active span
	// (use the *Context methods so the span is known).
	Logger *slog.Logger
	// Shutdown flushes and stops the exporters. Call it last, after the server has
	// stopped, so the final spans and logs are delivered.
	Shutdown func(ctx context.Context) error
}

// setupFailureFlush bounds the flush of the providers a failed Setup had already installed.
var setupFailureFlush = 5 * time.Second

func envSet(k string) bool { return strings.TrimSpace(os.Getenv(k)) != "" }

// asked reports whether a signal should be exported: its exporter variable names
// something other than none, or an OTLP endpoint is configured.
func asked(exporterVar, signalEndpoint string) bool {
	if v := strings.TrimSpace(os.Getenv(exporterVar)); v != "" {
		return !strings.EqualFold(v, "none")
	}
	return envSet("OTEL_EXPORTER_OTLP_ENDPOINT") || envSet(signalEndpoint)
}

// Setup installs the SDK from the environment. It never fails the process for
// an exporter that is unreachable; export errors are reported through the
// OpenTelemetry error handler (to the logger). It does fail for an invalid
// configuration, such as an unknown exporter name.
func Setup(ctx context.Context, cfg Config) (*Telemetry, error) {
	out := cfg.Stdout
	if out == nil {
		out = os.Stdout
	}
	stdout := slog.NewJSONHandler(out, &slog.HandlerOptions{Level: cfg.LogLevel})

	if strings.EqualFold(os.Getenv("OTEL_SDK_DISABLED"), "true") {
		return &Telemetry{
			Logger:   slog.New(traceHandler{stdout}),
			Shutdown: func(context.Context) error { return nil },
		}, nil
	}

	res, err := resource.New(ctx,
		resource.WithFromEnv(),
		resource.WithTelemetrySDK(),
		resource.WithAttributes(
			attribute.String("service.name", defaultString(os.Getenv("OTEL_SERVICE_NAME"), cfg.ServiceName)),
			attribute.String("service.version", cfg.ServiceVersion),
			attribute.String("service.instance.id", instanceID()),
		),
		resource.WithAttributes(cfg.ResourceAttributes...))
	if err != nil {
		return nil, fmt.Errorf("build telemetry resource: %w", err)
	}

	var shutdowns []func(context.Context) error
	finish := func(ctx context.Context) error { return shutdownAll(ctx, shutdowns) }
	fail := func(err error) (*Telemetry, error) {
		fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), setupFailureFlush)
		defer cancel()
		_ = finish(fctx)
		return nil, err
	}

	// Context propagation: W3C trace context and baggage.
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))

	if asked("OTEL_TRACES_EXPORTER", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") {
		exp, err := autoexport.NewSpanExporter(ctx)
		if err != nil {
			return fail(err)
		}
		if cfg.SpanFilter != nil {
			exp = filteringExporter{SpanExporter: exp, keep: cfg.SpanFilter}
		}
		opts := []sdktrace.TracerProviderOption{sdktrace.WithResource(res)}
		if cfg.Sampler != nil {
			opts = append(opts, sdktrace.WithSampler(cfg.Sampler))
		}
		// Processors added first run first; the exporter's batcher runs last.
		for _, p := range cfg.SpanProcessors {
			opts = append(opts, sdktrace.WithSpanProcessor(p))
		}
		opts = append(opts, sdktrace.WithBatcher(exp))
		tp := sdktrace.NewTracerProvider(opts...)
		otel.SetTracerProvider(tp)
		shutdowns = append(shutdowns, tp.Shutdown)
	}
	if asked("OTEL_METRICS_EXPORTER", "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT") {
		reader, err := autoexport.NewMetricReader(ctx)
		if err != nil {
			return fail(err)
		}
		mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader), sdkmetric.WithResource(res), sdkmetric.WithView(Views()...))
		otel.SetMeterProvider(mp)
		shutdowns = append(shutdowns, mp.Shutdown)
		// The Go runtime metrics (goroutines, memory, GC), only where metrics are exported.
		if err := runtime.Start(runtime.WithMeterProvider(mp)); err != nil {
			return fail(fmt.Errorf("start the runtime metrics: %w", err))
		}
	}

	handlers := []slog.Handler{traceHandler{stdout}}
	if asked("OTEL_LOGS_EXPORTER", "OTEL_EXPORTER_OTLP_LOGS_ENDPOINT") {
		exp, err := autoexport.NewLogExporter(ctx)
		if err != nil {
			return fail(err)
		}
		lp := sdklog.NewLoggerProvider(sdklog.WithProcessor(sdklog.NewBatchProcessor(exp)), sdklog.WithResource(res))
		otel.SetLoggerProvider(lp)
		shutdowns = append(shutdowns, lp.Shutdown)
		handlers = append(handlers, otelslog.NewHandler(defaultString(cfg.ServiceName, "robotelos"), otelslog.WithLoggerProvider(lp)))
	}

	logger := slog.New(slog.NewMultiHandler(handlers...))
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		logger.Warn("telemetry export", "error", err)
	}))
	return &Telemetry{Logger: logger, Shutdown: finish}, nil
}

// shutdownAll shuts the providers down at once, so a slow one does not use up the time of another, and returns when
// all have ended or ctx is done, whichever is first. A provider whose processor or exporter ignores ctx is left behind
// in its goroutine and reported with ctx's error; the others' errors are joined.
func shutdownAll(ctx context.Context, shutdowns []func(context.Context) error) error {
	errs := make(chan error, len(shutdowns))
	for _, shutdown := range shutdowns {
		go func() { errs <- shutdown(ctx) }()
	}
	return collect(ctx, errs, len(shutdowns))
}

// collect gathers n results from errs until ctx is done. When ctx ends it still takes the results already delivered,
// and reports the flush as cut only if one is missing.
func collect(ctx context.Context, errs <-chan error, n int) error {
	var joined []error
	for got := 0; got < n; got++ {
		select {
		case err := <-errs:
			joined = append(joined, err)
		case <-ctx.Done():
			for ; got < n; got++ {
				select {
				case err := <-errs:
					joined = append(joined, err)
				default:
					joined = append(joined, fmt.Errorf("telemetry flush cut at its deadline: %w", context.Cause(ctx)))
					return errors.Join(joined...)
				}
			}
			return errors.Join(joined...)
		}
	}
	return errors.Join(joined...)
}

// filteringExporter drops the spans a filter rejects before they are exported.
type filteringExporter struct {
	sdktrace.SpanExporter
	keep func(sdktrace.ReadOnlySpan) bool
}

func (f filteringExporter) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	kept := make([]sdktrace.ReadOnlySpan, 0, len(spans))
	for _, s := range spans {
		if f.allows(s) {
			kept = append(kept, s)
		}
	}
	if len(kept) == 0 {
		return nil
	}
	if err := f.SpanExporter.ExportSpans(ctx, kept); err != nil {
		return fmt.Errorf("export spans: %w", err)
	}
	return nil
}

func (f filteringExporter) allows(s sdktrace.ReadOnlySpan) (keep bool) {
	defer func() {
		if recover() != nil {
			keep = true
		}
	}()
	return f.keep(s)
}

func defaultString(v, def string) string {
	if v != "" {
		return v
	}
	return def
}

func instanceID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// traceHandler adds trace_id and span_id to a record when its context carries a
// valid span, so a log line found in standard output can be matched to a trace.
type traceHandler struct{ slog.Handler }

func (h traceHandler) Handle(ctx context.Context, r slog.Record) error {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		r.AddAttrs(slog.String("trace_id", sc.TraceID().String()), slog.String("span_id", sc.SpanID().String()))
	}
	if err := h.Handler.Handle(ctx, r); err != nil {
		return fmt.Errorf("handle log record: %w", err)
	}
	return nil
}

func (h traceHandler) WithAttrs(a []slog.Attr) slog.Handler {
	return traceHandler{h.Handler.WithAttrs(a)}
}

func (h traceHandler) WithGroup(n string) slog.Handler { return traceHandler{h.Handler.WithGroup(n)} }
