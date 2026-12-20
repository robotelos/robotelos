// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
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

// storeSkills is a Skills server that keeps skills the way the real one decides about versions: a spec that states
// what is stored stores nothing, a change of the name, description or scope alone moves updated_at but not the version,
// and any other change is a new version. An omitted modality and omitted channels take the defaults of the server.
type storeSkills struct {
	controlplanev1.UnimplementedSkillsServer
	mu       sync.Mutex
	skills   []*controlplanev1.Skill
	clock    time.Time
	pageSize int // rows per page, 0 is all
	calls    []string
	updates  []*controlplanev1.UpdateSkillRequest
	creates  []*controlplanev1.CreateSkillRequest
	// accounts is the account id of every call; fail makes the named RPC answer with an error.
	accounts []string
	fail     map[string]error
	// beforeUpdate runs when an update arrives, to let someone else change the skill first.
	beforeUpdate func(s *storeSkills)
}

func newStoreSkills(e *cliEnv) *storeSkills {
	s := &storeSkills{clock: time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)}
	e.skills.hook = s
	return s
}

func (s *storeSkills) tick() *timestamppb.Timestamp {
	s.clock = s.clock.Add(time.Minute)
	return timestamppb.New(s.clock)
}

// seed stores a skill as if written earlier.
func (s *storeSkills) seed(name, scope, instructions string, toolIDs ...string) *controlplanev1.Skill {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk := &controlplanev1.Skill{
		Id: fmt.Sprintf("sk%d", len(s.skills)+1), Name: name, Scope: scope, Instructions: instructions, Modality: "text", Channels: []string{"web"},
		Version: 1, VersionCount: 1, UpdatedAt: s.tick(), ToolIds: toolIDs,
	}
	s.skills = append(s.skills, sk)
	return sk
}

func (s *storeSkills) named(name, scope string) *controlplanev1.Skill {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sk := range s.skills {
		if sk.GetName() == name && sk.GetScope() == scope {
			return proto.Clone(sk).(*controlplanev1.Skill)
		}
	}
	return nil
}

func (s *storeSkills) callLog() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

func (s *storeSkills) writes() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.creates) + len(s.updates)
}

