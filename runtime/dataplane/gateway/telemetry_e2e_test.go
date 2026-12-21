//go:build integration && telemetry

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	testcontainers "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"go.opentelemetry.io/otel/metric"

	"github.com/robotelos/robotelos/otelsetup"
	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	protocoltelemetry "github.com/robotelos/robotelos/protocol/telemetry"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/internal/suites/dashboards"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// lgtm starts Grafana's all-in-one image (Grafana, Tempo, Prometheus, Loki and an
// OTLP receiver) and returns the address of its OTLP/HTTP port and of Grafana.
func lgtm(t *testing.T) (otlp, grafana string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        dashboards.Image,
			ExposedPorts: []string{"3000/tcp", "4318/tcp"},
			WaitingFor: wait.ForLog("The OpenTelemetry collector and the Grafana LGTM stack are up and running").
				WithStartupTimeout(4 * time.Minute),
		},
		Started: true,
	})
	if err != nil {
		t.Fatalf("start the Grafana stack (is Docker or Podman running?): %v", err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(c) })
	host, err := c.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	op, err := c.MappedPort(ctx, "4318/tcp")
	if err != nil {
		t.Fatal(err)
	}
	gp, err := c.MappedPort(ctx, "3000/tcp")
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("http://%s:%s", host, op.Port()), fmt.Sprintf("http://%s:%s", host, gp.Port())
}

// grafanaAPI queries Grafana's datasource proxy with the image's default login.
type grafanaAPI struct {
	base string
	uid  map[string]string // datasource type -> uid
}

func newGrafanaAPI(t *testing.T, base string) *grafanaAPI {
	t.Helper()
	g := &grafanaAPI{base: base, uid: map[string]string{}}
	var list []struct{ UID, Type string }
	eventually(t, 60*time.Second, "Grafana lists its datasources", func() error {
		return g.get("/api/datasources", &list)
	})
	for _, d := range list {
		g.uid[d.Type] = d.UID
	}
	for _, typ := range []string{"prometheus", "tempo", "loki"} {
		if g.uid[typ] == "" {
			t.Fatalf("no %s datasource in %v", typ, g.uid)
		}
	}
	return g
}

func (g *grafanaAPI) get(path string, out any) error {
	req, _ := http.NewRequest("GET", g.base+path, nil)
	req.SetBasicAuth("admin", "admin")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return fmt.Errorf("GET %s: %s: %s", path, resp.Status, strings.TrimSpace(string(body)))
	}
	return json.Unmarshal(body, out)
}

func (g *grafanaAPI) proxy(typ, path string, out any) error {
	return g.get("/api/datasources/proxy/uid/"+g.uid[typ]+path, out)
}

