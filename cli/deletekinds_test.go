// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// ---- the Delete RPCs of the stores of the apply tests --------------------------------------------------------

type versioned interface {
	GetId() string
	GetVersion() int32
}

// storeRemove removes the resource of the id when the expected version is the stored one, as the real services do.
func storeRemove[T versioned](rows []T, id string, expected *int32, fail error) ([]T, error) {
	if fail != nil {
		return rows, fail
	}
	if expected == nil { // as protovalidate refuses a change with neither expected_version nor force
		return rows, status.Error(codes.InvalidArgument, "expected_version or force is required")
	}
	for i, r := range rows {
		if r.GetId() != id {
			continue
		}
		if *expected != r.GetVersion() {
			st, _ := status.New(codes.Aborted, "version conflict").WithDetails(&errdetails.ErrorInfo{
				Reason: "VERSION_CONFLICT", Metadata: map[string]string{"current_version": "999"},
			})
			return rows, st.Err()
		}
		return append(rows[:i:i], rows[i+1:]...), nil
	}
	return rows, status.Error(codes.NotFound, "not found")
}

// versionConflict is the refusal of the server for a version that moved, naming the stored version.
func versionConflict(current string) error {
	st, _ := status.New(codes.Aborted, "version conflict").WithDetails(&errdetails.ErrorInfo{
		Reason: "VERSION_CONFLICT", Metadata: map[string]string{"current_version": current},
	})
	return st.Err()
}

func (s *storePrompts) DeletePrompt(ctx context.Context, r *controlplanev1.DeletePromptRequest) (*emptypb.Empty, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.noteDeadline(ctx, "DeletePrompt")
	s.calls = append(s.calls, "DeletePrompt")
	var err error
	s.prompts, err = storeRemove(s.prompts, r.GetPromptId(), r.ExpectedVersion, s.fail["DeletePrompt"])
	return &emptypb.Empty{}, err
}

func (s *storeModels) DeleteModel(_ context.Context, r *controlplanev1.DeleteModelRequest) (*emptypb.Empty, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "DeleteModel")
	var err error
	s.models, err = storeRemove(s.models, r.GetModelId(), r.ExpectedVersion, s.fail["DeleteModel"])
	return &emptypb.Empty{}, err
}

func (s *storeSkills) DeleteSkill(_ context.Context, r *controlplanev1.DeleteSkillRequest) (*emptypb.Empty, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "DeleteSkill")
	var err error
	s.skills, err = storeRemove(s.skills, r.GetSkillId(), r.ExpectedVersion, s.fail["DeleteSkill"])
	return &emptypb.Empty{}, err
}

func (s *storeMcpServers) DeleteMcpServer(_ context.Context, r *controlplanev1.DeleteMcpServerRequest) (*emptypb.Empty, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "DeleteMcpServer")
	var err error
	s.servers, err = storeRemove(s.servers, r.GetServerId(), r.ExpectedVersion, s.fail["DeleteMcpServer"])
	return &emptypb.Empty{}, err
}

func (s *storePrompts) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.prompts)
}

func (s *storeModels) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.models)
}

func (s *storeSkills) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.skills)
}

func (s *storeMcpServers) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.servers)
}

// deleteFixture is one kind with a stored resource of the name, and a count of what the store keeps.
type deleteFixture struct {
	kind, name string
	count      func() int
}

func deleteFixtures(t *testing.T, e *cliEnv) []deleteFixture {
	t.Helper()
	prompts := newStorePrompts(t, e)
	prompts.seed("greeter", "team", "Hi")
	models := newStoreModels(t, e)
	models.models = append(models.models, &controlplanev1.Model{Id: "m1", Name: "gpt", ModelType: "chat", Provider: "openai", ProviderModelId: "gpt-4.1", Version: 3})
	skills := newStoreSkills(e)
	skills.seed("refund-policy", "team", "Explain")
	mcp := newStoreMcpServers(e)
	mcp.servers = append(mcp.servers, &controlplanev1.McpServer{Id: "s1", Name: "tools", Version: 2})
	return []deleteFixture{
		{"prompt", "greeter", prompts.count},
		{"model", "gpt", models.count},
		{"skill", "refund-policy", skills.count},
		{"mcp-server", "tools", mcp.count},
	}
}