// skillLike matches the way the real list does: a substring, ignoring case, where _ stands for any one character.
func skillLike(name, query string) bool {
	name, query = strings.ToLower(name), strings.ToLower(query)
	for start := 0; start+len(query) <= len(name); start++ {
		ok := true
		for i := range len(query) {
			if query[i] != '_' && query[i] != name[start+i] {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func (s *storeSkills) ListSkills(_ context.Context, r *controlplanev1.ListSkillsRequest) (*controlplanev1.ListSkillsResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, fmt.Sprintf("ListSkills:%s/%s/%s", r.GetQuery(), r.GetScope(), r.GetPageToken()))
	s.accounts = append(s.accounts, r.GetAccountId())
	if err := s.fail["ListSkills"]; err != nil {
		return nil, err
	}
	var rows []*controlplanev1.Skill
	for _, sk := range s.skills {
		if skillLike(sk.GetName(), r.GetQuery()) && (r.GetScope() == "" || r.GetScope() == sk.GetScope()) {
			rows = append(rows, proto.Clone(sk).(*controlplanev1.Skill))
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
	return &controlplanev1.ListSkillsResponse{Skills: rows[start:end], NextPageToken: next, TotalSize: int32(len(rows))}, nil
}

func (s *storeSkills) GetSkill(_ context.Context, r *controlplanev1.GetSkillRequest) (*controlplanev1.Skill, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "GetSkill:"+r.GetSkillId())
	s.accounts = append(s.accounts, r.GetAccountId())
	if err := s.fail["GetSkill"]; err != nil {
		return nil, err
	}
	for _, sk := range s.skills {
		if sk.GetId() == r.GetSkillId() {
			return proto.Clone(sk).(*controlplanev1.Skill), nil
		}
	}
	return nil, status.Error(codes.NotFound, "no such skill")
}

func skillFromSpec(id string, spec *controlplanev1.SkillSpec) *controlplanev1.Skill {
	sk := &controlplanev1.Skill{
		Id: id, Name: spec.GetName(), Description: spec.GetDescription(), Scope: spec.GetScope(), Instructions: spec.GetInstructions(),
		Modality: spec.GetModality(), Channels: spec.GetChannels(), Examples: spec.GetExamples(), Features: spec.GetFeatures(), ToolIds: spec.GetToolIds(),
	}
	if sk.Modality == "" {
		sk.Modality = "text"
	}
	if len(sk.Channels) == 0 {
		sk.Channels = []string{"web"}
	}
	return sk
}

func (s *storeSkills) CreateSkill(_ context.Context, r *controlplanev1.CreateSkillRequest) (*controlplanev1.Skill, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "CreateSkill:"+r.GetSpec().GetName())
	s.accounts = append(s.accounts, r.GetAccountId())
	if err := s.fail["CreateSkill"]; err != nil {
		return nil, err
	}
	s.creates = append(s.creates, proto.Clone(r).(*controlplanev1.CreateSkillRequest))
	sk := skillFromSpec(fmt.Sprintf("sk%d", len(s.skills)+1), r.GetSpec())
	if sk.GetScope() == "" {
		sk.Scope = "team"
	}
	sk.Version, sk.VersionCount, sk.UpdatedAt = 1, 1, s.tick()
	s.skills = append(s.skills, sk)
	return proto.Clone(sk).(*controlplanev1.Skill), nil
}

func (s *storeSkills) UpdateSkill(_ context.Context, r *controlplanev1.UpdateSkillRequest) (*controlplanev1.Skill, error) {
	if s.beforeUpdate != nil {
		s.beforeUpdate(s)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "UpdateSkill:"+r.GetSkillId())
	s.accounts = append(s.accounts, r.GetAccountId())
	if err := s.fail["UpdateSkill"]; err != nil {
		return nil, err
	}
	s.updates = append(s.updates, proto.Clone(r).(*controlplanev1.UpdateSkillRequest))
	for i, sk := range s.skills {
		if sk.GetId() != r.GetSkillId() {
			continue
		}
		if !r.GetForce() && r.GetExpectedVersion() != sk.GetVersion() {
			st := status.New(codes.Aborted, fmt.Sprintf("conflict: the skill is at version %d, not %d: reload it and apply again", sk.GetVersion(), r.GetExpectedVersion()))
			with, err := st.WithDetails(protoadapt.MessageV1Of(&errdetails.ErrorInfo{
				Reason: "VERSION_CONFLICT", Domain: "robotelos.controlplane.v1",
				Metadata: map[string]string{"current_version": strconv.Itoa(int(sk.GetVersion())), "attempted_version": strconv.Itoa(int(r.GetExpectedVersion()))},
			}))
			if err != nil {
				return nil, fmt.Errorf("attach the conflict details: %w", err)
			}
			return nil, with.Err()
		}
		next := skillFromSpec(sk.GetId(), r.GetSpec())
		if next.GetScope() == "" {
			next.Scope = sk.GetScope()
		}
		next.Version, next.VersionCount, next.UpdatedAt = sk.GetVersion(), sk.GetVersionCount(), sk.GetUpdatedAt()
		switch {
		case proto.Equal(skillVersionPart(next), skillVersionPart(sk)) && next.GetName() == sk.GetName() && next.GetDescription() == sk.GetDescription() && next.GetScope() == sk.GetScope():
		case proto.Equal(skillVersionPart(next), skillVersionPart(sk)):
			next.UpdatedAt = s.tick()
			s.skills[i] = next
		default:
			next.Version, next.VersionCount, next.UpdatedAt = sk.GetVersion()+1, sk.GetVersionCount()+1, s.tick()
			s.skills[i] = next
		}
		return proto.Clone(s.skills[i]).(*controlplanev1.Skill), nil
	}
	return nil, status.Error(codes.NotFound, "no such skill")
}

// skillVersionPart is what a new version stores: the instructions, modality, channels, examples, features and tools.
func skillVersionPart(sk *controlplanev1.Skill) *controlplanev1.Skill {
	tools := slices.Clone(sk.GetToolIds())
	slices.Sort(tools)
	return &controlplanev1.Skill{
		Instructions: sk.GetInstructions(), Modality: sk.GetModality(), Channels: sk.GetChannels(), Examples: sk.GetExamples(), Features: sk.GetFeatures(), ToolIds: tools,
	}
}

// storeMcp is an McpServers server with servers and tools, the removed and the archived ones included.
type storeMcp struct {
	controlplanev1.UnimplementedMcpServersServer
	mu       sync.Mutex
	servers  []*controlplanev1.McpServer
	tools    []*controlplanev1.McpTool
	calls    []string
	accounts []string
	fail     map[string]error
	includes []bool
}

func newStoreMcp(e *cliEnv) *storeMcp {
	m := &storeMcp{}
	e.mcp.hook = m
	return m
}

func (m *storeMcp) server(id, name string, archived bool) {
	sv := &controlplanev1.McpServer{Id: id, Name: name}
	if archived {
		sv.ArchivedAt = timestamppb.New(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	}
	m.servers = append(m.servers, sv)
}

func (m *storeMcp) tool(id, server, name string, removed bool) {
	t := &controlplanev1.McpTool{Id: id, Name: name}
	for _, sv := range m.servers {
		if sv.GetName() == server {
			t.ServerId, t.ServerName = sv.GetId(), sv.GetName()
		}
	}
	if removed {
		t.RemovedAt = timestamppb.New(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	}
	m.tools = append(m.tools, t)
}

func (m *storeMcp) callLog() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.calls...)
}

func (m *storeMcp) ListMcpServers(_ context.Context, r *controlplanev1.ListMcpServersRequest) (*controlplanev1.ListMcpServersResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, "ListMcpServers")
	m.accounts = append(m.accounts, r.GetAccountId())
	m.includes = append(m.includes, r.GetIncludeArchived())
	if err := m.fail["ListMcpServers"]; err != nil {
		return nil, err
	}
	var rows []*controlplanev1.McpServer
	for _, sv := range m.servers {
		if sv.GetArchivedAt() == nil || r.GetIncludeArchived() {
			rows = append(rows, proto.Clone(sv).(*controlplanev1.McpServer))
		}
	}
	return &controlplanev1.ListMcpServersResponse{Servers: rows, TotalSize: int32(len(rows))}, nil
}

// ListMcpTools leaves out the tools the server no longer offers, as the real one does, and lists the tools of an archived server.
func (m *storeMcp) ListMcpTools(_ context.Context, r *controlplanev1.ListMcpToolsRequest) (*controlplanev1.ListMcpToolsResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, "ListMcpTools:"+r.GetServerId())
	m.accounts = append(m.accounts, r.GetAccountId())
	if err := m.fail["ListMcpTools"]; err != nil {
		return nil, err
	}
	var rows []*controlplanev1.McpTool
	for _, t := range m.tools {
		if t.GetServerId() == r.GetServerId() && t.GetRemovedAt() == nil {
			rows = append(rows, proto.Clone(t).(*controlplanev1.McpTool))
		}
	}
	return &controlplanev1.ListMcpToolsResponse{Tools: rows, TotalSize: int32(len(rows))}, nil
}

// GetMcpTool answers for a removed tool too.
func (m *storeMcp) GetMcpTool(_ context.Context, r *controlplanev1.GetMcpToolRequest) (*controlplanev1.McpTool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, "GetMcpTool:"+r.GetToolId())
	m.accounts = append(m.accounts, r.GetAccountId())
	if err := m.fail["GetMcpTool"]; err != nil {
		return nil, err
	}
	for _, t := range m.tools {
		if t.GetId() == r.GetToolId() {
			return proto.Clone(t).(*controlplanev1.McpTool), nil
		}
	}
	return nil, status.Error(codes.NotFound, "no such tool")
}