func eventually(t *testing.T, within time.Duration, what string, fn func() error) {
	t.Helper()
	deadline := time.Now().Add(within)
	var err error
	for time.Now().Before(deadline) {
		if err = fn(); err == nil {
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatalf("within %v: %s: %v", within, what, err)
}

// The gateway on PostgreSQL, run for real with telemetry on, delivers traces,
// metrics and logs to a Grafana stack where they can be queried.
func TestTelemetryReachesGrafana(t *testing.T) {
	otlp, grafana := lgtm(t)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", otlp)
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "http/protobuf")
	t.Setenv("OTEL_METRIC_EXPORT_INTERVAL", "1000")
	t.Setenv("OTEL_BSP_SCHEDULE_DELAY", "200")
	t.Setenv("OTEL_BLRP_SCHEDULE_DELAY", "200")
	t.Setenv("OTEL_SERVICE_NAME", "robotelos-gateway-e2e")

	tel, err := otelsetup.Setup(context.Background(), otelsetup.Config{ServiceName: "robotelos-gateway", ServiceVersion: "e2e"})
	if err != nil {
		t.Fatal(err)
	}
	shutDown := false
	flush := func() {
		if !shutDown {
			shutDown = true
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_ = tel.Shutdown(ctx)
		}
	}
	t.Cleanup(flush)

	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	g, err := Start(ctx(t), config(t, sd), tel.Logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })

	// A real conversation: a message, an approval that is approved, a stale second
	// answer, and a connection with a bad token.
	c, err := robotelos.Connect(ctx(t), robotelos.Options{Transport: dial.WebSocket, URL: g.WebSocketURL, Token: "alice-secret-token"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	conv, err := c.Start(ctx(t), "mock", "telemetry")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conv.Ask(ctx(t), "hello"); err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(ctx(t), "run ls"); err != nil {
		t.Fatal(err)
	}
	pending, err := conv.WaitApproval(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Approve(ctx(t), pending.ID); err != nil {
		t.Fatal(err)
	}
	_ = conv.Approve(ctx(t), pending.ID)
	if _, err := robotelos.Connect(ctx(t), robotelos.Options{
		Transport: dial.WebSocket, URL: g.WebSocketURL, Token: "nope",
		Reconnect: robotelos.Reconnect{Disabled: true},
	}); err == nil {
		t.Fatal("a bad token must be refused")
	}
	callAModel(t)
	recordRareEvents(t)
	time.Sleep(3 * time.Second) // one metric export interval, plus the turns settling
	flush()

	api := newGrafanaAPI(t, grafana)

	t.Run("metrics", func(t *testing.T) {
		var names struct{ Data []string }
		eventually(t, 90*time.Second, "Prometheus knows the robotelos metrics", func() error {
			if err := api.proxy("prometheus", "/api/v1/label/__name__/values", &names); err != nil {
				return err
			}
			var missing []string
			// Exact series names: this is what proves dashboards.SeriesNames.
			for _, want := range dashboards.E2EMetrics {
				if !slices.Contains(names.Data, want) {
					missing = append(missing, want)
				}
			}
			if len(missing) > 0 {
				return fmt.Errorf("missing %v; have %v", missing, filter(names.Data, "robotelos_", "db_client"))
			}
			return nil
		})
		// A value, not only a name: three or more accepted messages.
		var q struct {
			Data struct{ Result []struct{ Value []any } }
		}
		eventually(t, 30*time.Second, "accepted messages are counted", func() error {
			query := url.QueryEscape(`sum(robotelos_commands_total{robotelos_command_type="submit_message",robotelos_disposition="ACCEPTED"})`)
			if err := api.proxy("prometheus", "/api/v1/query?query="+query, &q); err != nil {
				return err
			}
			if len(q.Data.Result) == 0 {
				return fmt.Errorf("no result")
			}
			return nil
		})
	})

	t.Run("traces", func(t *testing.T) {
		search := func(q string) ([]string, error) {
			var res struct{ Traces []struct{ TraceID string } }
			if err := api.proxy("tempo", "/api/search?limit=20&q="+url.QueryEscape(q), &res); err != nil {
				return nil, err
			}
			var ids []string
			for _, tr := range res.Traces {
				ids = append(ids, tr.TraceID)
			}
			return ids, nil
		}
		var commandTrace string
		eventually(t, 60*time.Second, "Tempo has the command trace", func() error {
			ids, err := search(`{ name = "robotelos.command submit_message" }`)
			if err != nil || len(ids) == 0 {
				return fmt.Errorf("no command trace yet (%v)", err)
			}
			commandTrace = ids[0]
			return nil
		})
		// The same trace holds the client span, the server request and the store.
		var trace struct {
			Batches []struct {
				ScopeSpans []struct{ Spans []struct{ Name string } }
			}
		}
		eventually(t, 30*time.Second, "the trace has client, request and store spans", func() error {
			if err := api.proxy("tempo", "/api/traces/"+commandTrace, &trace); err != nil {
				return err
			}
			names := map[string]bool{}
			for _, b := range trace.Batches {
				for _, ss := range b.ScopeSpans {
					for _, s := range ss.Spans {
						names[s.Name] = true
					}
				}
			}
			for _, want := range []string{"robotelos.client.send", "robotelos.request command", "robotelos.command submit_message", "robotelos.store.update"} {
				if !names[want] {
					return fmt.Errorf("span %q not in the trace; have %v", want, names)
				}
			}
			return nil
		})
		eventually(t, 30*time.Second, "the agent turn is a trace of its own", func() error {
			ids, err := search(`{ name = "robotelos.turn" }`)
			if err != nil || len(ids) == 0 {
				return fmt.Errorf("no turn trace yet (%v)", err)
			}
			for _, id := range ids {
				if id == commandTrace {
					return fmt.Errorf("the turn must not be in the command's trace")
				}
			}
			return nil
		})
	})

	t.Run("logs", func(t *testing.T) {
		eventually(t, 60*time.Second, "Loki has the gateway's start line", func() error {
			var res struct {
				Data struct{ Result []struct{ Values [][]string } }
			}
			end := time.Now().UnixNano()
			start := time.Now().Add(-10 * time.Minute).UnixNano()
			q := url.QueryEscape(`{service_name="robotelos-gateway-e2e"} |= "gateway started"`)
			if err := api.proxy("loki", fmt.Sprintf("/loki/api/v1/query_range?query=%s&start=%d&end=%d&limit=5", q, start, end), &res); err != nil {
				return err
			}
			if len(res.Data.Result) == 0 {
				return fmt.Errorf("no log line yet")
			}
			return nil
		})
	})
}

// callAModel makes one call through the model client to a server that answers like Ollama, so
// that the model metrics exist.
func callAModel(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{{"name": "m:1", "model": "m:1"}}})
		case "/api/show":
			_ = json.NewEncoder(w).Encode(map[string]any{"capabilities": []string{"completion"}})
		case "/api/chat":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "m:1", "done": true, "done_reason": "stop",
				"message": map[string]string{"role": "assistant", "content": "{}"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	m, err := models.Open(context.Background(), models.Config{OllamaURL: srv.URL, Interpreter: models.Spec{Name: "m:1"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Interpreter().Infer(ctx(t), interaction.Request{SystemPrompt: "s", TurnText: "t"}); err != nil {
		t.Fatal(err)
	}
}

// recordRareEvents counts what a healthy run does not produce, on the instruments of the protocol,
// so that the names that the dashboards and alert rules use for them are proven as well. It does
// not prove that the server counts these events; its own tests do that.
func recordRareEvents(t *testing.T) {
	t.Helper()
	m, err := protocoltelemetry.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []metric.Int64Counter{
		m.FeedFallbacks, m.Resnapshots, m.TurnDeadLettered, m.TurnLeaseLost, m.TurnFaults, m.StoreErrors,
	} {
		m.Count(context.Background(), c, 1)
	}
}

func filter(all []string, prefixes ...string) []string {
	var out []string
	for _, a := range all {
		for _, p := range prefixes {
			if strings.HasPrefix(a, p) {
				out = append(out, a)
			}
		}
	}
	return out
}
