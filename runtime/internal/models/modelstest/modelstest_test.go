// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package modelstest_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/models/modelstest"
)

func chat(t *testing.T, url, system, user string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"messages": []map[string]string{{"role": "system", "content": system}, {"role": "user", "content": user}}})
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url+"/api/chat", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	var out struct{ Message struct{ Content string } }
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out.Message.Content
}

func TestTheFakeTellsTheThreePromptsApartAndCountsThem(t *testing.T) {
	url, calls := modelstest.Server(t, modelstest.Script{
		Interpreter: func(u string) string { return "interp:" + u },
		Planner:     func(string) string { return `{"status":"PLAN"}` },
	})
	if got := chat(t, url, "You classify one finalized user turn for x", "hi"); got != "interp:hi" {
		t.Errorf("interpreter: %q", got)
	}
	if got := chat(t, url, "You turn one request for work into a short plan", "x"); got != `{"answer":{"status":"PLAN"}}` {
		t.Errorf("the planner's answer comes wrapped, as its schema asks: %q", got)
	}
	if got := chat(t, url, "You write the messages an assistant sends", `<fact id="f1" kind="user.message">{}</fact>`); !strings.Contains(got, "REPLY") {
		t.Errorf("narrator: %q", got)
	}
	if i, p, n := calls.Counts(); i != 1 || p != 1 || n != 1 {
		t.Errorf("counts %d %d %d", i, p, n)
	}
	// An unscripted kind answers with an empty object, which the callers refuse.
	url2, _ := modelstest.Server(t, modelstest.Script{})
	if got := chat(t, url2, "You classify one finalized user turn", "x"); got != "{}" {
		t.Errorf("an unscripted interpreter must not invent an answer: %q", got)
	}
	// The tags and capability endpoints the plugin asks for exist; anything else is not found.
	for path, want := range map[string]int{"/api/tags": 200, "/api/show": 200, "/nothing": 404} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url+path, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != want && path != "/api/show" {
			t.Errorf("%s: %d, want %d", path, resp.StatusCode, want)
		}
	}
}

func TestNarrateRelyOnTheMostTellingFact(t *testing.T) {
	cases := map[string]string{
		`<fact id="f1" kind="user.message">{}</fact><fact id="f2" kind="goal.achieved">{}</fact>`:    `"GOAL_ACHIEVED"`,
		`<fact id="f1" kind="user.message">{}</fact><fact id="f2" kind="plan.needs_input">{}</fact>`: `"NEEDS_INPUT"`,
		`<fact id="f1" kind="user.message">{}</fact><fact id="f2" kind="plan.unsupported">{}</fact>`: `"CANNOT_DO"`,
		`<fact id="f1" kind="user.message">{}</fact><fact id="f2" kind="work.accepted">{}</fact>`:    `"WORK_ACCEPTED"`,
		`<fact id="f3" kind="progress.step_done">{}</fact>`:                                          `"PROGRESS"`,
		`<fact id="f3" kind="progress.plan_ready">{}</fact>`:                                         `"PROGRESS"`,
		`<fact id="f1" kind="user.message">{}</fact>`:                                                `"REPLY"`,
		`nothing recognisable`: `"REPLY"`,
		// A spoken yes that approved nothing must be told (robotelos/robotelos#522), even beside a question that is still open.
		`<fact id="f1" kind="user.message">{}</fact><fact id="f2" kind="plan.needs_input">{}</fact><fact id="v1" kind="approval.spoken_yes_gave_up">{}</fact>`: `"SPOKEN_YES_GAVE_UP"`,
		`<fact id="f1" kind="user.message">{}</fact><fact id="q1" kind="approval.asked_again">{}</fact>`:                                                       `"ASKS_APPROVAL_AGAIN"`,
	}
	for user, want := range cases {
		if got := modelstest.Narrate(user); !strings.Contains(got, want) {
			t.Errorf("%s: %s, want %s", user, got, want)
		}
	}
	if got := modelstest.Narrate(`<fact id="f9" kind="goal.achieved">{}</fact>`); !strings.Contains(got, `"fact":"f9"`) {
		t.Errorf("the assertion must name the fact it relies on: %s", got)
	}
}