const skillFile = `apiVersion: robotelos.io/v1
kind: Skill
metadata:
  name: refund-policy
spec:
  description: explains refunds
  instructions: Explain refunds
  modality: both
  channels: [web, phone]
  examples: [refund my order]
  features:
    contextDependent: true
  tools:
    - {server: weather, tool: forecast}
`

const minimalSkillFile = `apiVersion: robotelos.io/v1
kind: Skill
metadata:
  name: refund-policy
spec:
  instructions: Explain refunds
`

func withMetadata(line string) string {
	return strings.Replace(skillFile, "  name: refund-policy\n", "  name: refund-policy\n"+line, 1)
}

// skillEnv is a CLI with a skills store and a weather server with two tools.
func skillEnv(t *testing.T) (*cliEnv, *storeSkills, *storeMcp) {
	t.Helper()
	e := newCLIEnv(t)
	s, m := newStoreSkills(e), newStoreMcp(e)
	m.server("sv1", "weather", false)
	m.tool("t1", "weather", "forecast", false)
	m.tool("t2", "weather", "alerts", false)
	return e, s, m
}

func applySkill(t *testing.T, e *cliEnv, content string, extra ...string) (string, error) {
	t.Helper()
	args := append([]string{"apply", "-f", writeFile(t, "skill.yaml", content), "--account", "a1"}, extra...)
	out, _, err := e.run(args...)
	return out, err
}

