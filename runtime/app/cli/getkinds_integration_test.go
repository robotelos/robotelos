//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

// roundTrip applies doc, reads the resource back with `get ... -o yaml`, applies that output from standard input and
// checks that apply says unchanged and that the stored version and updated_at (the JSON of get) did not move.
func (h *cliHarness) roundTrip(user, acct, doc, unchanged string, get ...string) string {
	h.t.Helper()
	if out, err := h.applyDoc(user, acct, doc); err != nil {
		h.t.Fatalf("apply: %v\n%s", err, out)
	}
	args := append(append([]string{"get"}, get...), "--account", acct)
	before, err := h.runArgs(user, append(args, "-o", "json")...)
	if err != nil {
		h.t.Fatalf("get json: %v", err)
	}
	yaml, err := h.runArgs(user, append(args, "-o", "yaml")...)
	if err != nil {
		h.t.Fatalf("get yaml: %v\n%s", err, yaml)
	}
	out, err := h.runArgsIn(user, strings.NewReader(yaml), "apply", "-f", "-", "--account", acct)
	if err != nil || !strings.Contains(out, unchanged) || strings.Contains(out, "changed:") || strings.Contains(out, "created") {
		h.t.Fatalf("apply of the yaml: %v\n%s\n--- yaml:\n%s", err, out, yaml)
	}
	after, err := h.runArgs(user, append(args, "-o", "json")...)
	if err != nil || after != before {
		h.t.Fatalf("the resource moved (%v):\nbefore %s\nafter %s", err, before, after)
	}
	return yaml
}

func (h *cliHarness) applyDoc(user, acct, doc string) (string, error) {
	h.t.Helper()
	return h.runArgs(user, "apply", "-f", writeRaw(h.t, "doc.yaml", doc), "--account", acct)
}

func TestGetPromptRoundTripsThroughApplyOnTheRealDatabase(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID
	h.roundTrip(owner, acct, promptDoc("minimal", "", "", "Hello", ""), "prompt/minimal unchanged version 1", "prompt", "minimal")
	full := promptDoc("full", "personal", "", "Hi {{who}}", "  description: says hi\n  args:\n    - {name: who, required: true}\n  features:\n    contextDependent: true\n  outputMode: object\n  outputSchema:\n    type: object\n    properties:\n      reply: {type: string}\n  outputStrict: false\n")
	yaml := h.roundTrip(owner, acct, full, "prompt/full unchanged version 1", "prompt", "full", "--scope", "personal")
	if !strings.Contains(yaml, "outputStrict: false") || strings.Contains(yaml, "generation") {
		t.Errorf("yaml:\n%s", yaml)
	}
	// a name is unique in the account (#227): a team prompt of a personal prompt's name is refused with the service's
	// conflict text, and the name resolves without a scope; a substring is not a name
	if out, err := h.applyDoc(owner, acct, promptDoc("full", "team", "", "team copy", "")); err == nil || !strings.Contains(err.Error(), "a prompt with this name already exists") {
		t.Errorf("a team prompt of a personal prompt's name = %v\n%s", err, out)
	}
	if out, err := h.runArgs(owner, "get", "prompt", "full", "-o", "yaml", "--account", acct); err != nil || !strings.Contains(out, "scope: personal") {
		t.Errorf("get without a scope = %v\n%s", err, out)
	}
	if _, err := h.runArgs(owner, "get", "prompt", "ful", "--account", acct); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("substring = %v", err)
	}
	list, err := h.runArgs(owner, "get", "prompts", "-o", "yaml", "--account", acct)
	if err != nil || strings.Count(list, "kind: Prompt") < 2 || !strings.Contains(list, "\n---\n") {
		t.Errorf("list: %v\n%s", err, list)
	}
	// a top-level status is ignored, a misspelled spec key is not
	if out, err := h.applyDoc(owner, acct, promptDoc("minimal", "", "", "Hello", "")+"status:\n  version: 9\n"); err != nil || !strings.Contains(out, "unchanged") {
		t.Errorf("status: %v\n%s", err, out)
	}
	if _, err := h.applyDoc(owner, acct, promptDoc("minimal", "", "", "Hello", "  contnt: x\n")); err == nil {
		t.Error("a misspelled key was accepted")
	}
}

