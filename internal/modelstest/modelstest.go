// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package modelstest is a fake model server for tests that run the real composition: the
// processes, the transports and the database are real, and only the model is scripted. It speaks
// the part of Ollama's API that the models package uses and tells the three prompts apart by their
// system prompts, so a test scripts the interpreter, the planner and the narrator separately.
package modelstest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// The token counts the fake states with every answer.
const (
	PromptTokens = 11
	AnswerTokens = 7
)

// Script answers the three kinds of call. A nil function answers with an empty JSON object, which
// the callers refuse, so a test that needs a model scripts it.
type Script struct {
	// Interpreter gets the user message of the interpreter's call and returns its answer.
	Interpreter func(user string) string
	// Planner gets the user message of the planner's call.
	Planner func(user string) string
	// Narrator gets the user message of the narrator's call; Narrate is the default.
	Narrator func(user string) string
	// Selector gets the user message of the call that chooses capabilities from the index (a catalog above taskplanner.SelectionThreshold). It
	// returns the object with the member "capabilities".
	Selector func(user string) string
}

// Calls counts what the fake was asked, by kind.
type Calls struct {
	mu                             sync.Mutex
	interpreter, planner, narrator int
}

// Counts returns how often each kind was asked.
func (c *Calls) Counts() (interpreter, planner, narrator int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.interpreter, c.planner, c.narrator
}

// Server starts the fake and returns its address and its counters.
func Server(t *testing.T, s Script) (url string, calls *Calls) {
	t.Helper()
	calls = &Calls{}
	if s.Narrator == nil {
		s.Narrator = Narrate
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{{"name": "fake", "model": "fake"}}})
		case "/api/show":
			_ = json.NewEncoder(w).Encode(map[string]any{"capabilities": []string{"completion"}})
		case "/api/chat":
			var body struct {
				Messages []struct{ Role, Content string } `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			system, user := "", ""
			if n := len(body.Messages); n > 0 {
				system, user = body.Messages[0].Content, body.Messages[n-1].Content
			}
			answer := "{}"
			calls.mu.Lock()
			switch {
			case strings.Contains(system, "classify one finalized user turn"):
				calls.interpreter++
				if s.Interpreter != nil {
					answer = s.Interpreter(user)
				}
			case strings.Contains(system, "decide which capabilities of the catalog are needed"):
				if s.Selector != nil {
					answer = s.Selector(user)
				}
			case strings.Contains(system, "turn one request for work into a short plan"):
				calls.planner++
				if s.Planner != nil {
					answer = s.Planner(user)
				}
			default:
				calls.narrator++
				answer = s.Narrator(user)
			}
			calls.mu.Unlock()
			// The planner's answer, and the choice, arrive wrapped, as their schemas ask for.
			if (strings.Contains(system, "turn one request for work into a short plan") || strings.Contains(system, "decide which capabilities of the catalog are needed")) && !strings.HasPrefix(strings.TrimSpace(answer), `{"answer"`) {
				answer = `{"answer":` + answer + `}`
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "fake", "done": true, "message": map[string]string{"role": "assistant", "content": answer},
				"prompt_eval_count": PromptTokens, "eval_count": AnswerTokens,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL, calls
}

var fact = regexp.MustCompile(`<fact id="([^"]+)" kind="([^"]+)">`)

// Narrate writes a message that relies on the most telling fact of the request, the way a good
// model would: it can only say what the facts say.
func Narrate(user string) string {
	byKind := map[string]string{}
	for _, m := range fact.FindAllStringSubmatch(user, -1) {
		if _, ok := byKind[m[2]]; !ok {
			byKind[m[2]] = m[1]
		}
	}
	type pick struct{ kind, assert, text string }
	for _, p := range []pick{
		// A spoken yes that approved nothing must be told (robotelos/robotelos#522): it comes before every other fact.
		{"approval.spoken_yes_gave_up", "SPOKEN_YES_GAVE_UP", "Nothing was approved, and nothing was done."},
		{"approval.asked_again", "ASKS_APPROVAL_AGAIN", "Nothing was approved yet. May I go ahead with the step I asked about?"},
		{"goal.status", "GOAL_STATUS", "This is how it stands."},
		{"goal.achieved", "GOAL_ACHIEVED", "Done: your request is finished."},
		{"plan.needs_input", "NEEDS_INPUT", "Quick question: what is missing?"},
		{"plan.unsupported", "CANNOT_DO", "I cannot do that."},
		{"plan.blocked", "CANNOT_DO", "I cannot go on without that value."},
		{"work.cancelled", "CANCELLED", "Stopped: the work is cancelled."},
		{"work.none", "NOTHING_TO_CANCEL", "There is nothing to stop."},
		{"work.paused", "WORK_PAUSED", "Paused: I wait until you say go on."},
		{"work.resumed", "WORK_RESUMED", "Going on."},
		{"work.limit", "WORK_LIMIT", "There is too much open at once. Finish or drop something first."},
		{"work.which", "WHICH_WORK", "Which one do you mean?"},
		{"progress.step_done", "PROGRESS", "One step is done."},
		{"progress.plan_ready", "PROGRESS", "I have a plan and I am starting."},
		{"work.accepted", "WORK_ACCEPTED", "On it. I will tell you when it is done."},
	} {
		if id, ok := byKind[p.kind]; ok {
			return answer(p.text, p.assert, id)
		}
	}
	if id, ok := byKind["user.act"]; ok && strings.Contains(user, "CANCEL_WORK") {
		return answer("Okay, I will stop that.", "REPLY", id)
	}
	return answer("Hello from the goal agent.", "REPLY", firstOr(byKind["user.message"], "f1"))
}

func answer(text, kind, factID string) string {
	b, _ := json.Marshal(map[string]any{"text": text, "asserts": []map[string]string{{"kind": kind, "fact": factID}}})
	return string(b)
}

func firstOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