func TestApplyCreatesASkillFromAFile(t *testing.T) {
	e, store, mcp := skillEnv(t)
	out, err := applySkill(t, e, skillFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "skill/refund-policy created version 1" {
		t.Errorf("output = %q", out)
	}
	if len(store.creates) != 1 || len(store.updates) != 0 {
		t.Fatalf("creates=%d updates=%d", len(store.creates), len(store.updates))
	}
	spec := store.creates[0].GetSpec()
	if store.creates[0].GetAccountId() != "a1" || spec.GetName() != "refund-policy" || spec.GetScope() != "team" || spec.GetDescription() != "explains refunds" ||
		spec.GetInstructions() != "Explain refunds" || spec.GetModality() != "both" || strings.Join(spec.GetChannels(), ",") != "web,phone" ||
		strings.Join(spec.GetExamples(), ",") != "refund my order" || !isTrue(spec.GetFeatures().AsMap()["contextDependent"]) || strings.Join(spec.GetToolIds(), ",") != "t1" {
		t.Errorf("spec sent = %v", spec)
	}
	if got := store.callLog()[0]; got != "ListSkills:refund-policy//" {
		t.Errorf("first call = %q, want a list by the name over both scopes", got)
	}
	for _, c := range mcp.callLog() {
		if strings.HasPrefix(c, "GetMcpTool") {
			t.Errorf("a new skill has no stored tools, but %s was called", c)
		}
	}
}

func TestApplyingTheSameSkillAgainChangesNothing(t *testing.T) {
	e, store, _ := skillEnv(t)
	if _, err := applySkill(t, e, skillFile); err != nil {
		t.Fatal(err)
	}
	before := store.named("refund-policy", "team")
	out, err := applySkill(t, e, skillFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "skill/refund-policy unchanged version 1" {
		t.Errorf("output = %q", out)
	}
	if after := store.named("refund-policy", "team"); !proto.Equal(before, after) {
		t.Errorf("the skill moved: %v -> %v", before, after)
	}
	if len(store.updates) != 1 || store.updates[0].ExpectedVersion == nil || *store.updates[0].ExpectedVersion != 1 || store.updates[0].GetForce() {
		t.Errorf("the second apply sent %v, want one update on version 1 without force", store.updates)
	}
}

func TestApplyUpdatesASkillOnTheVersionItRead(t *testing.T) {
	e, store, _ := skillEnv(t)
	seeded := store.seed("refund-policy", "team", "old text")
	out, err := applySkill(t, e, skillFile)
	if err != nil {
		t.Fatal(err)
	}
	want := "skill/refund-policy changed: was version 1 (updated_at " + formatTime(seeded.GetUpdatedAt()) + "), now version 2"
	if strings.TrimSpace(out) != want {
		t.Errorf("output = %q, want %q", out, want)
	}
	if len(store.updates) != 1 || store.updates[0].GetSkillId() != seeded.GetId() || *store.updates[0].ExpectedVersion != 1 || store.updates[0].GetSpec().GetScope() != "team" {
		t.Errorf("update sent = %v", store.updates)
	}
	for _, secret := range []string{"Explain refunds", "refund my order", "contextDependent"} {
		if strings.Contains(out, secret) {
			t.Errorf("the output shows skill content %q: %q", secret, out)
		}
	}

	// A name or description change alone moves updated_at but not the version, and is reported as changed.
	before := store.named("refund-policy", "team")
	out, err = applySkill(t, e, strings.Replace(skillFile, "explains refunds", "explains refunds well", 1))
	if err != nil {
		t.Fatal(err)
	}
	want = "skill/refund-policy changed: was version 2 (updated_at " + formatTime(before.GetUpdatedAt()) + "), now version 2"
	if strings.TrimSpace(out) != want {
		t.Errorf("output = %q, want %q", out, want)
	}

	// Someone else moves the skill between the read and the write: refused, nothing stored, the stored version named.
	store.beforeUpdate = func(s *storeSkills) {
		s.beforeUpdate = nil
		s.mu.Lock()
		s.skills[0].Version, s.skills[0].Instructions = 5, "someone else"
		s.mu.Unlock()
	}
	_, err = applySkill(t, e, strings.Replace(skillFile, "Explain refunds", "Explain refunds briefly", 1))
	if err == nil || !strings.Contains(err.Error(), "version 5") || !strings.Contains(err.Error(), "version 2") || !strings.Contains(err.Error(), "changed while it was applied") {
		t.Fatalf("err = %v, want a conflict that names the stored version 5 and the read version 2", err)
	}
	if got := store.named("refund-policy", "team"); got.GetInstructions() != "someone else" || got.GetVersion() != 5 {
		t.Errorf("the refused write changed the skill: %v", got)
	}
}

func TestApplySkillClearsOmittedOptionalFields(t *testing.T) {
	e, store, _ := skillEnv(t)
	if _, err := applySkill(t, e, skillFile); err != nil {
		t.Fatal(err)
	}
	out, err := applySkill(t, e, minimalSkillFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "changed: was version 1") {
		t.Errorf("output = %q", out)
	}
	spec := store.updates[len(store.updates)-1].GetSpec()
	if spec.GetDescription() != "" || len(spec.GetExamples()) != 0 || spec.GetFeatures() != nil || len(spec.GetToolIds()) != 0 {
		t.Errorf("update sent = %v, want the omitted description, examples, features and tools empty", spec)
	}
	got := store.named("refund-policy", "team")
	if len(got.GetExamples()) != 0 || len(got.GetFeatures().AsMap()) != 0 || len(got.GetToolIds()) != 0 || got.GetDescription() != "" {
		t.Errorf("stored = %v, want the omitted fields cleared", got)
	}
}

func TestApplySkillOmittedChannelsAndModalityTakeTheServerDefaults(t *testing.T) {
	e, store, _ := skillEnv(t)
	if _, err := applySkill(t, e, skillFile); err != nil {
		t.Fatal(err)
	}
	if _, err := applySkill(t, e, minimalSkillFile); err != nil {
		t.Fatal(err)
	}
	spec := store.updates[len(store.updates)-1].GetSpec()
	if spec.GetModality() != "" || len(spec.GetChannels()) != 0 {
		t.Errorf("update sent modality %q and channels %v, want both left empty for the server to default", spec.GetModality(), spec.GetChannels())
	}
	if got := store.named("refund-policy", "team"); got.GetModality() != "text" || strings.Join(got.GetChannels(), ",") != "web" {
		t.Errorf("stored = %v, want the defaults text and web, not an empty list", got)
	}
	// The same file again changes nothing: the defaults are what is stored.
	out, err := applySkill(t, e, minimalSkillFile)
	if err != nil || !strings.Contains(out, "unchanged version 2") {
		t.Errorf("out = %q, err = %v", out, err)
	}
}

func TestApplySkillResolvesToolsByServerAndToolName(t *testing.T) {
	e, store, mcp := skillEnv(t)
	mcp.server("sv2", "billing", false)
	mcp.tool("t3", "billing", "forecast", false) // the same tool name on another server is another tool
	file := strings.Replace(skillFile, "    - {server: weather, tool: forecast}\n", "    - {server: weather, tool: alerts}\n    - {server: billing, tool: forecast}\n    - {server: weather, tool: forecast}\n", 1)
	if _, err := applySkill(t, e, file); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(store.creates[0].GetSpec().GetToolIds(), ","); got != "t2,t3,t1" {
		t.Errorf("tool ids sent = %q, want t2,t3,t1 in file order", got)
	}
	if len(mcp.includes) != 1 || !mcp.includes[0] {
		t.Errorf("server lists = %v, want one list that includes archived servers", mcp.includes)
	}
}

func TestApplySkillRefusesAnUnknownServerOrToolBeforeAnyWrite(t *testing.T) {
	for name, c := range map[string]struct {
		tools string
		wants []string
	}{
		"unknown server":    {"    - {server: nowhere, tool: forecast}\n", []string{"spec.tools[0]", "nowhere", "mcp-server sync-tools"}},
		"never synced tool": {"    - {server: weather, tool: radar}\n", []string{"spec.tools[0]", "weather", "radar", "mcp-server sync-tools"}},
		"removed tool":      {"    - {server: weather, tool: gone}\n", []string{"spec.tools[0]", "gone", "mcp-server sync-tools"}},
		"the second entry":  {"    - {server: weather, tool: forecast}\n    - {server: weather, tool: radar}\n", []string{"spec.tools[1]", "radar"}},
		"a tool twice":      {"    - {server: weather, tool: forecast}\n    - {server: weather, tool: forecast}\n", []string{"twice", "forecast"}},
		"no tool name":      {"    - {server: weather}\n", []string{"spec.tools[0]", "server and tool"}},
	} {
		for _, stored := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, stored skill %v", name, stored), func(t *testing.T) {
				e, store, mcp := skillEnv(t)
				mcp.tool("t9", "weather", "gone", true)
				if stored {
					store.seed("refund-policy", "team", "old")
				}
				_, err := applySkill(t, e, strings.Replace(skillFile, "    - {server: weather, tool: forecast}\n", c.tools, 1))
				if err == nil {
					t.Fatal("err = nil")
				}
				for _, w := range c.wants {
					if !strings.Contains(err.Error(), w) {
						t.Errorf("err = %q, missing %q", err, w)
					}
				}
				if store.writes() != 0 {
					t.Errorf("a write was sent: %v %v", store.creates, store.updates)
				}
			})
		}
	}
}

