// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/otelsetup"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
)

const marker = "XYZZYMARKER"

// globalMeter is made once and never replaced: Genkit creates its instruments once per process on
// the global meter, so a second provider would see none of them.
var globalMeter = sync.OnceValue(func() *sdkmetric.ManualReader {
	reader := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader), sdkmetric.WithView(otelsetup.Views()...)))
	return reader
})

// Genkit reports to the global providers by itself. With an exporter installed there, none of the
// words of a call may reach it: not through Genkit's spans and not through its metrics.
func TestGenkitReportsNoContentToTheGlobalProviders(t *testing.T) {
	reader := globalMeter()
	exporter := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() {
		otel.SetTracerProvider(previous)
		_ = tp.Shutdown(context.Background())
	})

	srv := newOllama(t, strings.Replace(interpretation, `"key":"a"`, `"key":"`+marker+`"`, 1))
	m := open(t, srv)
	ctx, turn := tp.Tracer("test").Start(context.Background(), "turn")
	req := interaction.Request{SystemPrompt: "system " + marker, TurnText: "prompt " + marker}
	if raw, err := m.Interpreter().Infer(ctx, req); err != nil || !strings.Contains(string(raw), marker) {
		t.Fatalf("%s %v", raw, err)
	}
	srv.mu.Lock()
	srv.status = http.StatusBadRequest
	srv.mu.Unlock()
	if _, err := m.Interpreter().Infer(ctx, req); err == nil || !strings.Contains(err.Error(), marker) {
		t.Fatalf("the case needs an error whose text holds the marker: %v", err)
	}
	turn.End()

	chats := 0
	for _, s := range exporter.GetSpans() {
		switch s.Name {
		case "chat qwen3:8b":
			chats++
			if s.Parent.SpanID() != turn.SpanContext().SpanID() {
				t.Errorf("the chat span lost its parent: %v", s.Parent.SpanID())
			}
		case "turn":
		default:
			t.Errorf("unexpected span %q of scope %q", s.Name, s.InstrumentationScope.Name)
		}
		if strings.Contains(spanText(s), marker) {
			t.Errorf("span %q holds the content of the call", s.Name)
		}
	}
	if chats != 2 {
		t.Errorf("%d chat spans, want 2", chats)
	}

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	genkit := 0
	for _, sm := range rm.ScopeMetrics {
		if sm.Scope.Name == "genkit" {
			genkit += len(sm.Metrics)
		}
		for _, md := range sm.Metrics {
			if strings.Contains(metricText(md), marker) {
				t.Errorf("metric %s of scope %q holds the content of the call", md.Name, sm.Scope.Name)
			}
		}
	}
	if genkit == 0 {
		t.Error("Genkit recorded no metric, so this test proves nothing about its metrics")
	}
}

// spanText is every word of a span: name, status, attributes and events.
func spanText(s tracetest.SpanStub) string {
	var b strings.Builder
	b.WriteString(s.Name + " " + s.Status.Description)
	for _, kv := range s.Attributes {
		fmt.Fprintf(&b, " %s=%s", kv.Key, kv.Value.String())
	}
	for _, e := range s.Events {
		b.WriteString(" " + e.Name)
		for _, kv := range e.Attributes {
			fmt.Fprintf(&b, " %s=%s", kv.Key, kv.Value.String())
		}
	}
	return b.String()
}

// metricText is every attribute value of a metric, those of its exemplars included.
func metricText(m metricdata.Metrics) string {
	var b strings.Builder
	switch d := m.Data.(type) {
	case metricdata.Sum[int64]:
		for _, p := range d.DataPoints {
			for _, kv := range p.Attributes.ToSlice() {
				b.WriteString(" " + kv.Value.String())
			}
			for _, e := range p.Exemplars {
				for _, kv := range e.FilteredAttributes {
					b.WriteString(" " + kv.Value.String())
				}
			}
		}
	case metricdata.Histogram[int64]:
		for _, p := range d.DataPoints {
			for _, kv := range p.Attributes.ToSlice() {
				b.WriteString(" " + kv.Value.String())
			}
			for _, e := range p.Exemplars {
				for _, kv := range e.FilteredAttributes {
					b.WriteString(" " + kv.Value.String())
				}
			}
		}
	case metricdata.Histogram[float64]:
		for _, p := range d.DataPoints {
			for _, kv := range p.Attributes.ToSlice() {
				b.WriteString(" " + kv.Value.String())
			}
		}
	}
	return b.String()
}

// Genkit's developer mode sends the content of every call to a telemetry server, past any provider
// set here (docs/architecture/observability.md). Nothing of ours may switch it on.
func TestNoCodeOfOursSwitchesOnGenkitDeveloperMode(t *testing.T) {
	names := []string{"GENKIT_ENV", "GENKIT_REFLECTION_ENABLED", "GENKIT_TELEMETRY_SERVER"}
	root := repo.Path(t)
	checked := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			hidden := strings.HasPrefix(name, ".") && name != ".github" && name != ".."
			if path != root && (hidden || name == "node_modules" || name == "docs") {
				return filepath.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(name)
		code := ext == ".go" || ext == ".yaml" || ext == ".yml" || ext == ".sh" || ext == ".ps1" || ext == ".env" ||
			name == "Makefile" || name == "Dockerfile"
		if !code || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		checked++
		for _, n := range names {
			if strings.Contains(string(raw), n) {
				t.Errorf("%s names %s", filepath.ToSlash(path), n)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 50 {
		t.Fatalf("only %d files were checked; the test is not looking at the repository", checked)
	}
	for _, n := range names {
		before, was := os.LookupEnv(n)
		open(t, newOllama(t, interpretation))
		if after, is := os.LookupEnv(n); is != was || after != before {
			t.Errorf("opening the models changed %s", n)
		}
	}
}