func TestGetModelRoundTripsAndKeepsSecretsOut(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID
	doc := func(name, extra string) string {
		return "apiVersion: robotelos.io/v1\nkind: Model\nmetadata:\n  name: " + name + "\nspec:\n  type: chat\n  provider: openai\n  providerModelId: gpt-4.1\n  authStrategy: api_key\n" + extra
	}
	h.roundTrip(owner, acct, doc("minimal", ""), "model/minimal unchanged version 1", "model", "minimal")
	yaml := h.roundTrip(owner, acct, doc("full", "  authConfig:\n    baseURL: https://x.test\n  contextWindow: 1000\n  maxOutputTokens: 200\n  labels:\n    team: a\n  capabilities: [vision, streaming]\n"), "model/full unchanged version 1", "model", "full")
	if !strings.Contains(yaml, "baseURL: https://x.test") || strings.Contains(yaml, "secret") {
		t.Errorf("yaml:\n%s", yaml)
	}
	for _, args := range [][]string{{"model", "full", "-o", "json"}, {"models", "-o", "json"}, {"models"}} {
		out, err := h.runArgs(owner, append(append([]string{"get"}, args...), "--account", acct)...)
		if err != nil || strings.Contains(out, "x.test") || strings.Contains(out, "secret://") {
			t.Errorf("get %v: %v\n%s", args, err, out)
		}
	}
	names, err := h.runArgs(owner, "get", "model", "-o", "name", "--account", acct)
	if err != nil || !strings.Contains(names, "model/full\n") || !strings.Contains(names, "model/minimal\n") {
		t.Errorf("names: %v %q", err, names)
	}
	if out, err := h.applyDoc(owner, acct, doc("minimal", "")+"status:\n  version: 9\n"); err != nil || !strings.Contains(out, "unchanged") {
		t.Errorf("status: %v\n%s", err, out)
	}
}

func TestGetSkillRoundTripsThroughApplyOnTheRealDatabase(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID
	h.roundTrip(owner, acct, skillDoc("minimal", "", "", "Explain", ""), "skill/minimal unchanged version 1", "skill", "minimal")
	full := skillDoc("full", "personal", "", "Explain refunds", "  description: refunds\n  modality: both\n  channels: [web, phone]\n  examples: [refund my order]\n  features:\n    contextDependent: true\n")
	h.roundTrip(owner, acct, full, "skill/full unchanged version 1", "skill", "full", "--scope", "personal")
	// a name is unique in the account (#227): a team skill of a personal skill's name is refused with the service's
	// conflict text, and the name resolves without a scope
	if out, err := h.applyDoc(owner, acct, skillDoc("full", "team", "", "team copy", "")); err == nil || !strings.Contains(err.Error(), "a skill with this name already exists") {
		t.Errorf("a team skill of a personal skill's name = %v\n%s", err, out)
	}
	if out, err := h.runArgs(owner, "get", "skill", "full", "-o", "yaml", "--account", acct); err != nil || !strings.Contains(out, "scope: personal") {
		t.Errorf("get without a scope = %v\n%s", err, out)
	}
	list, err := h.runArgs(owner, "get", "skills", "-o", "yaml", "--account", acct)
	if err != nil || strings.Count(list, "kind: Skill") < 2 {
		t.Errorf("list: %v\n%s", err, list)
	}
	if out, err := h.applyDoc(owner, acct, skillDoc("minimal", "", "", "Explain", "")+"status:\n  version: 9\n"); err != nil || !strings.Contains(out, "unchanged") {
		t.Errorf("status: %v\n%s", err, out)
	}
}

func TestGetMcpServerRoundTripsThroughApplyOnTheRealDatabase(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID
	url := h.s.McpMock.URL + "/mcp"
	h.roundTrip(owner, acct, "apiVersion: robotelos.io/v1\nkind: McpServer\nmetadata:\n  name: minimal\nspec:\n  bindings:\n    - {environment: dev, url: "+url+"}\n", "mcp-server/minimal unchanged version 1", "mcp-server", "minimal")
	full := "apiVersion: robotelos.io/v1\nkind: McpServer\nmetadata:\n  name: full\nspec:\n  title: Full\n  description: every field\n  transport: streamable_http\n  authType: api_key\n  authConfig:\n    header: X-Key\n  forwardUserToken: true\n  bindings:\n    - {environment: dev, url: " + url + "}\n    - {environment: prod, url: " + url + "}\n"
	yaml := h.roundTrip(owner, acct, full, "mcp-server/full unchanged version 1", "mcp-server", "full")
	if strings.Contains(strings.ToLower(yaml), "secret") {
		t.Errorf("yaml has a secret reference:\n%s", yaml)
	}
	for _, args := range [][]string{{"mcp-servers", "-o", "yaml"}, {"mcp-server", "full", "-o", "json"}, {"mcp-servers"}} {
		out, err := h.runArgs(owner, append(append([]string{"get"}, args...), "--account", acct)...)
		if err != nil || strings.Contains(strings.ToLower(out), "secret") {
			t.Errorf("get %v: %v\n%s", args, err, out)
		}
	}
	if out, err := h.applyDoc(owner, acct, full+"status:\n  version: 9\n"); err != nil || !strings.Contains(out, "unchanged") {
		t.Errorf("status: %v\n%s", err, out)
	}
}
