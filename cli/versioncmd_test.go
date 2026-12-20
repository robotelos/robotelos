// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/version"
)

func stampVersion(t *testing.T) {
	t.Helper()
	ov, oc, ot, od := version.Version, version.Commit, version.TreeState, version.Date
	version.Version, version.Commit, version.TreeState, version.Date = "1.2.3", "0123456789abcdef", "clean", "2026-01-02T03:04:05Z"
	t.Cleanup(func() { version.Version, version.Commit, version.TreeState, version.Date = ov, oc, ot, od })
}

func TestVersionCommandPrintsTheBuildAsTextAndJSON(t *testing.T) {
	stampVersion(t)
	for _, args := range [][]string{{"version"}, {"version", "-o", "text"}} {
		var out, errOut bytes.Buffer
		if err := run(context.Background(), args, &out, &errOut, noEnv); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if !strings.HasPrefix(out.String(), "robotelos 1.2.3 (commit 0123456, built 2026-01-02T03:04:05Z, go") || strings.Count(out.String(), "\n") != 1 {
			t.Errorf("%v: text output %q", args, out.String())
		}
	}
	var out, errOut bytes.Buffer
	if err := run(context.Background(), []string{"version", "-o", "json"}, &out, &errOut, noEnv); err != nil {
		t.Fatal(err)
	}
	var info map[string]string
	if err := json.Unmarshal(out.Bytes(), &info); err != nil {
		t.Fatalf("json: %v\n%s", err, &out)
	}
	if info["version"] != "1.2.3" || info["commit"] != "0123456789abcdef" || info["treeState"] != "clean" || info["buildDate"] != "2026-01-02T03:04:05Z" || info["goVersion"] == "" || info["platform"] == "" {
		t.Fatalf("json info: %v", info)
	}
}

func TestVersionCommandRefusesAnUnknownFormat(t *testing.T) {
	var out, errOut bytes.Buffer
	err := run(context.Background(), []string{"version", "-o", "yaml"}, &out, &errOut, noEnv)
	if err == nil || !strings.Contains(err.Error(), "unknown output format") || out.Len() != 0 {
		t.Fatalf("err = %v, out %q; want a refusal that prints nothing", err, &out)
	}
}
