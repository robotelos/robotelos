// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/protoadapt"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// storePrompts is a Prompts server that keeps prompts the way the real one decides about versions: an equal spec
// stores nothing, a change of description, type, features or scope alone moves updated_at but not the version, and
// any other change is a new version.
type storePrompts struct {
	controlplanev1.UnimplementedPromptsServer
	mu       sync.Mutex
	prompts  []*controlplanev1.Prompt
	clock    time.Time
	pageSize int // rows per page, 0 is all
	warnings []*controlplanev1.ContractProblem
	calls    []string
	updates  []*controlplanev1.UpdatePromptRequest
	creates  []*controlplanev1.CreatePromptRequest
	// accounts is the account id of every call, in order; fail makes the named RPC answer with an error.
	accounts  []string
	fail      map[string]error
	deadlines map[string]time.Time // the deadline of the context of the named RPC
	// beforeUpdate runs when an update arrives, to let someone else change the prompt first.
	beforeUpdate func(s *storePrompts)
}

func newStorePrompts(t *testing.T, e *cliEnv) *storePrompts {
	t.Helper()
	s := &storePrompts{clock: time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)}
	e.prompts.hook = s
	return s
}

func (s *storePrompts) tick() *timestamppb.Timestamp {
	s.clock = s.clock.Add(time.Minute)
	return timestamppb.New(s.clock)
}

// seed stores a prompt as if written earlier.
func (s *storePrompts) seed(name, scope, content string) *controlplanev1.Prompt {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := &controlplanev1.Prompt{
		Id: fmt.Sprintf("p%d", len(s.prompts)+1), Name: name, Scope: scope, Content: content, PromptType: "completion",
		OutputMode: "text", OutputStrict: true, Version: 1, VersionCount: 1, UpdatedAt: s.tick(),
	}
	s.prompts = append(s.prompts, p)
	return p
}

func (s *storePrompts) greeter(scope string) *controlplanev1.Prompt {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.prompts {
		if p.GetName() == "greeter" && p.GetScope() == scope {
			return proto.Clone(p).(*controlplanev1.Prompt)
		}
	}
	return nil
}

func (s *storePrompts) callLog() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

// noteDeadline keeps the deadline of the call as the server saw it; the caller holds s.mu.
func (s *storePrompts) noteDeadline(ctx context.Context, rpc string) {
	if d, ok := ctx.Deadline(); ok {
		if s.deadlines == nil {
			s.deadlines = map[string]time.Time{}
		}
		s.deadlines[rpc] = d
	}
}

func (s *storePrompts) ListPrompts(ctx context.Context, r *controlplanev1.ListPromptsRequest) (*controlplanev1.ListPromptsResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.noteDeadline(ctx, "ListPrompts")
	s.calls = append(s.calls, fmt.Sprintf("ListPrompts:%s/%s/%s", r.GetQuery(), r.GetScope(), r.GetPageToken()))
	s.accounts = append(s.accounts, r.GetAccountId())
	if err := s.fail["ListPrompts"]; err != nil {
		return nil, err
	}
	var rows []*controlplanev1.Prompt
	for _, p := range s.prompts {
		if strings.Contains(strings.ToLower(p.GetName()), strings.ToLower(r.GetQuery())) && (r.GetScope() == "" || r.GetScope() == p.GetScope()) {
			rows = append(rows, proto.Clone(p).(*controlplanev1.Prompt))
		}
	}
	start := 0
	if r.GetPageToken() != "" {
		start, _ = strconv.Atoi(r.GetPageToken())
	}
	end, next := len(rows), ""
	if s.pageSize > 0 && start+s.pageSize < len(rows) {
		end, next = start+s.pageSize, strconv.Itoa(start+s.pageSize)
	}
	return &controlplanev1.ListPromptsResponse{Prompts: rows[start:end], NextPageToken: next, TotalSize: int32(len(rows))}, nil
}

func (s *storePrompts) GetPrompt(_ context.Context, r *controlplanev1.GetPromptRequest) (*controlplanev1.Prompt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "GetPrompt:"+r.GetPromptId())
	s.accounts = append(s.accounts, r.GetAccountId())
	if err := s.fail["GetPrompt"]; err != nil {
		return nil, err
	}
	for _, p := range s.prompts {
		if p.GetId() == r.GetPromptId() {
			return proto.Clone(p).(*controlplanev1.Prompt), nil
		}
	}
	return nil, status.Error(codes.NotFound, "no such prompt")
}