func TestApplySkillRefusesANewToolOfAnArchivedServer(t *testing.T) {
	e, store, mcp := skillEnv(t)
	mcp.server("sv3", "legacy", true)
	mcp.tool("t5", "legacy", "lookup", false) // the tools of an archived server are still listed
	_, err := applySkill(t, e, strings.Replace(skillFile, "{server: weather, tool: forecast}", "{server: legacy, tool: lookup}", 1))
	if err == nil || !strings.Contains(err.Error(), "legacy") || !strings.Contains(err.Error(), "archived") || !strings.Contains(err.Error(), "lookup") || !strings.Contains(err.Error(), "mcp-server sync-tools") {
		t.Fatalf("err = %v, want a refusal that names the entry and the archived server", err)
	}
	if store.writes() != 0 {
		t.Errorf("a write was sent")
	}
}

func TestApplySkillKeepsAStoredToolWhoseToolWasRemovedOrServerArchived(t *testing.T) {
	e, store, mcp := skillEnv(t)
	mcp.server("sv3", "legacy", true)
	mcp.tool("t5", "legacy", "lookup", false)  // its server was archived
	mcp.tool("t6", "weather", "retired", true) // the server dropped it
	store.seed("refund-policy", "team", "Explain refunds", "t1", "t5", "t6")
	file := strings.Replace(minimalSkillFile, "  instructions: Explain refunds\n", "  instructions: Explain refunds\n  modality: text\n  channels: [web]\n  tools:\n    - {server: legacy, tool: lookup}\n    - {server: weather, tool: retired}\n    - {server: weather, tool: forecast}\n", 1)
	out, err := applySkill(t, e, file)
	if err != nil {
		t.Fatalf("an unchanged apply failed: %v", err)
	}
	if strings.TrimSpace(out) != "skill/refund-policy unchanged version 1" {
		t.Errorf("output = %q", out)
	}
	if got := strings.Join(store.updates[0].GetSpec().GetToolIds(), ","); got != "t5,t6,t1" {
		t.Errorf("tool ids sent = %q, want the stored ids t5,t6,t1 in file order", got)
	}
	// A new entry beside the kept ones is still resolved and checked: a removed tool that is not stored is refused.
	mcp.tool("t7", "weather", "other", true)
	_, err = applySkill(t, e, strings.Replace(file, "    - {server: weather, tool: forecast}\n", "    - {server: weather, tool: forecast}\n    - {server: weather, tool: other}\n", 1))
	if err == nil || !strings.Contains(err.Error(), "other") {
		t.Errorf("err = %v, want the new removed tool refused", err)
	}
	if len(store.updates) != 1 {
		t.Errorf("a refused apply wrote: %d updates", len(store.updates))
	}
}