// runDelete runs the CLI with standard input and returns both outputs.
func (e *cliEnv) runDelete(ctx context.Context, stdin io.Reader, args ...string) (stdout, stderr string, err error) {
	var out, errOut bytes.Buffer
	err = runWithInput(ctx, args, stdin, &out, &errOut, e.getenv, e.deps)
	return out.String(), errOut.String(), err
}

// ---- tests ---------------------------------------------------------------------------------------------------

func TestDeleteWithYesDeletesEachKindAndPrintsOneLine(t *testing.T) {
	e := newCLIEnv(t)
	for _, f := range deleteFixtures(t, e) {
		out, errOut, err := e.runDelete(t.Context(), strings.NewReader(""), "delete", f.kind, f.name, "--yes", "--account", "a1")
		if err != nil {
			t.Fatalf("delete %s %s --yes: %v (%s)", f.kind, f.name, err, errOut)
		}
		if want := f.kind + "/" + f.name + " deleted\n"; out != want || errOut != "" {
			t.Errorf("delete %s: stdout %q stderr %q, want stdout %q and nothing on stderr", f.kind, out, errOut, want)
		}
		if f.count() != 0 {
			t.Errorf("delete %s --yes left the resource stored", f.kind)
		}
	}
}

// The store refuses a delete without a version and one with a version other than the stored one, so a deletion of
// each kind proves the stored version was sent as the precondition.
func TestDeleteSendsTheStoredVersion(t *testing.T) {
	e := newCLIEnv(t)
	for _, f := range deleteFixtures(t, e) {
		if _, _, err := e.runDelete(t.Context(), nil, "delete", f.kind, f.name, "--yes", "--account", "a1"); err != nil {
			t.Errorf("delete %s: %v, want the stored version sent as the precondition", f.kind, err)
		}
		if f.count() != 0 {
			t.Errorf("delete %s left the resource stored", f.kind)
		}
	}
}

// A piped answer is read like one typed on a terminal: `echo y | robotelos delete KIND NAME` deletes each kind.
func TestDeleteReadsAPipedAnswerForEachKind(t *testing.T) {
	e := newCLIEnv(t)
	for _, f := range deleteFixtures(t, e) {
		out, errOut, err := e.runDelete(t.Context(), strings.NewReader("y\n"), "delete", f.kind, f.name, "--account", "a1")
		if err != nil {
			t.Fatalf("delete %s with a piped y: %v", f.kind, err)
		}
		if want := f.kind + "/" + f.name + " deleted\n"; out != want {
			t.Errorf("delete %s: stdout %q, want %q", f.kind, out, want)
		}
		if want := "delete " + f.kind + "/" + f.name + "? This cannot be undone. [y/N] "; errOut != want {
			t.Errorf("delete %s: stderr %q, want the question %q", f.kind, errOut, want)
		}
		if f.count() != 0 {
			t.Errorf("delete %s with a piped y left the resource", f.kind)
		}
	}
}

func TestDeleteAsksAndOnlyYesDeletes(t *testing.T) {
	const question = "delete prompt/greeter? This cannot be undone. [y/N] "
	for _, c := range []struct {
		answer string
		result string // "deleted", "declined" (an explicit no, exit 0) or "unanswered" (nothing read, an error)
	}{
		{"n\n", "declined"},
		{"no\n", "declined"},
		{"maybe\n", "declined"},
		{"yess\n", "declined"},
		{"yep\n", "declined"},
		{"\n", "unanswered"},
		{"", "unanswered"},
		{"  \r\n", "unanswered"},
		{"y\n", "deleted"},
		{"YES\n", "deleted"},
		{" Yes \r\n", "deleted"},
		{"Y", "deleted"},
	} {
		answer, result := c.answer, c.result
		e := newCLIEnv(t)
		fixtures := deleteFixtures(t, e)
		out, errOut, err := e.runDelete(t.Context(), strings.NewReader(answer), "delete", "prompt", "greeter", "--account", "a1")
		if errOut != question {
			t.Errorf("answer %q: stderr %q, want the question %q", answer, errOut, question)
		}
		wantOut, left := "", 1
		switch result {
		case "deleted":
			wantOut, left = "prompt/greeter deleted\n", 0
		case "declined":
			wantOut = "prompt/greeter not deleted\n"
		}
		if out != wantOut || fixtures[0].count() != left {
			t.Errorf("answer %q: stdout %q and %d stored, want %q and %d", answer, out, fixtures[0].count(), wantOut, left)
		}
		if result == "unanswered" {
			for _, want := range []string{"nothing was deleted", "no answer", "--yes"} {
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("answer %q: err = %v, want one that says %q", answer, err, want)
				}
			}
		} else if err != nil {
			t.Errorf("answer %q: %v", answer, err)
		}
	}
}

