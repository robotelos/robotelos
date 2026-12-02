// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration && k8sinstall

package e2e_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// profilesPanel is one panel of the chart's profiles dashboard, with its queries as the file writes them.
type profilesPanel struct {
	Title         string           `json:"title"`
	MaxDataPoints int              `json:"maxDataPoints"`
	Targets       []map[string]any `json:"targets"`
}

// panelTotal runs a panel's query of the dashboard file through Grafana, as the panel does, for the gateway since a
// time. It returns the status and the sum of the values (the trend's points, or the self times of the flame graph).
func panelTotal(t *testing.T, password string, p profilesPanel, since time.Time) (int, float64) {
	t.Helper()
	now := time.Now()
	maxPoints := p.MaxDataPoints
	if maxPoints == 0 {
		maxPoints = 1000
	}
	query := map[string]any{"maxDataPoints": maxPoints, "intervalMs": max(now.Sub(since).Milliseconds()/int64(maxPoints), 1)}
	for k, v := range p.Targets[0] {
		if s, ok := v.(string); ok {
			v = strings.ReplaceAll(s, "$service", "robotelos-gateway")
		}
		query[k] = v
	}
	body, err := json.Marshal(map[string]any{
		"from":    strconv.FormatInt(since.UnixMilli(), 10),
		"to":      strconv.FormatInt(now.UnixMilli(), 10),
		"queries": []any{query},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		envOr("ROBOTELOS_INSTALL_GRAFANA", "http://127.0.0.1:3330")+"/api/ds/query", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth("admin", password)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s: %v", p.Title, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, 0
	}
	var answer struct {
		Results map[string]struct {
			Frames []struct {
				Schema struct {
					Fields []struct {
						Name string `json:"name"`
						Type string `json:"type"`
					} `json:"fields"`
				} `json:"schema"`
				Data struct {
					Values [][]any `json:"values"`
				} `json:"data"`
			} `json:"frames"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
		t.Fatalf("%s: %v", p.Title, err)
	}
	total := 0.0
	for _, result := range answer.Results {
		for _, frame := range result.Frames {
			for i, field := range frame.Schema.Fields {
				// A trend has a time and one number; a flame graph has level, value, self and label.
				if field.Type != "number" || field.Name == "level" || field.Name == "value" || i >= len(frame.Data.Values) {
					continue
				}
				for _, v := range frame.Data.Values[i] {
					if n, ok := v.(float64); ok {
						total += n
					}
				}
			}
		}
	}
	return resp.StatusCode, total
}

// TestInstallProfilingDashboardShowsTheGateway checks that Grafana holds the profiles dashboard and that, after chat
// messages, each of its panels has data of the gateway. CPU is only logged: an idle gateway may have no sample.
func TestInstallProfilingDashboardShowsTheGateway(t *testing.T) {
	requireInstall(t)
	password := grafanaPassword(t)
	var found struct {
		Meta struct {
			FolderTitle string `json:"folderTitle"`
		} `json:"meta"`
	}
	if code := grafanaGet(t, "/api/dashboards/uid/robotelos-profiles", password, &found); code != http.StatusOK {
		t.Fatalf("Grafana's profiles dashboard = %d, want 200", code)
	}
	if found.Meta.FolderTitle != "Robotelos" {
		t.Errorf("the profiles dashboard is in the folder %q, want Robotelos", found.Meta.FolderTitle)
	}
	b, err := os.ReadFile(filepath.Join(repoRoot(t), "deploy", "helm", "robotelos-observability-dev", "files", "profiling", "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	var dashboard struct {
		Panels []profilesPanel `json:"panels"`
	}
	if err := json.Unmarshal(b, &dashboard); err != nil {
		t.Fatal(err)
	}
	if len(dashboard.Panels) == 0 {
		t.Fatal("the profiles dashboard has no panels")
	}
	since := time.Now()
	t.Run("chat", TestInstallChatThroughTheUIReachesTheGatewayAgent)

	var services []string
	path := fmt.Sprintf("/api/datasources/uid/pyroscope/resources/labelValues?label=service_name&query=%%7B%%7D&start=%d&end=%d",
		since.Add(-time.Minute).UnixMilli(), time.Now().UnixMilli())
	if code := grafanaGet(t, path, password, &services); code != http.StatusOK || !slices.Contains(services, "robotelos-gateway") {
		t.Errorf("the service variable's values = %d %v, want robotelos-gateway among them", code, services)
	}

	deadline := time.Now().Add(90 * time.Second)
	for _, p := range dashboard.Panels {
		optional := p.Targets[0]["profileTypeId"] == "process_cpu:cpu:nanoseconds:cpu:nanoseconds"
		for {
			code, total := panelTotal(t, password, p, since)
			if code == http.StatusOK && (total > 0 || optional) {
				t.Logf("%s: total %g", p.Title, total)
				break
			}
			if time.Now().After(deadline) {
				t.Errorf("the panel %q has no data after 90 s (status %d)", p.Title, code)
				break
			}
			time.Sleep(3 * time.Second)
		}
	}
}

// pyroscopeTotal asks Grafana's Pyroscope data source for the merged profile of one type of a service since a
// time, and returns the status and the profile's total.
func pyroscopeTotal(t *testing.T, password, service, profileType string, since time.Time) (int, int64) {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"profileTypeID": profileType,
		"labelSelector": fmt.Sprintf(`{service_name=%q}`, service),
		"start":         since.UnixMilli(),
		"end":           time.Now().UnixMilli(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	address := envOr("ROBOTELOS_INSTALL_GRAFANA", "http://127.0.0.1:3330") +
		"/api/datasources/proxy/uid/pyroscope/querier.v1.QuerierService/SelectMergeStacktraces"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth("admin", password)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("query Pyroscope: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, 0
	}
	// Pyroscope's JSON writes 64 bit integers as strings and leaves out zeros.
	var answer struct {
		Flamegraph struct {
			Total string `json:"total"`
		} `json:"flamegraph"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
		t.Fatalf("query Pyroscope: %v", err)
	}
	if answer.Flamegraph.Total == "" {
		return resp.StatusCode, 0
	}
	total, err := strconv.ParseInt(answer.Flamegraph.Total, 10, 64)
	if err != nil {
		t.Fatalf("query Pyroscope: %v", err)
	}
	return resp.StatusCode, total
}

// TestInstallProfilingShowsTheGatewayInPyroscope checks that, after chat messages, Grafana's Pyroscope data source
// holds profiles of the gateway taken since the test began.
func TestInstallProfilingShowsTheGatewayInPyroscope(t *testing.T) {
	requireInstall(t)
	password := grafanaPassword(t)
	since := time.Now()
	t.Run("chat", TestInstallChatThroughTheUIReachesTheGatewayAgent)

	// A goroutine and a heap profile of a running server always hold something. The others depend on the load:
	// they are only logged.
	required := []string{"goroutine:goroutine:count:goroutine:count", "memory:inuse_space:bytes:space:bytes"}
	deadline := time.Now().Add(90 * time.Second)
	for _, profileType := range required {
		for {
			code, total := pyroscopeTotal(t, password, "robotelos-gateway", profileType, since)
			if total > 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Errorf("Pyroscope has no %s of robotelos-gateway after 90 s (status %d)", profileType, code)
				break
			}
			time.Sleep(3 * time.Second)
		}
	}
	for _, profileType := range append(required,
		"process_cpu:cpu:nanoseconds:cpu:nanoseconds",
		"memory:alloc_space:bytes:space:bytes",
		"mutex:contentions:count:contentions:count",
		"block:contentions:count:contentions:count",
	) {
		code, total := pyroscopeTotal(t, password, "robotelos-gateway", profileType, since)
		t.Logf("%s: status %d, total %d", profileType, code, total)
	}
}

// TestInstallProfilingShowsTheControlPlaneAndFleetAgentInPyroscope checks that Pyroscope holds goroutine profiles of
// the control plane and of the fleet agent taken since the test began, and of the engine where it is installed. All
// run goroutines without any load.
func TestInstallProfilingShowsTheControlPlaneAndFleetAgentInPyroscope(t *testing.T) {
	requireInstall(t)
	password := grafanaPassword(t)
	since := time.Now()
	deadline := since.Add(90 * time.Second)
	services := []string{"robotelos-controlplane", "robotelos-fleet-agent"}
	if engineInstalled(t) {
		services = append(services, "robotelos-engine")
	}
	for _, service := range services {
		for {
			code, total := pyroscopeTotal(t, password, service, "goroutine:goroutine:count:goroutine:count", since)
			if total > 0 {
				t.Logf("%s: goroutine total %d", service, total)
				break
			}
			if time.Now().After(deadline) {
				t.Errorf("Pyroscope has no goroutine profile of %s after 90 s (status %d)", service, code)
				break
			}
			time.Sleep(3 * time.Second)
		}
	}
}
