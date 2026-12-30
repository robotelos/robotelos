//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// mcpServerDoc is an McpServer file with the given bindings (environment, url pairs).
func mcpServerDoc(name, authType string, bindings ...[2]string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "apiVersion: robotelos.io/v1\nkind: McpServer\nmetadata:\n  name: %s\nspec:\n  title: Mock\n  transport: streamable_http\n  authType: %s\n  bindings:\n", name, authType)
	for _, p := range bindings {
		fmt.Fprintf(&b, "    - {environment: %s, url: %q}\n", p[0], p[1])
	}
	return b.String()
}

// applyMcpServerDoc applies the file and returns the text it printed.
func (h *cliHarness) applyMcpServerDoc(user, acct, doc string) (string, error) {
	h.t.Helper()
	return h.runArgs(user, "apply", "-f", writeRaw(h.t, "mcp.yaml", doc), "--account", acct)
}

// applyMcpServerID applies the file and returns the id of the server it printed with -o json.
func (h *cliHarness) applyMcpServerID(user, acct, doc string) string {
	h.t.Helper()
	out, err := h.runArgs(user, "apply", "-f", writeRaw(h.t, "mcp.yaml", doc), "--account", acct, "-o", "json")
	if err != nil {
		h.t.Fatalf("apply McpServer: %v\n%s", err, out)
	}
	var items []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) == 0 || items[0].ID == "" {
		h.t.Fatalf("apply output = %s (%v)", out, err)
	}
	return items[0].ID
}

func TestApplyingAnMcpServerTwiceKeepsEveryVersionAndRefusesWhatWouldReachALiveConnection(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID
	url := h.s.McpMock.URL + "/mcp"
	doc := mcpServerDoc("mock", "none", [2]string{"stg", url}, [2]string{"dev", url}, [2]string{"prod", url})

	out, err := h.applyMcpServerDoc(owner, acct, doc)
	if err != nil || !strings.Contains(out, "mcp-server/mock created version 1") || !strings.Contains(out, "binding mock/dev created") || !strings.Contains(out, "binding mock/prod created") {
		t.Fatalf("first apply: %v\n%s", err, out)
	}
	id := h.applyMcpServerID(owner, acct, doc)
	versions := func() string {
		s, err := h.run(owner, "mcp-server show "+acct+" "+id)
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		b.WriteString(s)
		for _, env := range []string{"dev", "stg", "prod"} {
			o, err := h.run(owner, "mcp-server binding show "+acct+" "+id+" --environment "+env+" -o json")
			if err != nil {
				t.Fatal(err)
			}
			var j struct {
				Version   int    `json:"version"`
				VersionID string `json:"versionId"`
				UpdatedAt string `json:"updatedAt"`
			}
			if err := json.Unmarshal([]byte(o), &j); err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&b, "%s %d %s %s\n", env, j.Version, j.VersionID, j.UpdatedAt)
		}
		return b.String()
	}
	before := versions()
	out, err = h.applyMcpServerDoc(owner, acct, doc)
	if err != nil || strings.Contains(out, "created") || strings.Contains(out, "changed:") || !strings.Contains(out, "mcp-server/mock unchanged version 1") {
		t.Fatalf("second apply: %v\n%s", err, out)
	}
	if after := versions(); after != before {
		t.Fatalf("the second apply moved something:\nbefore %s\nafter %s", before, after)
	}

	// A changed address is refused before any write, even next to a title change.
	changed := strings.Replace(strings.Replace(doc, "title: Mock", "title: Changed", 1), url, url+"x", 1)
	if _, err := h.applyMcpServerDoc(owner, acct, changed); err == nil || !strings.Contains(err.Error(), "mcp-server binding update") {
		t.Fatalf("a changed address = %v, want a refusal that points to binding update", err)
	}
	if after := versions(); after != before {
		t.Fatalf("a refused apply wrote:\n%s", after)
	}
	// A title change alone keeps the version.
	if out, err := h.applyMcpServerDoc(owner, acct, strings.Replace(doc, "title: Mock", "title: Changed", 1)); err != nil || !strings.Contains(out, "mcp-server/mock changed: was version 1 (updated_at ") {
		t.Fatalf("title change: %v\n%s", err, out)
	}
}

func TestApplyingAnMcpServerWithAnAllBindingRefusesASpecificOneAndCompletesAPartialCreate(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID
	url := h.s.McpMock.URL + "/mcp"
	id := h.applyMcpServerID(owner, acct, mcpServerDoc("mock", "none", [2]string{"all", url}))

	_, err := h.applyMcpServerDoc(owner, acct, mcpServerDoc("mock", "none", [2]string{"all", url}, [2]string{"dev", url}))
	if err == nil || !strings.Contains(err.Error(), "mcp-server binding create") || !strings.Contains(err.Error(), "all") {
		t.Fatalf("a dev binding next to all = %v, want a refusal that points to binding create", err)
	}
	out, err := h.run(owner, "mcp-server binding list "+acct+" "+id)
	if err != nil || strings.Count(out, "unknown") != 1 {
		t.Fatalf("a refused apply wrote a binding: %v\n%s", err, out)
	}

	// A partial create: the server and its first binding exist, a second binding is missing. Applying completes it.
	id2 := h.applyMcpServerID(owner, acct, mcpServerDoc("partial", "none", [2]string{"dev", url}))
	out, err = h.applyMcpServerDoc(owner, acct, mcpServerDoc("partial", "none", [2]string{"dev", url}, [2]string{"stg", url}))
	if err != nil || !strings.Contains(out, "binding partial/dev unchanged") || !strings.Contains(out, "binding partial/stg created") {
		t.Fatalf("completing apply: %v\n%s", err, out)
	}
	if list, err := h.run(owner, "mcp-server binding list "+acct+" "+id2); err != nil || !strings.Contains(list, "stg") {
		t.Fatalf("bindings = %v\n%s", err, list)
	}
}
