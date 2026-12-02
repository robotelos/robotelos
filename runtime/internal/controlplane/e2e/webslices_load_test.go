//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/oracle"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

// bearer sends the test token on every call; it is a loopback test server.
type bearer struct{ token string }

func (b bearer) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"authorization": "Bearer " + b.token}, nil
}
func (bearer) RequireTransportSecurity() bool { return false }

// webLoad drives the authoring services of the web slices (models, prompts, skills, MCP servers) through the Control API:
// mostly reads, many writes that name the version they were built on, some creations, some copies. It counts what the
// API acknowledged, so that the rows can be checked afterwards: every acknowledged change is a stored version, none is
// stored twice, and none is lost.
type webLoad struct {
	t       *testing.T
	s       *stack.Stack
	account string
	stats   *opStats

	models     controlplanev1.ModelsClient
	prompts    controlplanev1.PromptsClient
	skills     controlplanev1.SkillsClient
	mcpServers controlplanev1.McpServersClient

	ids       map[string][]string // resource kind to the ids seeded
	changed   [4]atomic.Int64     // acknowledged changes that stored a version, per kind
	created   [4]atomic.Int64     // acknowledged creations, per kind
	conflicts atomic.Int64        // changes refused as a version conflict
	counter   atomic.Int64
}

const (
	kModel = iota
	kPrompt
	kSkill
	kServer
)

var kindName = [4]string{"models", "prompts", "skills", "mcp servers"}