func promptFromSpec(id string, spec *controlplanev1.PromptSpec) *controlplanev1.Prompt {
	return &controlplanev1.Prompt{
		Id: id, Name: spec.GetName(), Description: spec.GetDescription(), PromptType: spec.GetPromptType(), Scope: spec.GetScope(),
		Content: spec.GetContent(), Args: spec.GetArgs(), Messages: spec.GetMessages(), Features: spec.GetFeatures(),
		OutputMode: spec.GetOutputMode(), OutputSchema: spec.GetOutputSchema(), OutputEnumValues: spec.GetOutputEnumValues(),
		OutputExamples: spec.GetOutputExamples(), OutputStrict: spec.GetOutputStrict(),
	}
}

func (s *storePrompts) CreatePrompt(_ context.Context, r *controlplanev1.CreatePromptRequest) (*controlplanev1.SavedPrompt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "CreatePrompt:"+r.GetSpec().GetName())
	s.accounts = append(s.accounts, r.GetAccountId())
	if err := s.fail["CreatePrompt"]; err != nil {
		return nil, err
	}
	s.creates = append(s.creates, proto.Clone(r).(*controlplanev1.CreatePromptRequest))
	p := promptFromSpec(fmt.Sprintf("p%d", len(s.prompts)+1), r.GetSpec())
	if p.GetScope() == "" {
		p.Scope = "team"
	}
	p.Version, p.VersionCount, p.UpdatedAt = 1, 1, s.tick()
	p.VersionId = "pv-" + p.Id
	s.prompts = append(s.prompts, p)
	return &controlplanev1.SavedPrompt{Prompt: proto.Clone(p).(*controlplanev1.Prompt), Warnings: s.warnings}, nil
}

func (s *storePrompts) UpdatePrompt(_ context.Context, r *controlplanev1.UpdatePromptRequest) (*controlplanev1.SavedPrompt, error) {
	if s.beforeUpdate != nil {
		s.beforeUpdate(s)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "UpdatePrompt:"+r.GetPromptId())
	s.accounts = append(s.accounts, r.GetAccountId())
	if err := s.fail["UpdatePrompt"]; err != nil {
		return nil, err
	}
	s.updates = append(s.updates, proto.Clone(r).(*controlplanev1.UpdatePromptRequest))
	for i, p := range s.prompts {
		if p.GetId() != r.GetPromptId() {
			continue
		}
		if !r.GetForce() && r.GetExpectedVersion() != p.GetVersion() {
			st := status.New(codes.Aborted, fmt.Sprintf("conflict: the prompt is at version %d, not %d: reload it and apply again", p.GetVersion(), r.GetExpectedVersion()))
			with, err := st.WithDetails(protoadapt.MessageV1Of(&errdetails.ErrorInfo{
				Reason: "VERSION_CONFLICT", Domain: "robotelos.controlplane.v1",
				Metadata: map[string]string{"current_version": strconv.Itoa(int(p.GetVersion())), "attempted_version": strconv.Itoa(int(r.GetExpectedVersion()))},
			}))
			if err != nil {
				return nil, fmt.Errorf("attach the conflict details: %w", err)
			}
			return nil, with.Err()
		}
		next := promptFromSpec(p.GetId(), r.GetSpec())
		next.VersionId = p.GetVersionId()
		if next.GetPromptType() == "" {
			next.PromptType = p.GetPromptType()
		}
		if next.GetScope() == "" {
			next.Scope = p.GetScope()
		}
		next.Version, next.VersionCount, next.UpdatedAt = p.GetVersion(), p.GetVersionCount(), p.GetUpdatedAt()
		sameVersionPart := proto.Equal(versionPart(next), versionPart(p))
		samePrompt := proto.Equal(next, p)
		switch {
		case samePrompt:
		case sameVersionPart:
			next.UpdatedAt = s.tick()
			s.prompts[i] = next
		default:
			next.Version, next.VersionCount, next.UpdatedAt = p.GetVersion()+1, p.GetVersionCount()+1, s.tick()
			s.prompts[i] = next
		}
		return &controlplanev1.SavedPrompt{Prompt: proto.Clone(s.prompts[i]).(*controlplanev1.Prompt), Warnings: s.warnings}, nil
	}
	return nil, status.Error(codes.NotFound, "no such prompt")
}

