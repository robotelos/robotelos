//go:build integration && telemetry

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationapp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	testcontainers "github.com/testcontainers/testcontainers-go"
	tcwait "github.com/testcontainers/testcontainers-go/wait"

	"github.com/robotelos/robotelos/faultkit/wait"
	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/runtime/internal/suites/dashboards"
)

const (
	participationDashboard = "robotelos-participation"
	rulePrefix             = "robotelos-participation-"
)

// stack is the Grafana stack of the test: one container, reached by two published ports.
type stack struct {
	grafana, otlp string
	prometheus    string // the uid of its Prometheus datasource
	client        *http.Client
}

// startStack starts the pinned image with our dashboards and provisioning files copied to the paths that deploy/dev/docker-compose.yaml
// mounts them to. A copy, not a bind mount, so that it works where the engine runs somewhere else.
func startStack(t *testing.T) *stack {
	t.Helper()
	dir := repo.Path(t, "deploy", "dev", "grafana")
	files := []testcontainers.ContainerFile{
		{HostFilePath: filepath.Join(dir, "provisioning", "dashboards.yaml"), ContainerFilePath: "/otel-lgtm/grafana/conf/provisioning/dashboards/robotelos.yaml", FileMode: 0o644},
		{HostFilePath: filepath.Join(dir, "provisioning", "alert-rules.yaml"), ContainerFilePath: "/otel-lgtm/grafana/conf/provisioning/alerting/robotelos.yaml", FileMode: 0o644},
	}
	entries, err := os.ReadDir(filepath.Join(dir, "dashboards"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		files = append(files, testcontainers.ContainerFile{
			HostFilePath: filepath.Join(dir, "dashboards", e.Name()), ContainerFilePath: "/otel-lgtm/robotelos-dashboards/" + e.Name(), FileMode: 0o644,
		})
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{ //nolint:modernize // the language of this module does not allow the shorter literal
			Image:        dashboards.Image,
			ExposedPorts: []string{"3000/tcp", "4318/tcp"},
			Files:        files,
			WaitingFor: tcwait.ForLog("The OpenTelemetry collector and the Grafana LGTM stack are up and running").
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
	otlp, err := c.MappedPort(ctx, "4318/tcp")
	if err != nil {
		t.Fatal(err)
	}
	grafana, err := c.MappedPort(ctx, "3000/tcp")
	if err != nil {
		t.Fatal(err)
	}
	s := &stack{
		grafana: "http://" + host + ":" + grafana.Port(), otlp: "http://" + host + ":" + otlp.Port(),
		client: &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}},
	}
	t.Cleanup(s.client.CloseIdleConnections)
	return s
}

// get asks Grafana with the image's default login and decodes the JSON answer.
func (s *stack) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.grafana+path, http.NoBody)
	if err != nil {
		return fmt.Errorf("ask Grafana: %w", err)
	}
	req.SetBasicAuth("admin", "admin")
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("ask Grafana: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s: %s", path, resp.Status, strings.TrimSpace(string(body)))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("GET %s: %w", path, err)
	}
	return nil
}

// answerError says why a wait is not over, with the last answer of the stack.
func answerError(what string, err error, raw string) error {
	if err != nil {
		return fmt.Errorf("%s: %w; the answer: %s", what, err, raw)
	}
	return fmt.Errorf("%s; the answer: %s", what, raw)
}

// sample is one series of an instant answer.
type sample struct {
	labels map[string]string
	value  float64
}

// query asks the Prometheus of the stack, through the datasource proxy of Grafana, and returns the series and the raw answer.
func (s *stack) query(ctx context.Context, expr string) ([]sample, string, error) {
	var raw json.RawMessage
	if err := s.get(ctx, "/api/datasources/proxy/uid/"+s.prometheus+"/api/v1/query?query="+url.QueryEscape(expr), &raw); err != nil {
		return nil, "", err
	}
	var answer struct {
		Status string
		Data   struct {
			Result []struct {
				Metric map[string]string
				Value  [2]any
			}
		}
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return nil, string(raw), err
	}
	var out []sample
	for _, r := range answer.Data.Result {
		text, _ := r.Value[1].(string)
		v, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil, string(raw), fmt.Errorf("the value %q: %w", text, err)
		}
		out = append(out, sample{labels: r.Metric, value: v})
	}
	return out, string(raw), nil
}