func (l *webLoad) call(op string, fn func(ctx context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	start := time.Now()
	err := fn(ctx)
	l.stats.record(op, start, err)
	return err
}

// settle counts a change that was acknowledged and tells a refusal for a moved version from a failure.
func (l *webLoad) settle(kind int, err error) {
	switch status.Code(err) {
	case codes.OK:
		l.changed[kind].Add(1)
	case codes.Aborted: //: a version conflict or a name taken
		l.conflicts.Add(1)
	}
}

func (l *webLoad) step(rng *rand.Rand) {
	a := l.account
	kind := rng.IntN(4)
	ids := l.ids[kindName[kind]]
	id := ids[rng.IntN(len(ids))]
	n := l.counter.Add(1)
	switch r := rng.IntN(100); {
	case r < 45: // read: the list or one
		switch kind {
		case kModel:
			_ = l.call("ListModels", func(ctx context.Context) error {
				_, err := l.models.ListModels(ctx, &controlplanev1.ListModelsRequest{AccountId: a})
				return err
			})
		case kPrompt:
			_ = l.call("ListPrompts", func(ctx context.Context) error {
				_, err := l.prompts.ListPrompts(ctx, &controlplanev1.ListPromptsRequest{AccountId: a, PageSize: 20})
				return err
			})
		case kSkill:
			_ = l.call("GetSkill", func(ctx context.Context) error {
				_, err := l.skills.GetSkill(ctx, &controlplanev1.GetSkillRequest{AccountId: a, SkillId: id})
				return err
			})
		case kServer:
			_ = l.call("GetMcpServer", func(ctx context.Context) error {
				_, err := l.mcpServers.GetMcpServer(ctx, &controlplanev1.GetMcpServerRequest{AccountId: a, ServerId: id})
				return err
			})
		}
	case r < 85: // read the version, then change on it: the page's edit cycle
		l.edit(kind, id, n)
	case r < 93: // create with a name of its own
		l.create(kind, n)
	default: // a change that may be refused: it names a version that is too old
		l.staleEdit(kind, id, n)
	}
}

func (l *webLoad) edit(kind int, id string, n int64) {
	a := l.account
	switch kind {
	case kModel:
		var m *controlplanev1.Model
		if l.call("GetModel", func(ctx context.Context) (err error) {
			m, err = l.models.GetModel(ctx, &controlplanev1.GetModelRequest{AccountId: a, ModelId: id})
			return err
		}) != nil {
			return
		}
		err := l.call("UpdateModel", func(ctx context.Context) error {
			_, err := l.models.UpdateModel(ctx, &controlplanev1.UpdateModelRequest{
				AccountId: a, ModelId: id, ExpectedVersion: new(m.GetVersion()),
				Spec: &controlplanev1.ModelSpec{Name: m.GetName(), Provider: "openai", ProviderModelId: fmt.Sprintf("gpt-%d", n), AuthStrategy: "api_key"},
			})
			return err
		})
		l.settle(kModel, err)
	case kPrompt:
		var p *controlplanev1.Prompt
		if l.call("GetPrompt", func(ctx context.Context) (err error) {
			p, err = l.prompts.GetPrompt(ctx, &controlplanev1.GetPromptRequest{AccountId: a, PromptId: id})
			return err
		}) != nil {
			return
		}
		err := l.call("UpdatePrompt", func(ctx context.Context) error {
			_, err := l.prompts.UpdatePrompt(ctx, &controlplanev1.UpdatePromptRequest{
				AccountId: a, PromptId: id, ExpectedVersion: new(p.GetVersion()),
				Spec: &controlplanev1.PromptSpec{Name: p.GetName(), PromptType: "chat", Content: fmt.Sprintf("Hello %d", n)},
			})
			return err
		})
		l.settle(kPrompt, err)
	case kSkill:
		var s *controlplanev1.Skill
		if l.call("GetSkill", func(ctx context.Context) (err error) {
			s, err = l.skills.GetSkill(ctx, &controlplanev1.GetSkillRequest{AccountId: a, SkillId: id})
			return err
		}) != nil {
			return
		}
		err := l.call("UpdateSkill", func(ctx context.Context) error {
			_, err := l.skills.UpdateSkill(ctx, &controlplanev1.UpdateSkillRequest{
				AccountId: a, SkillId: id, ExpectedVersion: new(s.GetVersion()),
				Spec: &controlplanev1.SkillSpec{Name: s.GetName(), Instructions: fmt.Sprintf("Be kind %d", n), Modality: "text", Channels: []string{"web"}},
			})
			return err
		})
		l.settle(kSkill, err)
	case kServer:
		var s *controlplanev1.McpServer
		if l.call("GetMcpServer", func(ctx context.Context) (err error) {
			s, err = l.mcpServers.GetMcpServer(ctx, &controlplanev1.GetMcpServerRequest{AccountId: a, ServerId: id})
			return err
		}) != nil {
			return
		}
		err := l.call("UpdateMcpServer", func(ctx context.Context) error {
			_, err := l.mcpServers.UpdateMcpServer(ctx, &controlplanev1.UpdateMcpServerRequest{
				AccountId: a, ServerId: id, ExpectedVersion: new(s.GetVersion()),
				Spec: &controlplanev1.McpServerSpec{Name: s.GetName(), Transport: "streamable_http", AuthType: "api_key", AuthConfig: map[string]string{"header": fmt.Sprintf("X-Load-%d", n)}},
			})
			return err
		})
		l.settle(kServer, err)
	}
}

// staleEdit builds on a version that never exists: it must be refused as a conflict and store nothing.
func (l *webLoad) staleEdit(kind int, id string, n int64) {
	a := l.account
	var err error
	switch kind {
	case kModel:
		err = l.call("UpdateModel(stale)", func(ctx context.Context) error {
			_, err := l.models.UpdateModel(ctx, &controlplanev1.UpdateModelRequest{
				AccountId: a, ModelId: id, ExpectedVersion: new(int32(1_000_000)),
				Spec: &controlplanev1.ModelSpec{Name: fmt.Sprintf("stale-%d", n), Provider: "openai", ProviderModelId: "x", AuthStrategy: "api_key"},
			})
			return err
		})
	case kPrompt:
		err = l.call("UpdatePrompt(stale)", func(ctx context.Context) error {
			_, err := l.prompts.UpdatePrompt(ctx, &controlplanev1.UpdatePromptRequest{
				AccountId: a, PromptId: id, ExpectedVersion: new(int32(1_000_000)),
				Spec: &controlplanev1.PromptSpec{Name: "stale", PromptType: "chat", Content: "x"},
			})
			return err
		})
	case kSkill:
		err = l.call("UpdateSkill(stale)", func(ctx context.Context) error {
			_, err := l.skills.UpdateSkill(ctx, &controlplanev1.UpdateSkillRequest{
				AccountId: a, SkillId: id, ExpectedVersion: new(int32(1_000_000)),
				Spec: &controlplanev1.SkillSpec{Name: "stale", Instructions: "x", Modality: "text", Channels: []string{"web"}},
			})
			return err
		})
	case kServer:
		err = l.call("UpdateMcpServer(stale)", func(ctx context.Context) error {
			_, err := l.mcpServers.UpdateMcpServer(ctx, &controlplanev1.UpdateMcpServerRequest{
				AccountId: a, ServerId: id, ExpectedVersion: new(int32(1_000_000)),
				Spec: &controlplanev1.McpServerSpec{Name: "stale", Transport: "streamable_http"},
			})
			return err
		})
	}
	if status.Code(err) != codes.Aborted {
		l.t.Errorf("a change built on a version that does not exist of %s = %v, want ABORTED", kindName[kind], err)
	}
}

func (l *webLoad) create(kind int, n int64) {
	a := l.account
	var err error
	switch kind {
	case kModel:
		err = l.call("CreateModel", func(ctx context.Context) error {
			_, err := l.models.CreateModel(ctx, &controlplanev1.CreateModelRequest{AccountId: a, Spec: &controlplanev1.ModelSpec{Name: fmt.Sprintf("load-model-%d", n), Provider: "openai", ProviderModelId: "gpt-4.1", AuthStrategy: "api_key"}})
			return err
		})
	case kPrompt:
		err = l.call("CreatePrompt", func(ctx context.Context) error {
			_, err := l.prompts.CreatePrompt(ctx, &controlplanev1.CreatePromptRequest{AccountId: a, Spec: &controlplanev1.PromptSpec{Name: fmt.Sprintf("load-prompt-%d", n), PromptType: "chat", Content: "Hi"}})
			return err
		})
	case kSkill:
		err = l.call("CreateSkill", func(ctx context.Context) error {
			_, err := l.skills.CreateSkill(ctx, &controlplanev1.CreateSkillRequest{AccountId: a, Spec: &controlplanev1.SkillSpec{Name: fmt.Sprintf("load-skill-%d", n), Instructions: "Be kind", Modality: "text", Channels: []string{"web"}}})
			return err
		})
	case kServer:
		err = l.call("CreateMcpServer", func(ctx context.Context) error {
			_, err := l.mcpServers.CreateMcpServer(ctx, &controlplanev1.CreateMcpServerRequest{AccountId: a, Spec: &controlplanev1.McpServerSpec{Name: fmt.Sprintf("load-server-%d", n), Transport: "streamable_http"}, InitialBinding: &controlplanev1.McpBindingSpec{Environment: "dev", Url: l.s.McpMock.URL + "/mcp"}})
			return err
		})
	}
	if err == nil {
		l.created[kind].Add(1)
	}
}

// TestLoadWebSlices runs many concurrent editors against the authoring services of the web slices and requires: no failure
// that is not a business outcome, a bounded latency per call, every acknowledged change stored as exactly one version, every
// creation stored, and a version counter that equals the number of versions. The limits are generous (they catch a
// collapse); the table in the log is the measurement. Opt in: ROBOTELOS_LOAD=1 (ROBOTELOS_LOAD_SECONDS sets the length).
func TestLoadWebSlices(t *testing.T) {
	if os.Getenv("ROBOTELOS_LOAD") == "" {
		t.Skip("set ROBOTELOS_LOAD=1 to run the load tests")
	}
	run := startRun(t, "cp-load-webslices", "load", "grpc", map[string]string{"accounts": "1", "workers": "20", "seeded_per_kind": "6"})
	s := stack.New(t, platformtest.WithMaxConns(32))
	recordDatabase(run, s, 32)
	api := s.ServeAPI(t, "")
	tn := s.NewTenant()
	conn, err := grpc.NewClient(api.Addr, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithPerRPCCredentials(bearer{stack.Token(tn.Owner.UserID)}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	l := &webLoad{
		t: t, s: s, account: tn.Account.ID, stats: &opStats{}, ids: map[string][]string{},
		models: controlplanev1.NewModelsClient(conn), prompts: controlplanev1.NewPromptsClient(conn),
		skills: controlplanev1.NewSkillsClient(conn), mcpServers: controlplanev1.NewMcpServersClient(conn),
	}
	ctx := context.Background()
	const seeded = 6
	for i := range seeded {
		m, err := l.models.CreateModel(ctx, &controlplanev1.CreateModelRequest{AccountId: l.account, Spec: &controlplanev1.ModelSpec{Name: fmt.Sprintf("seed-model-%d", i), Provider: "openai", ProviderModelId: "gpt-4.1", AuthStrategy: "api_key"}})
		if err != nil {
			t.Fatal(err)
		}
		p, err := l.prompts.CreatePrompt(ctx, &controlplanev1.CreatePromptRequest{AccountId: l.account, Spec: &controlplanev1.PromptSpec{Name: fmt.Sprintf("seed-prompt-%d", i), PromptType: "chat", Content: "Hi"}})
		if err != nil {
			t.Fatal(err)
		}
		sk, err := l.skills.CreateSkill(ctx, &controlplanev1.CreateSkillRequest{AccountId: l.account, Spec: &controlplanev1.SkillSpec{Name: fmt.Sprintf("seed-skill-%d", i), Instructions: "Be kind", Modality: "text", Channels: []string{"web"}}})
		if err != nil {
			t.Fatal(err)
		}
		sv, err := l.mcpServers.CreateMcpServer(ctx, &controlplanev1.CreateMcpServerRequest{AccountId: l.account, Spec: &controlplanev1.McpServerSpec{Name: fmt.Sprintf("seed-server-%d", i), Transport: "streamable_http"}, InitialBinding: &controlplanev1.McpBindingSpec{Environment: "dev", Url: s.McpMock.URL + "/mcp"}})
		if err != nil {
			t.Fatal(err)
		}
		l.ids["models"] = append(l.ids["models"], m.GetId())
		l.ids["prompts"] = append(l.ids["prompts"], p.GetPrompt().GetId())
		l.ids["skills"] = append(l.ids["skills"], sk.GetId())
		l.ids["mcp servers"] = append(l.ids["mcp servers"], sv.GetId())
	}

	// The tenant comes with a resource of each kind of its own: count what is there before the load, not what was seeded.
	type baseline struct{ rows, versions int64 }
	kinds := []struct {
		kind                int
		table, versions, fk string
	}{
		{kModel, "ai_models", "ai_model_versions", "ai_model_id"},
		{kPrompt, "prompts", "prompt_versions", "prompt_id"},
		{kSkill, "skills", "skill_versions", "skill_id"},
		{kServer, "mcp_servers", "mcp_server_versions", "server_id"},
	}
	before := map[int]baseline{}
	for _, c := range kinds {
		before[c.kind] = baseline{
			rows:     s.Env.Count(fmt.Sprintf(`SELECT count(*) FROM %s WHERE account_id = $1`, c.table), l.account),
			versions: s.Env.Count(fmt.Sprintf(`SELECT count(*) FROM %s WHERE account_id = $1`, c.versions), l.account),
		}
	}

	duration := envSeconds("ROBOTELOS_LOAD_SECONDS", 8)
	runCtx, stop := context.WithTimeout(ctx, duration)
	defer stop()
	start := time.Now()
	var wg sync.WaitGroup
	for w := range 20 {
		wg.Go(func() {
			rng := rand.New(rand.NewPCG(uint64(w)+1, uint64(time.Now().UnixNano())))
			for runCtx.Err() == nil {
				l.step(rng)
			}
		})
	}
	wg.Wait()
	elapsed := time.Since(start)
	t.Log("\n" + l.stats.table(elapsed))
	t.Logf("changes acknowledged: %d models, %d prompts, %d skills, %d servers; refused as conflicts: %d", l.changed[kModel].Load(), l.changed[kPrompt].Load(), l.changed[kSkill].Load(), l.changed[kServer].Load(), l.conflicts.Load())
	run.addMetrics(latencyMetrics(l.stats.all(), nil, 0, elapsed)...)

	if bad := l.stats.unexpected(nil, 0); len(bad) > 0 {
		for i, b := range bad {
			if i < 5 {
				t.Errorf("%s failed after %v: %v", b.op, b.d, b.err)
			}
		}
		t.Fatalf("%d calls failed for a reason that is not a business outcome", len(bad))
	}
	by := l.stats.byOp(time.Time{}, time.Time{})
	for op, ds := range by {
		if p := percentileOf(ds, 0.95); p > 3*time.Second {
			t.Errorf("%s p95 = %v, want at most 3s", op, p)
		}
	}

	// What the load left behind: the rules of the control oracle, with the accounting of this run. CP-V1 reads the
	// version counters; CP-A1 reads the rows and the versions that were created and changed.
	counts := make([]oracle.Count, 0, 2*len(kinds))
	for _, c := range kinds {
		counts = append(counts,
			oracle.Count{Table: c.table, Before: before[c.kind].rows, Acknowledged: l.created[c.kind].Load()},
			oracle.Count{Table: c.versions, Before: before[c.kind].versions, Acknowledged: l.created[c.kind].Load() + l.changed[c.kind].Load()})
	}
	db := stdlib.OpenDBFromPool(s.Env.Admin)
	defer func() { _ = db.Close() }()
	// No reconciler runs in this test, so the outbox is not drained: CP-O1 is skipped.
	run.addOracle(oracle.Check(t, db, oracle.Scope{Account: l.account, Counts: counts, Skip: []string{"CP-O1"}}))
}