// versionPart is what a new version stores: everything but description, type, features and scope.
func versionPart(p *controlplanev1.Prompt) *controlplanev1.Prompt {
	return &controlplanev1.Prompt{
		Name: p.GetName(), Content: p.GetContent(), Args: p.GetArgs(), Messages: p.GetMessages(), OutputMode: p.GetOutputMode(),
		OutputSchema: p.GetOutputSchema(), OutputEnumValues: p.GetOutputEnumValues(), OutputExamples: p.GetOutputExamples(), OutputStrict: p.GetOutputStrict(),
	}
}

const promptFile = `apiVersion: robotelos.io/v1
kind: Prompt
metadata:
  name: greeter
spec:
  description: says hi
  type: chat
  content: Hi {{who}}
  args:
    - name: who
      required: true
`

func applyPrompt(t *testing.T, e *cliEnv, content string, extra ...string) (string, error) {
	t.Helper()
	args := append([]string{"apply", "-f", writeFile(t, "prompt.yaml", content), "--account", "a1"}, extra...)
	out, _, err := e.run(args...)
	return out, err
}

func TestApplyCreatesAPromptFromAFile(t *testing.T) {
	e := newCLIEnv(t)
	store := newStorePrompts(t, e)
	out, err := applyPrompt(t, e, promptFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "prompt/greeter created version 1" {
		t.Errorf("output = %q", out)
	}
	if len(store.creates) != 1 || len(store.updates) != 0 {
		t.Fatalf("creates=%d updates=%d", len(store.creates), len(store.updates))
	}
	spec := store.creates[0].GetSpec()
	if store.creates[0].GetAccountId() != "a1" || spec.GetName() != "greeter" || spec.GetScope() != "team" || spec.GetPromptType() != "chat" ||
		spec.GetDescription() != "says hi" || spec.GetContent() != "Hi {{who}}" || spec.GetOutputMode() != "text" || !spec.GetOutputStrict() {
		t.Errorf("spec sent = %v", spec)
	}
	if len(spec.GetArgs()) != 1 || spec.GetArgs()[0].AsMap()["name"] != "who" || !isTrue(spec.GetArgs()[0].AsMap()["required"]) {
		t.Errorf("args sent = %v", spec.GetArgs())
	}
	if got := store.callLog(); got[0] != "ListPrompts:greeter//" {
		t.Errorf("first call = %v, want a list by the name over both scopes", got)
	}
}

func TestApplyingTheSamePromptAgainChangesNothing(t *testing.T) {
	e := newCLIEnv(t)
	store := newStorePrompts(t, e)
	if _, err := applyPrompt(t, e, promptFile); err != nil {
		t.Fatal(err)
	}
	before := store.greeter("team")
	out, err := applyPrompt(t, e, promptFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "prompt/greeter unchanged version 1" {
		t.Errorf("output = %q", out)
	}
	if after := store.greeter("team"); !proto.Equal(before, after) {
		t.Errorf("the prompt moved: %v -> %v", before, after)
	}
	if len(store.updates) != 1 || store.updates[0].ExpectedVersion == nil || *store.updates[0].ExpectedVersion != 1 || store.updates[0].GetForce() {
		t.Errorf("the second apply sent %v, want one update on version 1 without force", store.updates)
	}
}

func TestApplyUpdatesAPromptOnTheVersionItRead(t *testing.T) {
	e := newCLIEnv(t)
	store := newStorePrompts(t, e)
	seeded := store.seed("greeter", "team", "old text")
	out, err := applyPrompt(t, e, promptFile)
	if err != nil {
		t.Fatal(err)
	}
	want := "prompt/greeter changed: was version 1 (updated_at " + formatTime(seeded.GetUpdatedAt()) + "), now version 2"
	if strings.TrimSpace(out) != want {
		t.Errorf("output = %q, want %q", out, want)
	}
	if len(store.updates) != 1 || store.updates[0].GetPromptId() != seeded.GetId() || *store.updates[0].ExpectedVersion != 1 || store.updates[0].GetSpec().GetScope() != "team" {
		t.Errorf("update sent = %v", store.updates)
	}
	if strings.Contains(out, "Hi {{who}}") {
		t.Errorf("the output shows prompt content: %q", out)
	}

	// Someone else moves the prompt between the read and the write: refused, nothing stored, the stored version named.
	store.beforeUpdate = func(s *storePrompts) {
		s.beforeUpdate = nil
		s.mu.Lock()
		s.prompts[0].Version, s.prompts[0].Content = 5, "someone else"
		s.mu.Unlock()
	}
	_, err = applyPrompt(t, e, strings.Replace(promptFile, "Hi {{who}}", "Hello {{who}}", 1))
	if err == nil || !strings.Contains(err.Error(), "version 5") || !strings.Contains(err.Error(), "version 2") {
		t.Fatalf("err = %v, want a conflict that names the stored version 5 and the read version 2", err)
	}
	if got := store.greeter("team"); got.GetContent() != "someone else" || got.GetVersion() != 5 {
		t.Errorf("the refused write changed the prompt: %v", got)
	}
}

func TestApplyPromptRefusesAGenerationThatIsNotTheStoredVersion(t *testing.T) {
	e := newCLIEnv(t)
	store := newStorePrompts(t, e)
	store.seed("greeter", "team", "old text")
	_, err := applyPrompt(t, e, strings.Replace(promptFile, "  name: greeter\n", "  name: greeter\n  generation: 3\n", 1))
	if err == nil || !strings.Contains(err.Error(), "3") || !strings.Contains(err.Error(), "version 1") {
		t.Fatalf("err = %v, want a refusal that names generation 3 and version 1", err)
	}
	if len(store.updates)+len(store.creates) != 0 {
		t.Errorf("a write was sent: %v %v", store.updates, store.creates)
	}
	// The matching generation is applied.
	if out, err := applyPrompt(t, e, strings.Replace(promptFile, "  name: greeter\n", "  name: greeter\n  generation: 1\n", 1)); err != nil || !strings.Contains(out, "changed: was version 1") {
		t.Errorf("out = %q, err = %v", out, err)
	}
	// A generation beyond int32 is refused before any request.
	e2 := newCLIEnv(t)
	s2 := newStorePrompts(t, e2)
	_, err = applyPrompt(t, e2, strings.Replace(promptFile, "  name: greeter\n", "  name: greeter\n  generation: 4294967297\n", 1))
	if err == nil || !strings.Contains(err.Error(), "generation") {
		t.Errorf("err = %v, want a refusal of a generation beyond int32", err)
	}
	if len(s2.callLog()) != 0 {
		t.Errorf("calls = %v, want none", s2.callLog())
	}
}

func TestApplyPromptRefusesAGenerationWhenNoPromptExists(t *testing.T) {
	e := newCLIEnv(t)
	store := newStorePrompts(t, e)
	_, err := applyPrompt(t, e, strings.Replace(promptFile, "  name: greeter\n", "  name: greeter\n  generation: 1\n", 1))
	if err == nil || !strings.Contains(err.Error(), "generation") || !strings.Contains(err.Error(), "greeter") {
		t.Fatalf("err = %v, want a refusal of the generation of a prompt that does not exist", err)
	}
	if len(store.creates)+len(store.updates) != 0 {
		t.Errorf("a write was sent")
	}
}

func TestApplyPromptRefusesAnAmbiguousNameAcrossScopes(t *testing.T) {
	e := newCLIEnv(t)
	store := newStorePrompts(t, e)
	store.seed("greeter", "team", "a")
	store.seed("greeter", "personal", "b")
	store.seed("greeter-two", "team", "c") // a longer name that merely contains the name is not a match
	_, err := applyPrompt(t, e, promptFile)
	if err == nil || !strings.Contains(err.Error(), "team") || !strings.Contains(err.Error(), "personal") || !strings.Contains(err.Error(), "metadata.scope") {
		t.Fatalf("err = %v, want both scopes named and metadata.scope suggested", err)
	}
	if len(store.creates)+len(store.updates) != 0 {
		t.Errorf("a write was sent")
	}
	// With the scope named the one prompt is updated.
	if out, err := applyPrompt(t, e, strings.Replace(promptFile, "  name: greeter\n", "  name: greeter\n  scope: personal\n", 1)); err != nil || !strings.Contains(out, "changed: was version 1") {
		t.Fatalf("out = %q, err = %v", out, err)
	}
	if got := store.greeter("personal"); got.GetVersion() != 2 {
		t.Errorf("personal prompt = %v", got)
	}
	if got := store.greeter("team"); got.GetVersion() != 1 || got.GetContent() != "a" {
		t.Errorf("team prompt changed: %v", got)
	}
}

func TestApplyPromptWithAnotherScopeCreatesASeparatePrompt(t *testing.T) {
	e := newCLIEnv(t)
	store := newStorePrompts(t, e)
	team := store.seed("greeter", "team", "team text")
	out, err := applyPrompt(t, e, strings.Replace(promptFile, "  name: greeter\n", "  name: greeter\n  scope: personal\n", 1))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "prompt/greeter created version 1" {
		t.Errorf("output = %q", out)
	}
	if len(store.updates) != 0 || len(store.creates) != 1 || store.creates[0].GetSpec().GetScope() != "personal" {
		t.Errorf("creates=%v updates=%v", store.creates, store.updates)
	}
	if got := store.greeter("team"); !proto.Equal(got, team) {
		t.Errorf("the team prompt was touched: %v", got)
	}
	if got := store.callLog()[0]; got != "ListPrompts:greeter/personal/" {
		t.Errorf("first call = %q, want the list filtered to the scope", got)
	}
}

func TestApplyPromptRefusesAnUnknownKey(t *testing.T) {
	for name, content := range map[string]string{
		"spec key":     strings.Replace(promptFile, "  type: chat\n", "  type: chat\n  contnet: x\n", 1),
		"metadata key": strings.Replace(promptFile, "  name: greeter\n", "  name: greeter\n  owner: me\n", 1),
		"snake case":   strings.Replace(promptFile, "  type: chat\n", "  type: chat\n  output_mode: text\n", 1),
	} {
		t.Run(name, func(t *testing.T) {
			e := newCLIEnv(t)
			store := newStorePrompts(t, e)
			_, err := applyPrompt(t, e, content)
			if err == nil || !strings.Contains(err.Error(), "not found in type") {
				t.Fatalf("err = %v, want a refusal that names the unknown key", err)
			}
			for _, key := range []string{"contnet", "owner", "output_mode"} {
				if strings.Contains(content, key) && !strings.Contains(err.Error(), key) {
					t.Errorf("err = %v does not name %q", err, key)
				}
			}
			if len(store.callLog()) != 0 {
				t.Errorf("a refused file reached the API: %v", store.callLog())
			}
		})
	}
	// A name is required.
	e := newCLIEnv(t)
	if _, err := applyPrompt(t, e, "apiVersion: robotelos.io/v1\nkind: Prompt\nspec:\n  content: x\n"); err == nil || !strings.Contains(err.Error(), "metadata.name is required") {
		t.Errorf("err = %v", err)
	}
	if _, err := applyPrompt(t, e, strings.Replace(promptFile, "  name: greeter\n", "  name: greeter\n  scope: everyone\n", 1)); err == nil || !strings.Contains(err.Error(), "metadata.scope") {
		t.Errorf("err = %v, want a refusal of the scope", err)
	}
}

func TestApplyRefusesScopeInAnEnvironmentFile(t *testing.T) {
	for kind, body := range map[string]string{
		"Environment":  "kind: Environment\nmetadata:\n  name: stg\n  scope: team\nspec:\n  enabled: true\n",
		"AgentRelease": "kind: AgentRelease\nmetadata:\n  agent: support\n  scope: team\n",
		"AgentRollout": "kind: AgentRollout\nmetadata:\n  agent: support\n  environment: dev\n  scope: team\nspec:\n  version: 1\n",
	} {
		t.Run(kind, func(t *testing.T) {
			e := newCLIEnv(t)
			_, err := applyPrompt(t, e, "apiVersion: robotelos.io/v1\n"+body)
			if err == nil || !strings.Contains(err.Error(), "scope") {
				t.Fatalf("err = %v, want a refusal of scope", err)
			}
		})
	}
}

func TestApplyPromptPrintsContractWarnings(t *testing.T) {
	e := newCLIEnv(t)
	store := newStorePrompts(t, e)
	store.warnings = []*controlplanev1.ContractProblem{{Pointer: "/properties/a", Message: "checks nothing"}, {Message: "root problem"}}
	out, err := applyPrompt(t, e, promptFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"prompt/greeter created version 1", "warning: /properties/a: checks nothing", "warning: (root): root problem"} {
		if !strings.Contains(out, want) {
			t.Errorf("output = %q, missing %q", out, want)
		}
	}
}

func TestApplyPromptJSONOutput(t *testing.T) {
	e := newCLIEnv(t)
	newStorePrompts(t, e)
	out, err := applyPrompt(t, e, promptFile, "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var items []struct {
		Prompt struct {
			Name    string `json:"name"`
			Scope   string `json:"scope"`
			Version int    `json:"version"`
		} `json:"prompt"`
	}
	if err := json.Unmarshal([]byte(out), &items); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out)
	}
	if len(items) != 1 || items[0].Prompt.Name != "greeter" || items[0].Prompt.Scope != "team" || items[0].Prompt.Version != 1 {
		t.Errorf("items = %+v", items)
	}
	if strings.Contains(out, "created version") {
		t.Errorf("JSON output has the text line: %s", out)
	}
}