// above says whether a rule of this expression would fire now: some series is above the limit. An empty answer is not above.
func (s *stack) above(ctx context.Context, expr string, limit float64) (bool, string, error) {
	got, raw, err := s.query(ctx, expr)
	if err != nil {
		return false, raw, err
	}
	for _, g := range got {
		if g.value > limit {
			return true, raw, nil
		}
	}
	return false, raw, nil
}

// poll polls fn every half second until it returns nil, and fails with the last problem when the time is up.
func poll(t *testing.T, within time.Duration, what string, fn func() error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), within)
	defer cancel()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		err := fn()
		if err == nil {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("within %v: %s: %v", within, what, err)
		case <-tick.C:
		}
	}
}

// participationQueries returns the six rules by uid and the queries of the dashboard, and fails when an expected rule is missing.
func participationQueries(t *testing.T) (rules map[string]dashboards.Query, panels []dashboards.Query) {
	t.Helper()
	all, err := dashboards.Queries(repo.Path(t, "deploy", "dev", "grafana"))
	if err != nil {
		t.Fatal(err)
	}
	rules = map[string]dashboards.Query{}
	for _, q := range all {
		switch {
		case q.Rule && strings.HasPrefix(q.UID, rulePrefix):
			rules[q.UID] = q
		case !q.Rule && q.UID == participationDashboard:
			panels = append(panels, q)
		}
	}
	for _, name := range []string{"closing-age", "sweep-silent", "search-silent", "reads-silent", "not-claimed", "leftovers-stay"} {
		if _, ok := rules[rulePrefix+name]; !ok {
			t.Fatalf("the alert rule %s%s is not in the files", rulePrefix, name)
		}
	}
	if len(panels) < 7 {
		t.Fatalf("the dashboard %s has %d queries, want at least 7", participationDashboard, len(panels))
	}
	return rules, panels
}

// export makes a child export to the stack, every second, under a name of its own. The settings come last in the environment of a child,
// so they win over the Prometheus exporter of spawn.
func (s *stack) export(job string) func(settings) {
	return func(st settings) {
		st["OTEL_METRICS_EXPORTER"] = "otlp"
		st["OTEL_EXPORTER_OTLP_ENDPOINT"] = s.otlp
		st["OTEL_EXPORTER_OTLP_PROTOCOL"] = "http/protobuf"
		st["OTEL_METRIC_EXPORT_INTERVAL"] = "1000"
		st["OTEL_SERVICE_NAME"] = job
	}
}

// setMode changes how the fake media server answers from now on, until the test ends.
func (f *fakeARI) setMode(mode int32) { f.mode.Store(mode) }

// stop kills a child and waits for its end.
func (c *child) stop() {
	c.t.Helper()
	_ = c.cmd.Process.Kill()
	select {
	case <-c.done:
	case <-time.After(stopWait):
		c.t.Fatalf("the killed process did not end within %v", stopWait)
	}
}