func TestApplySkillRefusesToolIdsInTheFile(t *testing.T) {
	for name, content := range map[string]string{
		"toolIds":      strings.Replace(skillFile, "  tools:\n", "  toolIds: [t1]\n  tools:\n", 1),
		"tool_ids":     strings.Replace(skillFile, "  tools:\n", "  tool_ids: [t1]\n  tools:\n", 1),
		"an id":        strings.Replace(skillFile, "{server: weather, tool: forecast}", "{id: t1}", 1),
		"an id beside": strings.Replace(skillFile, "{server: weather, tool: forecast}", "{server: weather, tool: forecast, id: t1}", 1),
	} {
		t.Run(name, func(t *testing.T) {
			e, store, mcp := skillEnv(t)
			_, err := applySkill(t, e, content)
			if err == nil || !strings.Contains(err.Error(), "not found in type") {
				t.Fatalf("err = %v, want a refusal of the key", err)
			}
			if len(store.callLog())+len(mcp.callLog()) != 0 {
				t.Errorf("a refused file reached the API: %v %v", store.callLog(), mcp.callLog())
			}
		})
	}
}

func TestApplySkillRefusesAGenerationThatIsNotTheStoredVersion(t *testing.T) {
	e, store, _ := skillEnv(t)
	store.seed("refund-policy", "team", "old text")
	_, err := applySkill(t, e, withMetadata("  generation: 3\n"))
	if err == nil || !strings.Contains(err.Error(), "3") || !strings.Contains(err.Error(), "version 1") {
		t.Fatalf("err = %v, want a refusal that names generation 3 and version 1", err)
	}
	if store.writes() != 0 {
		t.Errorf("a write was sent")
	}
	if out, err := applySkill(t, e, withMetadata("  generation: 1\n")); err != nil || !strings.Contains(out, "changed: was version 1") {
		t.Errorf("out = %q, err = %v", out, err)
	}
	for _, g := range []string{"0", "4294967297"} {
		e2 := newCLIEnv(t)
		s2 := newStoreSkills(e2)
		_, err = applySkill(t, e2, withMetadata("  generation: "+g+"\n"))
		if err == nil || !strings.Contains(err.Error(), "generation") || len(s2.callLog()) != 0 {
			t.Errorf("generation %s: err = %v, calls = %v, want a refusal before any request", g, err, s2.callLog())
		}
	}
}

func TestApplySkillRefusesAGenerationWhenNoSkillExists(t *testing.T) {
	e, store, _ := skillEnv(t)
	_, err := applySkill(t, e, withMetadata("  generation: 1\n"))
	if err == nil || !strings.Contains(err.Error(), "generation") || !strings.Contains(err.Error(), "refund-policy") {
		t.Fatalf("err = %v, want a refusal of the generation of a skill that does not exist", err)
	}
	if store.writes() != 0 {
		t.Errorf("a write was sent")
	}
}

func TestApplySkillRefusesAnAmbiguousNameAcrossScopes(t *testing.T) {
	e, store, _ := skillEnv(t)
	store.seed("refund-policy", "team", "a")
	store.seed("refund-policy", "personal", "b")
	store.seed("refund-policy-two", "team", "c") // a longer name that merely contains the name is not a match
	_, err := applySkill(t, e, skillFile)
	if err == nil || !strings.Contains(err.Error(), "team") || !strings.Contains(err.Error(), "personal") || !strings.Contains(err.Error(), "metadata.scope") {
		t.Fatalf("err = %v, want both scopes named and metadata.scope suggested", err)
	}
	if store.writes() != 0 {
		t.Errorf("a write was sent")
	}
	if out, err := applySkill(t, e, withMetadata("  scope: personal\n")); err != nil || !strings.Contains(out, "changed: was version 1") {
		t.Fatalf("out = %q, err = %v", out, err)
	}
	if got := store.named("refund-policy", "personal"); got.GetVersion() != 2 {
		t.Errorf("personal skill = %v", got)
	}
	if got := store.named("refund-policy", "team"); got.GetVersion() != 1 || got.GetInstructions() != "a" {
		t.Errorf("team skill changed: %v", got)
	}
}