// slowAnswer is a terminal whose user answers after a pause.
type slowAnswer struct {
	pause  time.Duration
	answer string
	done   bool
}

func (r *slowAnswer) Read(p []byte) (int, error) {
	if r.done {
		return 0, io.EOF
	}
	time.Sleep(r.pause)
	r.done = true
	return copy(p, r.answer), nil
}

// The time a person takes to answer is not part of the 30 s limit of a command: the delete runs in a session of its
// own, whose deadline lies later than the one of the lookup by about the time the answer took.
func TestDeleteAnswerTimeIsNotPartOfTheCommandDeadline(t *testing.T) {
	e := newCLIEnv(t)
	prompts := newStorePrompts(t, e)
	prompts.seed("greeter", "team", "Hi")
	const pause = 600 * time.Millisecond
	if _, _, err := e.runDelete(t.Context(), &slowAnswer{pause: pause, answer: "y\n"}, "delete", "prompt", "greeter", "--account", "a1"); err != nil {
		t.Fatal(err)
	}
	prompts.mu.Lock()
	defer prompts.mu.Unlock()
	lookup, remove := prompts.deadlines["ListPrompts"], prompts.deadlines["DeletePrompt"]
	if lookup.IsZero() || remove.IsZero() {
		t.Fatalf("deadlines %v, want one for the lookup and one for the delete", prompts.deadlines)
	}
	if gap := remove.Sub(lookup); gap < pause-100*time.Millisecond {
		t.Errorf("the delete deadline lies %v after the lookup deadline, want about the %v the answer took", gap, pause)
	}
}

