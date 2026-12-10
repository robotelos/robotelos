// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package operatorapp

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/version"
)

// The operator logs its build before it looks for a Kubernetes configuration. The test points the
// lookup at nothing, so that no kubeconfig of the machine is ever read.
func TestRunLogsTheBuildBeforeItLooksForAKubeconfig(t *testing.T) {
	ov, oc := version.Version, version.Commit
	version.Version, version.Commit = "7.8.9", "0123456789abcdef"
	t.Cleanup(func() { version.Version, version.Commit = ov, oc })
	empty := t.TempDir()
	t.Setenv("KUBECONFIG", empty+"/none")
	t.Setenv("HOME", empty)
	t.Setenv("USERPROFILE", empty)
	t.Setenv("KUBERNETES_SERVICE_HOST", "")
	t.Setenv("KUBERNETES_SERVICE_PORT", "")
	var out, buf bytes.Buffer
	if code := execute([]string{"--namespace", "x"}, &out, &buf); code != 1 {
		t.Fatalf("execute() = %d without a Kubernetes configuration, want 1; stderr %q", code, buf.String())
	}
	if !strings.Contains(buf.String(), "robotelos-operator: load Kubernetes config:") {
		t.Fatalf("stderr %q does not name the failure", buf.String())
	}
	first, _, _ := strings.Cut(buf.String(), "\n")
	var rec map[string]any
	if err := json.Unmarshal([]byte(first), &rec); err != nil {
		t.Fatalf("the first log line %q is not JSON: %v", first, err)
	}
	if rec["version"] != "7.8.9" || rec["commit"] != "0123456789abcdef" {
		t.Fatalf("the first log line %v lacks the version and the commit", rec)
	}
}