func TestApplyPromptReadsAllPagesOfTheList(t *testing.T) {
	e := newCLIEnv(t)
	store := newStorePrompts(t, e)
	store.pageSize = 1
	store.seed("greeter-a", "team", "a")
	store.seed("greeter-b", "team", "b")
	target := store.seed("greeter", "team", "old")
	if _, err := applyPrompt(t, e, promptFile); err != nil {
		t.Fatal(err)
	}
	if len(store.creates) != 0 || len(store.updates) != 1 || store.updates[0].GetPromptId() != target.GetId() {
		t.Errorf("creates=%v updates=%v, want the prompt found on the last page updated", store.creates, store.updates)
	}
	pages := 0
	for _, c := range store.callLog() {
		if strings.HasPrefix(c, "ListPrompts:") {
			pages++
		}
	}
	if pages != 3 {
		t.Errorf("list calls = %d, want 3 pages", pages)
	}
}

func TestApplyPromptDescriptionOnlyChangeReportsChangedAtTheSameVersion(t *testing.T) {
	e := newCLIEnv(t)
	store := newStorePrompts(t, e)
	if _, err := applyPrompt(t, e, promptFile); err != nil {
		t.Fatal(err)
	}
	before := store.greeter("team")
	out, err := applyPrompt(t, e, strings.Replace(promptFile, "says hi", "says hello", 1))
	if err != nil {
		t.Fatal(err)
	}
	after := store.greeter("team")
	want := "prompt/greeter changed: was version 1 (updated_at " + formatTime(before.GetUpdatedAt()) + "), now version 1"
	if strings.TrimSpace(out) != want {
		t.Errorf("output = %q, want %q", out, want)
	}
	if after.GetVersion() != 1 || after.GetDescription() != "says hello" || proto.Equal(before.GetUpdatedAt(), after.GetUpdatedAt()) {
		t.Errorf("after = %v", after)
	}
	if strings.Contains(out, "new version") || strings.Contains(out, "version 2") {
		t.Errorf("output claims a new version: %q", out)
	}
}