func TestApplySkillWithAnotherScopeCreatesASeparateSkill(t *testing.T) {
	e, store, _ := skillEnv(t)
	team := store.seed("refund-policy", "team", "team text")
	out, err := applySkill(t, e, withMetadata("  scope: personal\n"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "skill/refund-policy created version 1" {
		t.Errorf("output = %q", out)
	}
	if len(store.updates) != 0 || len(store.creates) != 1 || store.creates[0].GetSpec().GetScope() != "personal" {
		t.Errorf("creates=%v updates=%v", store.creates, store.updates)
	}
	if got := store.named("refund-policy", "team"); !proto.Equal(got, team) {
		t.Errorf("the team skill was touched: %v", got)
	}
	if got := store.callLog()[0]; got != "ListSkills:refund-policy/personal/" {
		t.Errorf("first call = %q, want the list filtered to the scope", got)
	}
}

func TestApplySkillNeverMovesTheScope(t *testing.T) {
	e, store, _ := skillEnv(t)
	store.seed("refund-policy", "personal", "old")
	if _, err := applySkill(t, e, skillFile); err != nil { // no scope in the file: the one skill that exists is updated
		t.Fatal(err)
	}
	if len(store.updates) != 1 || store.updates[0].GetSpec().GetScope() != "personal" {
		t.Fatalf("updates = %v, want the stored scope personal sent, not the default team", store.updates)
	}
	if got := store.named("refund-policy", "personal"); got.GetVersion() != 2 || store.named("refund-policy", "team") != nil {
		t.Errorf("the skill moved: %v", got)
	}
}

func TestApplySkillReadsAllPagesOfTheList(t *testing.T) {
	e, store, _ := skillEnv(t)
	store.pageSize = 1
	store.seed("refund-policy-a", "team", "a")
	store.seed("refund-policy-b", "team", "b")
	target := store.seed("refund-policy", "team", "old")
	if _, err := applySkill(t, e, skillFile); err != nil {
		t.Fatal(err)
	}
	if len(store.creates) != 0 || len(store.updates) != 1 || store.updates[0].GetSkillId() != target.GetId() {
		t.Errorf("creates=%v updates=%v, want the skill found on the last page updated", store.creates, store.updates)
	}
	pages := 0
	for _, c := range store.callLog() {
		if strings.HasPrefix(c, "ListSkills:") {
			pages++
		}
	}
	if pages != 3 {
		t.Errorf("list calls = %d, want 3 pages", pages)
	}
}

func TestApplySkillRefusesAnUnknownKey(t *testing.T) {
	for name, content := range map[string]string{
		"spec key":     strings.Replace(skillFile, "  modality: both\n", "  modality: both\n  instrucions: x\n", 1),
		"metadata key": withMetadata("  owner: me\n"),
		"snake case":   strings.Replace(skillFile, "  modality: both\n", "  modality: both\n  tool_ids: []\n", 1),
	} {
		t.Run(name, func(t *testing.T) {
			e, store, mcp := skillEnv(t)
			_, err := applySkill(t, e, content)
			if err == nil || !strings.Contains(err.Error(), "not found in type") {
				t.Fatalf("err = %v, want a refusal that names the unknown key", err)
			}
			if len(store.callLog())+len(mcp.callLog()) != 0 {
				t.Errorf("a refused file reached the API")
			}
		})
	}
	e := newCLIEnv(t)
	for name, c := range map[string]struct{ content, want string }{
		"no name":         {"apiVersion: robotelos.io/v1\nkind: Skill\nspec:\n  instructions: x\n", "metadata.name is required"},
		"no instructions": {"apiVersion: robotelos.io/v1\nkind: Skill\nmetadata:\n  name: a\nspec:\n  description: x\n", "spec.instructions is required"},
		"a bad scope":     {withMetadata("  scope: everyone\n"), "metadata.scope"},
	} {
		if _, err := applySkill(t, e, c.content); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}
}

func TestApplySkillSendsTheAccountOnEveryCall(t *testing.T) {
	e, store, mcp := skillEnv(t)
	if _, err := applySkill(t, e, skillFile); err != nil { // list, servers, tools, create
		t.Fatal(err)
	}
	if _, err := applySkill(t, e, skillFile); err != nil { // list, get, get tool, update
		t.Fatal(err)
	}
	if len(store.accounts) != 5 || len(mcp.accounts) != 3 {
		t.Fatalf("skill calls = %v, mcp calls = %v", store.callLog(), mcp.callLog())
	}
	for i, a := range append(slices.Clone(store.accounts), mcp.accounts...) {
		if a != "a1" {
			t.Errorf("call %d carried account %q, want a1", i, a)
		}
	}
}

func TestApplySkillErrorsKeepTheirContextAndCause(t *testing.T) {
	aborted := status.Error(codes.Aborted, "retry the transaction")
	for _, c := range []struct {
		name  string
		seed  bool
		rpc   string
		err   error
		code  codes.Code
		wants []string
	}{
		{"list fails", false, "ListSkills", status.Error(codes.Unavailable, "down"), codes.Unavailable, []string{`look up skill "refund-policy"`, "down"}},
		{"get fails", true, "GetSkill", status.Error(codes.NotFound, "gone"), codes.NotFound, []string{`read skill "refund-policy"`, "gone"}},
		{"create fails", false, "CreateSkill", status.Error(codes.InvalidArgument, "bad spec"), codes.InvalidArgument, []string{`create skill "refund-policy"`, "bad spec"}},
		{"name taken", false, "CreateSkill", status.Error(codes.AlreadyExists, "a skill with this name exists"), codes.AlreadyExists, []string{`create skill "refund-policy"`, "a skill with this name exists"}},
		{"invalid channel", true, "UpdateSkill", status.Error(codes.InvalidArgument, "channel \"fax\" is not known"), codes.InvalidArgument, []string{`update skill "refund-policy"`, "fax"}},
		{"update is denied", true, "UpdateSkill", status.Error(codes.PermissionDenied, "no manage permission"), codes.PermissionDenied, []string{`update skill "refund-policy"`, "no manage permission"}},
		{"aborted without details", true, "UpdateSkill", aborted, codes.Aborted, []string{`update skill "refund-policy"`, "retry the transaction"}},
		{"servers cannot be listed", false, "ListMcpServers", status.Error(codes.PermissionDenied, "no read permission"), codes.PermissionDenied, []string{"look up MCP servers", "no read permission"}},
		{"tools cannot be listed", false, "ListMcpTools", status.Error(codes.Unavailable, "down"), codes.Unavailable, []string{`tools of MCP server "weather"`, "down"}},
		{"a stored tool cannot be read", true, "GetMcpTool", status.Error(codes.Internal, "boom"), codes.Internal, []string{"allowed tool t1", "boom"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, store, mcp := skillEnv(t)
			if c.seed {
				store.seed("refund-policy", "team", "old text", "t1")
			}
			store.fail = map[string]error{c.rpc: c.err}
			mcp.fail = map[string]error{c.rpc: c.err}
			_, err := applySkill(t, e, skillFile)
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

func TestApplySkillNeverSendsForce(t *testing.T) {
	e, store, _ := skillEnv(t)
	if _, err := applySkill(t, e, skillFile); err != nil {
		t.Fatal(err)
	}
	if _, err := applySkill(t, e, strings.Replace(skillFile, "Explain refunds", "Explain more", 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := applySkill(t, e, skillFile); err != nil {
		t.Fatal(err)
	}
	if len(store.updates) != 2 {
		t.Fatalf("updates = %d", len(store.updates))
	}
	for i, u := range store.updates {
		if u.GetForce() || u.ExpectedVersion == nil {
			t.Errorf("update %d: force=%v expected=%v, want the version read and no force", i, u.GetForce(), u.ExpectedVersion)
		}
	}
}

func TestApplySkillJSONOutput(t *testing.T) {
	e, _, _ := skillEnv(t)
	out, err := applySkill(t, e, skillFile, "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var items []struct {
		Name         string   `json:"name"`
		Scope        string   `json:"scope"`
		Version      int      `json:"version"`
		Instructions string   `json:"instructions"`
		ToolIDs      []string `json:"toolIds"`
	}
	if err := json.Unmarshal([]byte(out), &items); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out)
	}
	if len(items) != 1 || items[0].Name != "refund-policy" || items[0].Scope != "team" || items[0].Version != 1 || items[0].Instructions != "Explain refunds" || strings.Join(items[0].ToolIDs, ",") != "t1" {
		t.Errorf("items = %+v, want the returned Skill as skill show -o json prints it", items)
	}
	if strings.Contains(out, "created version") {
		t.Errorf("JSON output has the text line: %s", out)
	}
}

func TestApplySkillNameMatchIsExact(t *testing.T) {
	e, store, _ := skillEnv(t)
	store.seed("Refund-Policy", "team", "b")
	store.seed("refund-policy-2", "team", "c")
	store.seed("refundxpolicy", "team", "d")
	// Names with a different case or more characters are not the skill.
	if out, err := applySkill(t, e, skillFile); err != nil || strings.TrimSpace(out) != "skill/refund-policy created version 1" || len(store.updates) != 0 {
		t.Fatalf("out = %q, err = %v, updates = %v, want a create: no stored skill has this exact name", out, err, store.updates)
	}
	// A name with an underscore, which the list takes for any one character, is not the skill that it matches. The
	// create that follows is the API's to refuse: a skill name has no underscore.
	_, err := applySkill(t, e, strings.Replace(skillFile, "name: refund-policy", "name: refund_policy", 1))
	if err == nil || !strings.Contains(err.Error(), "create skill") || len(store.updates) != 0 {
		t.Errorf("err = %v, updates = %v, want a create attempt and no update of refundxpolicy", err, store.updates)
	}
	if got := store.named("refundxpolicy", "team"); got.GetVersion() != 1 || got.GetInstructions() != "d" {
		t.Errorf("a skill that only matches the pattern was changed: %v", got)
	}
}