func TestDeleteQuestionEndsWithTheCommandContext(t *testing.T) {
	e := newCLIEnv(t)
	fixtures := deleteFixtures(t, e)
	stdin, writer := io.Pipe() // a terminal on which nobody answers
	t.Cleanup(func() { _ = writer.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(300*time.Millisecond, cancel) // Ctrl-C while the question waits
	start := time.Now()
	out, errOut, err := e.runDelete(ctx, stdin, "delete", "prompt", "greeter", "--account", "a1")
	if err == nil || !strings.Contains(err.Error(), "nothing was deleted") {
		t.Errorf("err = %v, want one that says nothing was deleted", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the command took %v after the context ended", took)
	}
	if out != "" || !strings.Contains(errOut, "[y/N]") || fixtures[0].count() != 1 {
		t.Errorf("stdout %q stderr %q stored %d, want the question, no result and the prompt kept", out, errOut, fixtures[0].count())
	}
}

func TestDeleteOfAMissingNameIsAnErrorUnlessIgnored(t *testing.T) {
	e := newCLIEnv(t)
	deleteFixtures(t, e)
	for _, kind := range []string{"prompt", "model", "skill", "mcp-server"} {
		out, _, err := e.runDelete(t.Context(), nil, "delete", kind, "nope", "--yes", "--account", "a1")
		if err == nil || !strings.Contains(err.Error(), "not found") || out != "" {
			t.Errorf("delete %s nope: out %q err %v, want a not-found error", kind, out, err)
		}
		out, _, err = e.runDelete(t.Context(), nil, "delete", kind, "nope", "--yes", "--ignore-not-found", "--account", "a1")
		if err != nil || out != kind+"/nope not found; nothing was deleted\n" {
			t.Errorf("delete %s nope --ignore-not-found: out %q err %v", kind, out, err)
		}
	}
	// Exact names only: a substring of a stored name is not that resource.
	if _, _, err := e.runDelete(t.Context(), nil, "delete", "prompt", "greet", "--yes", "--account", "a1"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("a substring: err = %v", err)
	}
}

func TestDeleteOfANameInTwoScopesNeedsTheScope(t *testing.T) {
	for _, kind := range []string{"prompt", "skill"} {
		e := newCLIEnv(t)
		var count func() int
		var left func(scope string) bool
		name := "greeter"
		if kind == "prompt" {
			s := newStorePrompts(t, e)
			s.seed(name, "team", "a")
			s.seed(name, "personal", "b")
			count, left = s.count, func(scope string) bool { return s.greeter(scope) != nil }
		} else {
			s := newStoreSkills(e)
			s.seed(name, "team", "a")
			s.seed(name, "personal", "b")
			count = s.count
			left = func(scope string) bool {
				s.mu.Lock()
				defer s.mu.Unlock()
				for _, k := range s.skills {
					if k.GetScope() == scope {
						return true
					}
				}
				return false
			}
		}
		_, _, err := e.runDelete(t.Context(), nil, "delete", kind, name, "--yes", "--account", "a1")
		if err == nil || !strings.Contains(err.Error(), "--scope") || count() != 2 {
			t.Fatalf("delete %s in two scopes: err = %v, %d stored; want a refusal naming --scope and both kept", kind, err, count())
		}
		out, _, err := e.runDelete(t.Context(), nil, "delete", kind, name, "--scope", "personal", "--yes", "--account", "a1")
		if err != nil || out != kind+"/"+name+" deleted\n" || left("personal") || !left("team") {
			t.Errorf("delete %s --scope personal: out %q err %v; want only the personal one removed", kind, out, err)
		}
	}
}

func TestDeleteScopeIsForPromptsAndSkillsOnly(t *testing.T) {
	e := newCLIEnv(t)
	deleteFixtures(t, e)
	for _, kind := range []string{"model", "mcp-server"} {
		if _, _, err := e.runDelete(t.Context(), nil, "delete", kind, "x", "--scope", "team", "--yes", "--account", "a1"); err == nil || !strings.Contains(err.Error(), "--scope") {
			t.Errorf("delete %s --scope: err = %v", kind, err)
		}
	}
	if _, _, err := e.runDelete(t.Context(), nil, "delete", "prompt", "greeter", "--scope", "everyone", "--yes", "--account", "a1"); err == nil || !strings.Contains(err.Error(), "team or personal") {
		t.Errorf("a bad scope: err = %v", err)
	}
}

func TestDeleteRefusesAnUnknownKindAndAMissingName(t *testing.T) {
	e := newCLIEnv(t)
	if _, _, err := e.runDelete(t.Context(), nil, "delete", "goal", "x", "--yes"); err == nil || !strings.Contains(err.Error(), "mcp-server") || !strings.Contains(err.Error(), "agent") {
		t.Errorf("unknown kind: err = %v, want the kinds delete knows", err)
	}
	if _, _, err := e.runDelete(t.Context(), nil, "delete", "prompt", "--yes"); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Errorf("no name: err = %v, want the usage", err)
	}
}

func TestDeleteNamesTheStoredVersionOnAConflict(t *testing.T) {
	e := newCLIEnv(t)
	prompts := newStorePrompts(t, e)
	prompts.seed("greeter", "team", "Hi")
	prompts.fail = map[string]error{"DeletePrompt": versionConflict("7")}
	_, _, err := e.runDelete(t.Context(), nil, "delete", "prompt", "greeter", "--yes", "--account", "a1")
	if err == nil || !strings.Contains(err.Error(), "stored version 7") || !strings.Contains(err.Error(), "read version 1") || !strings.Contains(err.Error(), "nothing was deleted") {
		t.Errorf("err = %v, want a conflict naming the read and the stored version", err)
	}
	if prompts.count() != 1 {
		t.Error("a conflict removed the prompt")
	}
}

func TestDeleteShowsTheRefusalOfTheServer(t *testing.T) {
	e := newCLIEnv(t)
	models := newStoreModels(t, e)
	models.models = append(models.models, &controlplanev1.Model{Id: "m1", Name: "gpt", Version: 1})
	models.fail = map[string]error{"DeleteModel": status.Error(codes.FailedPrecondition, "an agent release uses this model: archive it instead of deleting it")}
	_, _, err := e.runDelete(t.Context(), nil, "delete", "model", "gpt", "--yes", "--account", "a1")
	if err == nil || !strings.Contains(err.Error(), "FailedPrecondition") || !strings.Contains(err.Error(), "archive it instead") || !strings.Contains(err.Error(), "delete model/gpt") {
		t.Errorf("err = %v, want the refusal of the server", err)
	}
	if models.count() != 1 {
		t.Error("a refused delete removed the model")
	}
}

func TestTheOldDeleteCommandsPointToDelete(t *testing.T) {
	e := newCLIEnv(t)
	fixtures := deleteFixtures(t, e)
	for _, c := range []struct{ group, kind string }{{"prompt", "prompt"}, {"model", "model"}, {"skill", "skill"}, {"mcp-server", "mcp-server"}} {
		for _, args := range [][]string{{c.group, "delete", "a1", "x", "--yes"}, {c.group, "delete", "a1", "x"}} {
			_, _, err := e.runDelete(t.Context(), nil, args...)
			if err == nil || !strings.Contains(err.Error(), `unknown command "delete"`) || !strings.Contains(err.Error(), "robotelos delete "+c.kind+" NAME") {
				t.Errorf("%v: err = %v, want unknown command with a pointer to robotelos delete %s NAME", args, err, c.kind)
			}
		}
	}
	for _, f := range fixtures {
		if f.count() != 1 {
			t.Errorf("an old delete command removed the %s", f.kind)
		}
	}
}

// The integration harness builds the invocation without the binding: without --yes it must refuse, as it has no answer.
func TestTheDeleteInvocationRefusesWithoutYes(t *testing.T) {
	spec, rest, ok := findPlatformCommand([]string{"delete", "prompt", "greeter"})
	if !ok {
		t.Fatal("delete is not a platform command")
	}
	_, err := buildPlatformForTest(spec, rest)
	if err == nil || !strings.Contains(err.Error(), "--yes") || strings.Contains(err.Error(), "terminal") {
		t.Errorf("err = %v, want a refusal that names --yes and does not talk of a terminal", err)
	}
}

// ---- delete agent --------------------------------------------------------------------------------------------

// supportBot is an agent named support-bot that ListAgents of the fake returns besides "support".
func supportBot(e *cliEnv) {
	e.agents.others = []*controlplanev1.Agent{{Id: "bot-1", Name: "support-bot", Scope: "team", Version: 7}}
	e.agents.reset()
}

func TestDeleteAgentWithYesSendsOneDeleteWithTheListedVersion(t *testing.T) {
	e := newCLIEnv(t)
	supportBot(e)
	out, errOut, err := e.runDelete(t.Context(), nil, "delete", "agent", "support-bot", "--account", "a1", "--yes")
	if err != nil {
		t.Fatalf("%v (%s)", err, errOut)
	}
	if out != "agent/support-bot deleted\n" || errOut != "" {
		t.Errorf("stdout %q stderr %q, want agent/support-bot deleted", out, errOut)
	}
	if got := strings.Join(e.agents.snapshot(), ","); got != "ListAgents:a1,DeleteAgent:a1/bot-1" {
		t.Errorf("RPCs %s, want one lookup and exactly one delete", got)
	}
	if d := e.agents.delete; d.ExpectedVersion == nil || *d.ExpectedVersion != 7 || d.GetForce() {
		t.Errorf("the delete = %+v, want the listed version 7 and no force", d)
	}
}

func TestDeleteAgentWithoutYesAndClosedInputSendsNothing(t *testing.T) {
	e := newCLIEnv(t)
	supportBot(e)
	out, _, err := e.runDelete(t.Context(), strings.NewReader(""), "delete", "agent", "support-bot", "--account", "a1")
	if err == nil || !strings.Contains(err.Error(), "nothing was deleted") || !strings.Contains(err.Error(), "--yes") {
		t.Errorf("err = %v, want a refusal that says nothing was deleted and names --yes", err)
	}
	if strings.Contains(strings.Join(e.agents.snapshot(), ","), "DeleteAgent") || out != "" {
		t.Errorf("stdout %q, RPCs %v: a delete without an answer reached the server", out, e.agents.snapshot())
	}
}

func TestDeleteAgentOfAMissingNameSendsNoDelete(t *testing.T) {
	e := newCLIEnv(t)
	supportBot(e)
	out, _, err := e.runDelete(t.Context(), nil, "delete", "agent", "missing-bot", "--yes", "--account", "a1")
	if err == nil || !strings.Contains(err.Error(), "agent") || !strings.Contains(err.Error(), "missing-bot") || !strings.Contains(err.Error(), "not found") || out != "" {
		t.Errorf("out %q err %v, want a not-found error naming the kind and the name", out, err)
	}
	out, _, err = e.runDelete(t.Context(), nil, "delete", "agent", "missing-bot", "--yes", "--ignore-not-found", "--account", "a1")
	if err != nil || out != "agent/missing-bot not found; nothing was deleted\n" {
		t.Errorf("--ignore-not-found: out %q err %v", out, err)
	}
	if got := strings.Join(e.agents.snapshot(), ","); strings.Contains(got, "DeleteAgent") {
		t.Errorf("RPCs %s: a missing name sent a delete", got)
	}
}

func TestDeleteAgentReportsAVersionConflictAndDoesNotRetry(t *testing.T) {
	e := newCLIEnv(t)
	supportBot(e)
	e.agents.deleteErr = versionConflict("8")
	_, _, err := e.runDelete(t.Context(), nil, "delete", "agent", "support-bot", "--yes", "--account", "a1")
	if err == nil || !strings.Contains(err.Error(), "nothing was deleted") || !strings.Contains(err.Error(), "read version 7") || !strings.Contains(err.Error(), "stored version 8") {
		t.Errorf("err = %v, want a conflict that says nothing was deleted", err)
	}
	if got := strings.Join(e.agents.snapshot(), ","); got != "ListAgents:a1,DeleteAgent:a1/bot-1" {
		t.Errorf("RPCs %s, want exactly one delete and no retry", got)
	}
}

func TestDeleteAgentShowsTheRefusalOfTheServer(t *testing.T) {
	e := newCLIEnv(t)
	supportBot(e)
	e.agents.deleteErr = status.Error(codes.FailedPrecondition, "a rollout, a deployment or a promotion of this agent, or a sub-agent link of another agent, still uses one of its releases: remove it first")
	_, _, err := e.runDelete(t.Context(), nil, "delete", "agent", "support-bot", "--yes", "--account", "a1")
	if err == nil || !strings.Contains(err.Error(), "FailedPrecondition") || !strings.Contains(err.Error(), "a rollout") || !strings.Contains(err.Error(), "delete agent/support-bot") {
		t.Errorf("err = %v, want the refusal of the server with its reason", err)
	}
}

// Names are never id-shaped: the id of the agent "support" is a name that no agent has.
func TestDeleteAgentTakesAUUIDAsAName(t *testing.T) {
	e := newCLIEnv(t)
	supportBot(e)
	_, _, err := e.runDelete(t.Context(), nil, "delete", "agent", agentID, "--yes", "--account", "a1")
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("err = %v, want not found for an id given as the name", err)
	}
	if got := strings.Join(e.agents.snapshot(), ","); got != "ListAgents:a1" {
		t.Errorf("RPCs %s, want only the lookup by name", got)
	}
}

func TestTheOldAgentDeletePointsToDeleteAgent(t *testing.T) {
	e := newCLIEnv(t)
	supportBot(e)
	for _, args := range [][]string{{"agent", "delete", "a1", "support-bot", "--yes"}, {"agent", "delete", "a1", "support-bot"}, {"agent", "delete", "a1", "support-bot", "--force", "--yes"}} {
		_, _, err := e.runDelete(t.Context(), nil, args...)
		if err == nil || !strings.Contains(err.Error(), `unknown command "delete"`) || !strings.Contains(err.Error(), "robotelos delete agent NAME") {
			t.Errorf("%v: err = %v, want unknown command with a pointer to robotelos delete agent NAME", args, err)
		}
	}
	if got := e.agents.snapshot(); len(got) != 0 {
		t.Errorf("the old command reached the server: %v", got)
	}
}
