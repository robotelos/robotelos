// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dashboards

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"
)

// Query is one PromQL expression of a dashboard panel or of an alert rule.
type Query struct {
	Where      string // the title of the dashboard and panel, or of the rule, for messages
	UID        string // of the dashboard or of the rule
	Datasource string
	Expr       string
	Rule       bool
	Above      float64 // of a rule: it fires when the value is above this
}

// ParticipationMetrics are the seven series of robotelos_participation_*. The telemetry test of the
// process robotelos-participation requires every one of them in the Prometheus of the stack.
var ParticipationMetrics = []string{
	"robotelos_participation_activations", "robotelos_participation_closing_oldest_age_seconds",
	"robotelos_participation_reads_total", "robotelos_participation_sweep_looks_total",
	"robotelos_participation_sweep_visits_total", "robotelos_participation_leftovers_looks_total",
	"robotelos_participation_leftovers_removals_total",
}

type dashboardFile struct {
	UID, Title string
	Panels     []struct {
		Title, Type string
		Datasource  *struct{ UID string }
		Targets     []struct{ Expr string }
	}
}

type ruleFile struct {
	Groups []struct {
		Name  string
		Rules []struct {
			UID, Title, Condition string
			Data                  []struct {
				RefID         string `yaml:"refId"`
				DatasourceUID string `yaml:"datasourceUid"`
				Model         struct {
					Expr       string
					Type       string
					Conditions []struct {
						Evaluator struct {
							Type   string
							Params []float64
						}
					}
				}
			}
		}
	}
}

// Queries reads every query of the dashboards and alert rules below dir (deploy/dev/grafana).
// It returns an error for a panel without a datasource or a query, a dashboard or rule without
// a uid, a rule without a condition or a query, no rule at all, and a rule whose condition is
// not one threshold with the evaluator gt.
func Queries(dir string) ([]Query, error) {
	files, err := filepath.Glob(filepath.Join(dir, "dashboards", "*.json"))
	if err != nil {
		return nil, fmt.Errorf("list the dashboards: %w", err)
	}
	var out []Query
	var errs []error
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, fmt.Errorf("read a dashboard: %w", err)
		}
		var d dashboardFile
		if err := json.Unmarshal(b, &d); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		if d.UID == "" {
			errs = append(errs, fmt.Errorf("dashboard %s needs a uid", d.Title))
		}
		for _, p := range d.Panels {
			if p.Type == "row" {
				continue
			}
			if len(p.Targets) == 0 || p.Datasource == nil {
				errs = append(errs, fmt.Errorf("%s / %s needs a datasource and a query", d.Title, p.Title))
				continue
			}
			for _, tg := range p.Targets {
				out = append(out, Query{Where: d.Title + " / " + p.Title, UID: d.UID, Datasource: p.Datasource.UID, Expr: tg.Expr})
			}
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, "provisioning", "alert-rules.yaml"))
	if err != nil {
		return nil, fmt.Errorf("read the alert rules: %w", err)
	}
	var f ruleFile
	if err := yaml.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("parse the alert rules: %w", err)
	}
	rules := 0
	for _, g := range f.Groups {
		for _, r := range g.Rules {
			rules++
			if r.UID == "" || r.Condition == "" {
				errs = append(errs, fmt.Errorf("rule %q needs a uid and a condition", r.Title))
				continue
			}
			above, found := 0.0, false
			for _, q := range r.Data {
				if q.RefID != r.Condition {
					continue
				}
				c := q.Model.Conditions
				if q.Model.Type != "threshold" || len(c) != 1 || c[0].Evaluator.Type != "gt" || len(c[0].Evaluator.Params) != 1 {
					errs = append(errs, fmt.Errorf("rule %q: the condition %s must be one threshold with the evaluator gt and one value", r.Title, r.Condition))
					break
				}
				above, found = c[0].Evaluator.Params[0], true
			}
			if !found {
				errs = append(errs, fmt.Errorf("rule %q: no valid threshold for the condition %s", r.Title, r.Condition))
				continue
			}
			asked := 0
			for _, q := range r.Data {
				if q.DatasourceUID == "__expr__" {
					continue
				}
				asked++
				out = append(out, Query{Where: "rule " + r.Title, UID: r.UID, Datasource: q.DatasourceUID, Expr: q.Model.Expr, Rule: true, Above: above})
			}
			if asked == 0 {
				errs = append(errs, fmt.Errorf("rule %q needs a query", r.Title))
			}
		}
	}
	if rules == 0 {
		errs = append(errs, errors.New("no alert rules"))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("the grafana files: %w", err)
	}
	return out, nil
}