// The real process, run against a real PostgreSQL and a fake media server, exports its seven series over OTLP to the pinned Grafana stack,
// and the participation dashboard and its six alert rules answer there: every panel query returns a series and the rules stay quiet while
// the process is healthy. Five rules go above their threshold when their trouble is made: a locked call, a media server that keeps what it
// was asked to remove, and, for the three silent rules, a process that is gone. The three are asked with a window of 15 s instead of 5 m,
// so that nobody waits 5 minutes. The closing age is only seen to grow while the media server does not answer.
//
// It does not show: that the closing age passes its threshold of 120 s, the waiting time of a rule (`for`), the real windows of 5 minutes
// or 1 day, that the rule is evaluated by Grafana and not only by the same expression through the datasource proxy, or any notification: no
// contact point exists. The phases run one after the other, in a timeline: children of the earlier phases are dead when the last one begins.
func TestTheDashboardAndTheAlarmsAnswerOnARealStack(t *testing.T) {
	rules, panels := participationQueries(t)
	binary(t) // built before the clock of the phases runs
	start := time.Now()
	phase := func(name string) func() {
		from := time.Now()
		return func() {
			t.Logf("phase %-22s %v (since the stack was up: %v)", name, time.Since(from).Round(time.Second), time.Since(start).Round(time.Second))
		}
	}
	st := startStack(t) // before any lab: the context of a lab ends after 4 minutes
	start = time.Now()
	ctx := t.Context()

	done := phase("grafana and rules")
	var sources []struct{ UID, Type string }
	poll(t, time.Minute, "Grafana lists its datasources", func() error { return st.get(ctx, "/api/datasources", &sources) })
	for _, d := range sources {
		if d.Type == "prometheus" {
			st.prometheus = d.UID
		}
	}
	if st.prometheus == "" {
		t.Fatalf("no prometheus datasource in %v", sources)
	}
	poll(t, time.Minute, "Grafana knows the dashboard", func() error {
		var d struct{ Dashboard struct{ UID string } }
		return st.get(ctx, "/api/dashboards/uid/"+participationDashboard, &d)
	})
	for uid := range rules {
		poll(t, time.Minute, "Grafana knows the rule "+uid, func() error {
			var r struct{ UID string }
			return st.get(ctx, "/api/v1/provisioning/alert-rules/"+uid, &r)
		})
	}
	silent := []string{rulePrefix + "sweep-silent", rulePrefix + "search-silent", rulePrefix + "reads-silent"}
	// Nothing has been exported yet: a silent rule has no series to see, so it gives no result.
	for _, uid := range silent {
		got, raw, err := st.query(ctx, rules[uid].Expr)
		if err != nil || len(got) != 0 {
			t.Fatalf("%s before the first export: want no result, got %v (%v)", uid, raw, err)
		}
	}
	done()

	// quiet asks the rules and fails when one is above its threshold now. In a shortened form the window of a silent rule is 15 s.
	short := func(expr string) string { return strings.ReplaceAll(expr, "[5m]", "[15s]") }
	quiet := func(what string, short15 bool, uids ...string) error {
		for _, uid := range uids {
			expr := rules[uid].Expr
			if short15 {
				expr = short(expr)
			}
			fires, raw, err := st.above(ctx, expr, rules[uid].Above)
			if err != nil {
				return fmt.Errorf("%s: %w", uid, err)
			}
			if fires {
				return fmt.Errorf("%s is above %v while %s: %s", uid, rules[uid].Above, what, raw)
			}
		}
		return nil
	}
	steadily := func(what string, short15 bool, uids ...string) {
		t.Helper()
		poll(t, time.Minute, what+": the rules are quiet", func() error { return quiet(what, short15, uids...) })
		for i := range 5 { // and they stay quiet
			if err := quiet(what, short15, uids...); err != nil {
				t.Fatalf("a rule that was quiet fired again (look %d): %v", i+1, err)
			}
			time.Sleep(time.Second) // the stay of the quiet over several samples cannot come sooner
		}
	}

	// ---- a healthy process, one stranded call, one orphan
	done = phase("healthy process")
	const healthy = "e2e-participation-healthy"
	la := newLab(t)
	stranded, orphan := la.strand(), la.orphan()
	h := la.startReady(t, st.export(healthy))
	wait.Eventually(t, "the stranded call is cleaned up", childWait, func() bool { return la.ended() == 1 && la.unfinished() == 0 })
	la.waitGone(t, "the removal of both channels", stranded, orphan)
	for _, name := range dashboards.ParticipationMetrics {
		poll(t, time.Minute, name+" arrives from "+healthy, func() error {
			got, raw, err := st.query(ctx, fmt.Sprintf(`%s{job=%q}`, name, healthy))
			if err != nil || len(got) == 0 {
				return answerError("no series yet", err, raw)
			}
			return nil
		})
	}
	for _, p := range panels {
		expr := strings.ReplaceAll(p.Expr, "$__rate_interval", "1m")
		poll(t, time.Minute, p.Where+": the query "+expr+" returns a series", func() error {
			got, raw, err := st.query(ctx, expr)
			if err != nil || len(got) == 0 {
				return answerError("no series", err, raw)
			}
			return nil
		})
	}
	steadily("the process is healthy", false, append([]string{rulePrefix + "closing-age", rulePrefix + "not-claimed"}, silent...)...)
	done()

	// ---- a call whose row is locked: the sweep finds it and cannot claim it
	done = phase("not-claimed")
	lb := newLab(t)
	locked := newCall()
	lb.open("stopped", locked)
	lb.exec(`UPDATE robotelos_participation_calls SET lease_until = clock_timestamp() - interval '1 second' WHERE call_id = '` + locked + `'`)
	conn, err := lb.admin.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var release func()
	{
		released := false
		release = func() {
			if !released {
				released = true
				_ = tx.Rollback()
				_ = conn.Close()
			}
		}
	}
	t.Cleanup(release) // registered after the lab: it runs before the lab's cleanup
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM robotelos_participation_calls WHERE call_id = $1 FOR UPDATE`, locked); err != nil {
		t.Fatal(err)
	}
	const lockedJob = "e2e-participation-locked"
	b := lb.startReady(t, func(s settings) {
		st.export(lockedJob)(s)
		s[envLockTimeout] = "2s" // each try of the sweep waits that long and is then not claimed
	})
	waitAbove := func(uid string, shortened bool) {
		t.Helper()
		expr := rules[uid].Expr
		if shortened {
			expr = short(expr)
		}
		poll(t, 90*time.Second, uid+" goes above "+strconv.FormatFloat(rules[uid].Above, 'f', -1, 64), func() error {
			fires, raw, err := st.above(ctx, expr, rules[uid].Above)
			if err != nil || !fires {
				return answerError("not above", err, raw)
			}
			return nil
		})
	}
	waitAbove(rulePrefix+"not-claimed", false)
	b.stop()
	release()
	done()

	// ---- a media server that says ok and keeps the channel
	done = phase("leftovers-stay")
	// One removal of the healthy process, before: its first event is invisible to increase(), so this rule is still quiet.
	if err := quiet("only one leftover was removed", false, rulePrefix+"leftovers-stay"); err != nil {
		t.Fatal(err)
	}
	lc := newLab(t)
	const keepingJob = "e2e-participation-keeps"
	k := lc.startReady(t, st.export(keepingJob))
	lc.ari.setMode(mediaKeeps)
	kept := lc.orphan()
	waitAbove(rulePrefix+"leftovers-stay", false)
	if !lc.ari.has(kept) || len(lc.ari.deletes(kept)) < 2 {
		t.Errorf("the channel was removed (%v) or asked for %d times, want kept and at least 2", !lc.ari.has(kept), len(lc.ari.deletes(kept)))
	}
	k.stop()
	done()

	// ---- a media server that does not answer: the closing age grows
	done = phase("closing age grows")
	ld := newLab(t)
	const hangingJob = "e2e-participation-hangs"
	g := ld.startReady(t, st.export(hangingJob))
	ld.ari.setMode(mediaHangs)
	ld.strand()
	age := func() (float64, error) {
		metric := "robotelos_participation_closing_oldest_age_seconds"
		expr := strings.Replace(rules[rulePrefix+"closing-age"].Expr, metric, fmt.Sprintf(`%s{job=%q}`, metric, hangingJob), 1)
		if !strings.Contains(expr, hangingJob) {
			return 0, fmt.Errorf("the rule does not ask for %s: %s", metric, rules[rulePrefix+"closing-age"].Expr)
		}
		got, raw, err := st.query(ctx, expr)
		if err != nil || len(got) != 1 {
			return 0, answerError("want one series", err, raw)
		}
		return got[0].value, nil
	}
	var last float64
	poll(t, 90*time.Second, "the age of the oldest closing assistant is above zero", func() error {
		v, err := age()
		if err == nil && v <= 0 {
			err = fmt.Errorf("the age is %v", v)
		}
		last = v
		return err
	})
	for range 3 { // several samples, each later than the one before
		before := last
		poll(t, 30*time.Second, fmt.Sprintf("the age grows beyond %v", before), func() error {
			v, err := age()
			if err == nil && v < before+1 {
				err = fmt.Errorf("the age is %v", v)
			}
			last = v
			return err
		})
	}
	if err := quiet("the age has grown only seconds", false, rulePrefix+"closing-age"); err != nil {
		t.Fatal(err)
	}
	g.stop()
	done()

	// ---- the healthy process is the only one alive; then it goes
	done = phase("silence")
	steadily("only the healthy process is alive", true, silent...)
	if h.exited() {
		t.Fatalf("the healthy process ended with %d; output:\n%s", h.code, h.log())
	}
	h.stop()
	for _, uid := range silent {
		waitAbove(uid, true)
	}
	done()
}