func TestApplyPromptRefusesAContractThatNeedsASchema(t *testing.T) {
	e := newCLIEnv(t)
	store := newStorePrompts(t, e)
	_, err := applyPrompt(t, e, strings.Replace(promptFile, "  type: chat\n", "  type: chat\n  outputMode: object\n", 1))
	if err == nil || !strings.Contains(err.Error(), "output_schema") {
		t.Fatalf("err = %v, want a refusal that asks for an output schema", err)
	}
	if len(store.callLog()) != 0 {
		t.Errorf("calls = %v, want none", store.callLog())
	}
	// A schema, examples, enum values, features and strictness are carried to the API.
	file := strings.Replace(promptFile, "  type: chat\n", `  type: chat
  outputMode: object
  outputSchema:
    type: object
    properties:
      a: {type: string}
  outputExamples:
    - {a: x}
  outputStrict: false
  features:
    beta: true
  messages:
    - {role: system, content: be brief}
`, 1)
	if _, err := applyPrompt(t, e, file); err != nil {
		t.Fatal(err)
	}
	spec := store.creates[0].GetSpec()
	if spec.GetOutputMode() != "object" || spec.GetOutputStrict() || spec.GetOutputSchema().AsMap()["type"] != "object" ||
		len(spec.GetOutputExamples().GetValues()) != 1 || !isTrue(spec.GetFeatures().AsMap()["beta"]) || len(spec.GetMessages().GetValues()) != 1 {
		t.Errorf("spec sent = %v", spec)
	}
}

