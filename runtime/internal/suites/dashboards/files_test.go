// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dashboards_test

import (
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/runtime/internal/suites/dashboards"
)

func deployDev(tb testing.TB) string {
	tb.Helper()
	return repo.Path(tb, "deploy", "dev")
}

// query is one PromQL expression of a dashboard panel or an alert rule.
type query struct{ where, datasource, expr string }

type annotation struct {
	Target struct{ Tags []string }
}

type dashboard struct {
	UID, Title  string
	Annotations struct{ List []annotation }
	Panels      []struct {
		Title, Type string
		Datasource  *struct{ UID string }
		Targets     []struct{ Expr string }
	}
}

func readDashboards(t *testing.T) []dashboard {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(deployDev(t), "grafana", "dashboards", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	var out []dashboard
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var d dashboard
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		out = append(out, d)
	}
	if len(out) != 3 {
		t.Fatalf("want the delivery, store and model dashboards, found %d files", len(out))
	}
	return out
}

type ruleFile struct {
	Groups []struct {
		Name, Folder string
		Rules        []struct {
			UID, Title, Condition string
			Data                  []struct {
				DatasourceUID string `yaml:"datasourceUid"`
				Model         struct{ Expr string }
			}
		}
	}
}

// queries returns every PromQL expression of the dashboards and of the alert rules.
func queries(t *testing.T) []query {
	t.Helper()
	var out []query
	for _, d := range readDashboards(t) {
		for _, p := range d.Panels {
			if p.Type == "row" {
				continue
			}
			if len(p.Targets) == 0 || p.Datasource == nil {
				t.Errorf("%s / %s needs a datasource and a query", d.Title, p.Title)
				continue
			}
			for _, tg := range p.Targets {
				out = append(out, query{d.Title + " / " + p.Title, p.Datasource.UID, tg.Expr})
			}
		}
	}
	b, err := os.ReadFile(filepath.Join(deployDev(t), "grafana", "provisioning", "alert-rules.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var f ruleFile
	if err := yaml.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	rules := 0
	for _, g := range f.Groups {
		for _, r := range g.Rules {
			rules++
			asked := 0
			for _, q := range r.Data {
				if q.DatasourceUID == "__expr__" {
					continue
				}
				asked++
				out = append(out, query{"rule " + r.Title, q.DatasourceUID, q.Model.Expr})
			}
			if asked == 0 || r.UID == "" || r.Condition == "" {
				t.Errorf("rule %q needs a uid, a condition and a query", r.Title)
			}
		}
	}
	if rules == 0 {
		t.Error("no alert rules")
	}
	return out
}

// dropped are the parts of an expression that hold words which are not metric names.
var dropped = []*regexp.Regexp{
	regexp.MustCompile(`"[^"]*"`),
	regexp.MustCompile(`\{[^}]*\}`),
	regexp.MustCompile(`\[[^\]]*\]`),
	regexp.MustCompile(`\b(by|without|on|ignoring|group_left|group_right)\s*\([^)]*\)`),
	regexp.MustCompile(`\b\d+(\.\d+)?([eE][+-]?\d+)?\b`),
}

var identifier = regexp.MustCompile(`[A-Za-z_:][A-Za-z0-9_:]*(\s*\()?`)

// metricsOf returns the metric names of a PromQL expression: what is left when strings, matchers,
// ranges, label lists and numbers are gone and that is neither a function nor a keyword.
func metricsOf(expr string) []string {
	for _, re := range dropped {
		expr = re.ReplaceAllString(expr, " ")
	}
	var out []string
	for _, id := range identifier.FindAllString(expr, -1) {
		if strings.HasSuffix(id, "(") || slices.Contains([]string{"and", "or", "unless", "bool", "offset", "sum", "by", "without"}, id) {
			continue
		}
		out = append(out, id)
	}
	return out
}

func TestMetricsOfAnExpression(t *testing.T) {
	got := metricsOf(`histogram_quantile(0.95, sum by (le, robotelos_op) (rate(a_bucket{robotelos_op!="x(y)"}[$__rate_interval]))) / clamp_min(sum(rate(b_total[5m])), 1e-9) or vector(0)`)
	if !slices.Equal(got, []string{"a_bucket", "b_total"}) {
		t.Errorf("%v", got)
	}
}

func TestEveryDashboardQueriesOnlyMetricsOfTheCatalog(t *testing.T) {
	known := catalog(t)
	for _, q := range queries(t) {
		if q.datasource != "prometheus" {
			t.Errorf("%s: datasource %q; the pinned image provisions prometheus", q.where, q.datasource)
		}
		names := metricsOf(q.expr)
		if len(names) == 0 {
			t.Errorf("%s: no metric in %q", q.where, q.expr)
		}
		for _, n := range names {
			if !known[n] {
				t.Errorf("%s: %s is not a metric that the code creates", q.where, n)
			}
		}
	}
}

// The telemetry test against a real stack proves that the names arrive. It is only evidence for
// the dashboards if its list holds every metric they ask for.
func TestTheTelemetryTestCoversEveryMetricADashboardOrRuleAsksFor(t *testing.T) {
	known := catalog(t)
	for _, n := range dashboards.E2EMetrics {
		if !known[n] {
			t.Errorf("the telemetry test expects %s, which no constructor creates", n)
		}
	}
	for _, q := range queries(t) {
		for _, n := range metricsOf(q.expr) {
			if !slices.Contains(dashboards.E2EMetrics, n) {
				t.Errorf("%s: %s is not in dashboards.E2EMetrics", q.where, n)
			}
		}
	}
	e2e, err := os.ReadFile(repo.Path(t, "runtime", "dataplane", "gateway", "telemetry_e2e_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(e2e), "range dashboards.E2EMetrics") {
		t.Error("the telemetry test does not check dashboards.E2EMetrics")
	}
}

// A run is marked on the time axis only where a dashboard shows annotations with the tag.
func TestEveryDashboardShowsTheRunAnnotations(t *testing.T) {
	uids := map[string]bool{}
	for _, d := range readDashboards(t) {
		if !slices.ContainsFunc(d.Annotations.List, func(a annotation) bool { return slices.Contains(a.Target.Tags, "robotelos-run") }) {
			t.Errorf("%s does not show the robotelos-run annotations", d.Title)
		}
		if d.UID == "" || uids[d.UID] {
			t.Errorf("%s needs a uid of its own, has %q", d.Title, d.UID)
		}
		uids[d.UID] = true
	}
}

type service struct {
	Image          string
	Ports, Volumes []string
}

func grafanaService(t *testing.T) service {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(deployDev(t), "docker-compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var c struct{ Services map[string]service }
	if err := yaml.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c.Services["otel-lgtm"]
}

func TestTheGrafanaStackIsOnePinnedImage(t *testing.T) {
	image := grafanaService(t).Image
	if !regexp.MustCompile(`^grafana/otel-lgtm:[A-Za-z0-9._-]+@sha256:[0-9a-f]{64}$`).MatchString(image) || strings.Contains(image, ":latest") {
		t.Errorf("compose must pin a tag and a digest and never latest: %q", image)
	}
	if image != dashboards.Image {
		t.Errorf("compose runs %q, dashboards.Image is %q", image, dashboards.Image)
	}
	e2e, err := os.ReadFile(repo.Path(t, "runtime", "dataplane", "gateway", "telemetry_e2e_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`Image:\s+dashboards\.Image,`).Match(e2e) || strings.Contains(string(e2e), "grafana/otel-lgtm:") {
		t.Error("the telemetry test must start dashboards.Image and name no image of its own")
	}
}

func TestComposeMountsTheFilesBesideTheImagesOwnProvisioning(t *testing.T) {
	s := grafanaService(t)
	const conf = "/otel-lgtm/grafana/conf/provisioning"
	for _, want := range []string{
		"./grafana/dashboards:/otel-lgtm/robotelos-dashboards:ro",
		"./grafana/provisioning/dashboards.yaml:" + conf + "/dashboards/robotelos.yaml:ro",
		"./grafana/provisioning/alert-rules.yaml:" + conf + "/alerting/robotelos.yaml:ro",
	} {
		if !slices.Contains(s.Volumes, want) {
			t.Errorf("compose does not mount %s", want)
		}
	}
	for _, v := range s.Volumes {
		parts := strings.Split(v, ":")
		if len(parts) < 2 {
			continue
		}
		if target := parts[1]; strings.HasPrefix(target, conf+"/datasources") || target == conf ||
			target == conf+"/dashboards" || target == conf+"/alerting" {
			t.Errorf("%s hides provisioning of the image", v)
		}
	}
}

// Port 3300 is where the web console runs: it is a registered origin of the development realm. Grafana's own port
// may appear only for Grafana's client (robotelos-grafana); on any other client it would let Grafana's origin sign in there.
func TestGrafanaDoesNotTakeAConsoleOrigin(t *testing.T) {
	realm, err := os.ReadFile(filepath.Join(deployDev(t), "keycloak", "robotelos-realm.json"))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range grafanaService(t).Ports {
		if !strings.HasSuffix(p, ":3000") {
			continue
		}
		found = true
		m := regexp.MustCompile(`^127\.0\.0\.1:\$\{ROBOTELOS_GRAFANA_PORT:-(\d+)\}:3000$`).FindStringSubmatch(p)
		if m == nil {
			t.Fatalf("Grafana must be published on loopback with a default port: %q", p)
		}
		var doc realmClients
		if err := json.Unmarshal(realm, &doc); err != nil {
			t.Fatal(err)
		}
		for _, id := range clientsWithPort(doc, m[1]) {
			t.Errorf("port %s is a registered origin of client %s of the development realm", m[1], id)
		}
		if !slices.ContainsFunc(doc.Clients, func(c realmClient) bool { return c.ClientID == grafanaClientID }) {
			t.Errorf("the development realm has no client %s", grafanaClientID)
		}
		// The check must bite: the same port on the console's client is refused.
		for i := range doc.Clients {
			if doc.Clients[i].ClientID == "robotelos-web" {
				doc.Clients[i].WebOrigins = append(slices.Clone(doc.Clients[i].WebOrigins), "http://127.0.0.1:"+m[1])
			}
		}
		if got := clientsWithPort(doc, m[1]); !slices.Equal(got, []string{"robotelos-web"}) {
			t.Errorf("Grafana's port on robotelos-web is found in clients %v, want [robotelos-web]", got)
		}
	}
	if !found {
		t.Error("Grafana is not published")
	}
}

const grafanaClientID = "robotelos-grafana"

type realmClient struct {
	ClientID     string   `json:"clientId"`
	RedirectURIs []string `json:"redirectUris"`
	WebOrigins   []string `json:"webOrigins"`
}

type realmClients struct {
	Clients []realmClient `json:"clients"`
}

// clientsWithPort lists the clients other than Grafana's that register the port in a redirect URI or a web origin, on
// a loopback host (127.0.0.1 or localhost, which a browser treats alike). The URI is parsed: 33300 is not 3330.
func clientsWithPort(doc realmClients, port string) []string {
	var ids []string
	for _, c := range doc.Clients {
		if c.ClientID == grafanaClientID {
			continue
		}
		for _, raw := range slices.Concat(c.RedirectURIs, c.WebOrigins) {
			u, err := url.Parse(raw)
			if err != nil || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") || u.Port() != port {
				continue
			}
			ids = append(ids, c.ClientID)
			break
		}
	}
	return ids
}

// The check on Grafana's port must bite on every spelling of a loopback origin and must not trip on a longer port.
func TestClientsWithPortMatchesLoopbackHostsAndWholePorts(t *testing.T) {
	for _, tc := range []struct {
		name, uri string
		want      []string
	}{
		{"loopback address", "http://127.0.0.1:3330", []string{"c"}},
		{"loopback address with a path", "http://127.0.0.1:3330/auth/callback", []string{"c"}},
		{"localhost", "http://localhost:3330", []string{"c"}},
		{"localhost with a wildcard path", "http://localhost:3330/*", []string{"c"}},
		{"a longer port", "http://127.0.0.1:33300", nil},
		{"a longer port on localhost", "http://localhost:33300/x", nil},
		{"another port", "http://localhost:3300", nil},
		{"another host", "http://example.test:3330", nil},
		{"a host that only starts like it", "http://localhost.example.test:3330", nil},
		{"no port", "http://localhost", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := realmClients{Clients: []realmClient{
				{ClientID: grafanaClientID, RedirectURIs: []string{tc.uri}},
				{ClientID: "c", WebOrigins: []string{tc.uri}},
			}}
			if got := clientsWithPort(doc, "3330"); !slices.Equal(got, tc.want) {
				t.Errorf("clientsWithPort(%s) = %v, want %v", tc.uri, got, tc.want)
			}
		})
	}
}

// The dashboards and the rules are provisioned separately: a folder name in both makes two folders
// with the same name.
func TestTheAlertRulesHaveAFolderOfTheirOwn(t *testing.T) {
	folders := map[string]int{}
	for _, name := range []string{"alert-rules.yaml", "dashboards.yaml"} {
		b, err := os.ReadFile(filepath.Join(deployDev(t), "grafana", "provisioning", name))
		if err != nil {
			t.Fatal(err)
		}
		var f struct {
			Groups, Providers []struct{ Folder string }
		}
		if err := yaml.Unmarshal(b, &f); err != nil {
			t.Fatal(err)
		}
		for _, e := range append(f.Groups, f.Providers...) {
			folders[e.Folder]++
		}
	}
	if len(folders) != 2 {
		t.Errorf("want one folder for the dashboards and another for the rules, have %v", folders)
	}
}

// chart is the development chart of the kind installation.
func chart(tb testing.TB) string {
	tb.Helper()
	return repo.Path(tb, "deploy", "helm", "robotelos-observability-dev")
}

// The kind installation runs the same stack with the same files as the local one.
func TestTheChartRunsThePinnedImageWithCopiesOfTheFiles(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(chart(t), "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var values struct{ Image string }
	if err := yaml.Unmarshal(b, &values); err != nil {
		t.Fatal(err)
	}
	if values.Image != dashboards.Image {
		t.Errorf("the chart runs %q, dashboards.Image is %q", values.Image, dashboards.Image)
	}
	copies := map[string]string{
		"provisioning/alert-rules.yaml": "files/alert-rules.yaml",
		"provisioning/dashboards.yaml":  "files/dashboards.yaml",
	}
	for _, pattern := range []string{filepath.Join(deployDev(t), "grafana", "dashboards", "*.json"), filepath.Join(chart(t), "files", "dashboards", "*.json")} {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) != 3 {
			t.Fatalf("want three dashboards in %s, found %d (%v)", pattern, len(files), err)
		}
		for _, f := range files {
			copies["dashboards/"+filepath.Base(f)] = "files/dashboards/" + filepath.Base(f)
		}
	}
	for source, copied := range copies {
		want, err := os.ReadFile(filepath.Join(deployDev(t), "grafana", source))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(chart(t), copied))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(want, got) {
			t.Errorf("%s differs from deploy/dev/grafana/%s; copy it", copied, source)
		}
	}
}

func TestTheChartMountsTheFilesBesideTheImagesOwnProvisioning(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(chart(t), "templates", "grafana.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	const conf = "/otel-lgtm/grafana/conf/provisioning"
	mounts := map[string]string{}
	for _, m := range regexp.MustCompile(`mountPath: ([^,}\s]+)(?:, subPath: ([^,}\s]+))?`).FindAllStringSubmatch(string(b), -1) {
		mounts[m[1]] = m[2]
	}
	for path, sub := range map[string]string{
		conf + "/dashboards/robotelos.yaml": "dashboards.yaml",
		conf + "/alerting/robotelos.yaml":   "alert-rules.yaml",
		"/otel-lgtm/robotelos-dashboards":   "",
	} {
		if got, ok := mounts[path]; !ok || got != sub {
			t.Errorf("want %s mounted with subPath %q, got %q (mounted: %v)", path, sub, got, ok)
		}
	}
	for path, sub := range mounts {
		if strings.HasPrefix(path, conf) && (sub == "" || strings.HasPrefix(path, conf+"/datasources")) {
			t.Errorf("%s hides provisioning of the image", path)
		}
	}
}
