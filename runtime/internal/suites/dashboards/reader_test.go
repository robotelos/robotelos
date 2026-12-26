// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dashboards_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/suites/dashboards"
)

// A file that the reader does not understand must stop the tests that use it, not shorten the list they check.
func TestTheReaderRefusesFilesItCannotJudge(t *testing.T) {
	const (
		panel = `{"uid": "d", "title": "D", "panels": [{"title": "P", "type": "timeseries", "datasource": {"uid": "prometheus"}, "targets": [{"expr": "a"}]}]}`
		rule  = `
groups:
  - name: g
    rules:
      - uid: r
        title: R
        condition: B
        data:
          - {refId: A, datasourceUid: prometheus, model: {expr: a}}
          - {refId: B, datasourceUid: __expr__, model: {type: threshold, conditions: [{evaluator: {type: gt, params: [3]}}]}}
`
	)
	for name, c := range map[string]struct{ panel, rule, want string }{
		"both are fine":                 {panel, rule, ""},
		"a dashboard without a uid":     {strings.Replace(panel, `"uid": "d", `, "", 1), rule, "dashboard D needs a uid"},
		"a panel without a query":       {strings.Replace(panel, `{"expr": "a"}`, "", 1), rule, "D / P needs a datasource and a query"},
		"a panel without a datasource":  {strings.Replace(panel, `"datasource": {"uid": "prometheus"}, `, "", 1), rule, "D / P needs a datasource and a query"},
		"a rule without a uid":          {panel, strings.Replace(rule, "uid: r\n", "folder: x\n", 1), `rule "R" needs a uid and a condition`},
		"a rule that asks nothing":      {panel, strings.Replace(rule, "datasourceUid: prometheus", "datasourceUid: __expr__", 1), `rule "R" needs a query`},
		"a rule that fires below":       {panel, strings.Replace(rule, "type: gt", "type: lt", 1), "one threshold with the evaluator gt"},
		"a condition that is not there": {panel, strings.Replace(rule, "condition: B", "condition: C", 1), "no valid threshold for the condition C"},
		"no rule":                       {panel, "groups: []", "no alert rules"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for path, text := range map[string]string{"dashboards/d.json": c.panel, "provisioning/alert-rules.yaml": c.rule} {
				path = filepath.Join(dir, path)
				if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := dashboards.Queries(dir)
			if c.want == "" {
				if err != nil || len(got) != 2 || !got[1].Rule || got[1].Above != 3 {
					t.Fatalf("got %+v, %v, want the query of the panel and the rule above 3", got, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want %q", err, c.want)
			}
		})
	}
}

// A file that cannot be read or parsed is an error with its cause, never an empty list.
func TestTheReaderRefusesBrokenOrMissingFiles(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"a dashboard that is not JSON": {map[string]string{"dashboards/d.json": "{", "provisioning/alert-rules.yaml": "groups: []"}, "d.json"},
		"rules that are not YAML":      {map[string]string{"provisioning/alert-rules.yaml": "groups: ["}, "parse the alert rules"},
		"no rules file":                {map[string]string{"dashboards/d.json": `{"uid": "d"}`}, "read the alert rules"},
		"a dashboard that is a folder": {map[string]string{"dashboards/d.json/x": "", "provisioning/alert-rules.yaml": "groups: []"}, "read a dashboard"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for path, text := range c.files {
				path = filepath.Join(dir, path)
				if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if got, err := dashboards.Queries(dir); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, %v, want an error with %q", got, err, c.want)
			}
		})
	}
}
