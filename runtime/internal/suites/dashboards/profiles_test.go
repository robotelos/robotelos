// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dashboards_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

// profilesDashboard is in the chart only: the local stack of deploy/dev receives no profiles.
type profilesDashboard struct {
	UID, Title string
	Templating struct {
		List []struct {
			Name, Type string
			Datasource struct{ UID string }
			Query      struct{ Type, LabelName string }
		}
	}
	Panels []struct {
		Title, Type, Description string
		MaxDataPoints            int
		Interval                 string
		Datasource               struct{ UID string }
		Targets                  []struct {
			Datasource                                     struct{ UID string }
			QueryType, ProfileTypeID, LabelSelector, RefID string
		}
	}
}

func readProfilesDashboard(t *testing.T) profilesDashboard {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(chart(t), "files", "profiling", "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	var d profilesDashboard
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestTheProfilesDashboardHasAUIDOfItsOwnAndAServiceVariable(t *testing.T) {
	d := readProfilesDashboard(t)
	if d.Title != "Robotelos profiles" || d.UID == "" {
		t.Errorf("title %q, uid %q", d.Title, d.UID)
	}
	for _, other := range readDashboards(t) {
		if other.UID == d.UID {
			t.Errorf("%s already has the uid %s", other.Title, d.UID)
		}
	}
	if len(d.Templating.List) != 1 {
		t.Fatalf("want one variable, have %d", len(d.Templating.List))
	}
	v := d.Templating.List[0]
	if v.Name != "service" || v.Type != "query" || v.Datasource.UID != "pyroscope" ||
		v.Query.Type != "labelValue" || v.Query.LabelName != "service_name" {
		t.Errorf("the variable must be service, from the values of service_name: %+v", v)
	}
}

func TestEveryProfilesPanelQueriesPyroscopeForTheChosenService(t *testing.T) {
	const (
		cpu       = "process_cpu:cpu:nanoseconds:cpu:nanoseconds"
		inuse     = "memory:inuse_space:bytes:space:bytes"
		alloc     = "memory:alloc_space:bytes:space:bytes"
		goroutine = "goroutine:goroutine:count:goroutine:count"
	)
	var got []string
	for _, p := range readProfilesDashboard(t).Panels {
		if p.Datasource.UID != "pyroscope" || len(p.Targets) != 1 {
			t.Errorf("%s: datasource %q with %d queries", p.Title, p.Datasource.UID, len(p.Targets))
			continue
		}
		q := p.Targets[0]
		if q.Datasource.UID != "pyroscope" || q.RefID == "" || q.LabelSelector != `{service_name="$service"}` {
			t.Errorf("%s: query %+v", p.Title, q)
		}
		got = append(got, p.Type+" "+q.QueryType+" "+q.ProfileTypeID)
		// Pyroscope adds up what falls into one step. For what is a state, not an amount, the step has to
		// stay as short as the scrape interval (15 s) over the longest range it answers (1 day).
		if p.Type == "timeseries" && (q.ProfileTypeID == goroutine || q.ProfileTypeID == inuse) {
			if p.Interval != "15s" || p.MaxDataPoints < 86400/15 || p.Description == "" {
				t.Errorf("%s: needs a step of 15 s over a day (interval %q, maxDataPoints %d) and a description",
					p.Title, p.Interval, p.MaxDataPoints)
			}
		}
	}
	want := []string{
		"timeseries metrics " + inuse, "timeseries metrics " + goroutine,
		"timeseries metrics " + cpu, "timeseries metrics " + alloc,
		"flamegraph profile " + inuse, "flamegraph profile " + goroutine, "flamegraph profile " + cpu,
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("panels:\n%v\nwant:\n%v", got, want)
	}
}

// The state panels' step is 15 s, so every sidecar has to scrape every 15 s and must not leave that to a default.
func TestTheSidecarScrapesAtTheStepOfTheProfilesPanels(t *testing.T) {
	for _, c := range []string{"robotelos-data", "robotelos-control"} {
		b, err := os.ReadFile(repo.Path(t, "deploy", "helm", c, "templates", "_helpers.tpl"))
		if err != nil {
			t.Fatal(err)
		}
		_, config, found := strings.Cut(string(b), `pyroscope.scrape "`)
		config, _, closed := strings.Cut(config, `pyroscope.write "dev"`)
		if !found || !closed || !regexp.MustCompile(`(?m)^\s*scrape_interval\s*=\s*"15s"\s*$`).MatchString(config) {
			t.Errorf("%s: pyroscope.scrape must set scrape_interval = \"15s\":\n%s", c, config)
		}
	}
}