func TestApplyPromptKeepsTheStoredTypeWhenTheFileHasNone(t *testing.T) {
	e := newCLIEnv(t)
	store := newStorePrompts(t, e)
	store.seed("greeter", "team", "old text") // stored as a completion prompt
	file := strings.Replace(promptFile, "  type: chat\n", "", 1)
	if _, err := applyPrompt(t, e, file); err != nil {
		t.Fatal(err)
	}
	if len(store.updates) != 1 || store.updates[0].GetSpec().GetPromptType() != "" {
		t.Errorf("update sent = %v, want the type left empty so the server keeps the stored one", store.updates)
	}
	if got := store.greeter("team"); got.GetPromptType() != "completion" || got.GetContent() != "Hi {{who}}" {
		t.Errorf("stored = %v, want the type kept and the content replaced", got)
	}
}

func TestApplyPromptSendsTheAccountOnEveryCall(t *testing.T) {
	e := newCLIEnv(t)
	store := newStorePrompts(t, e)
	if _, err := applyPrompt(t, e, promptFile); err != nil { // list, create
		t.Fatal(err)
	}
	if _, err := applyPrompt(t, e, promptFile+"  outputMode: text\n"); err != nil { // list, get, update
		t.Fatal(err)
	}
	if len(store.accounts) != 5 {
		t.Fatalf("calls = %v, want List, Create, List, Get, Update", store.callLog())
	}
	for i, a := range store.accounts {
		if a != "a1" {
			t.Errorf("call %d (%s) carried account %q, want a1", i, store.callLog()[i], a)
		}
	}
}

func TestApplyPromptErrorsKeepTheirContextAndCause(t *testing.T) {
	aborted := status.Error(codes.Aborted, "retry the transaction")
	for _, c := range []struct {
		name  string
		seed  bool
		rpc   string
		err   error
		code  codes.Code
		wants []string
	}{
		{"list fails", false, "ListPrompts", status.Error(codes.Unavailable, "down"), codes.Unavailable, []string{`look up prompt "greeter"`, "down"}},
		{"get fails", true, "GetPrompt", status.Error(codes.NotFound, "gone"), codes.NotFound, []string{`read prompt "greeter"`, "gone"}},
		{"create fails", false, "CreatePrompt", status.Error(codes.InvalidArgument, "bad spec"), codes.InvalidArgument, []string{`create prompt "greeter"`, "bad spec"}},
		{"update is denied", true, "UpdatePrompt", status.Error(codes.PermissionDenied, "no manage permission"), codes.PermissionDenied, []string{`update prompt "greeter"`, "no manage permission"}},
		{"aborted without details", true, "UpdatePrompt", aborted, codes.Aborted, []string{`update prompt "greeter"`, "retry the transaction"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newCLIEnv(t)
			store := newStorePrompts(t, e)
			if c.seed {
				store.seed("greeter", "team", "old text")
			}
			store.fail = map[string]error{c.rpc: c.err}
			_, err := applyPrompt(t, e, promptFile)
			if err == nil {
				t.Fatal("err = nil")
			}
			for _, w := range c.wants {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("err = %q, missing %q", err, w)
				}
			}
			if strings.Contains(err.Error(), "changed while it was applied") {
				t.Errorf("err = %q claims a conflict the server did not report", err)
			}
			if !strings.Contains(err.Error(), "code = "+c.code.String()) {
				t.Errorf("err = %q, want the server status %v to stay in the message", err, c.code)
			}
		})
	}
}
