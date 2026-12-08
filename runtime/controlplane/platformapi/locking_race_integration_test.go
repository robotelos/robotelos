//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"google.golang.org/grpc/codes"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/platformtest/oracle"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

const (
	// raceCallers stays below the 8 connections of a role's pool, so that every caller can wait in the database at once.
	raceCallers = 6
	// raceCallTimeout ends a call that waits on a lock nobody gives back.
	raceCallTimeout = 30 * time.Second
	// barrierTimeout is how long the callers get to reach the lock. It is shorter than raceCallTimeout, so that a caller
	// that never waits fails the test for that reason and not for a timeout of its call.
	barrierTimeout = 20 * time.Second
)

// raceClass is how callers that all name the current version may end.
type raceClass int

const (
	// oneVersion: the operation moves the version, so one caller wins, the others are ABORTED, and the version is one
	// higher.
	oneVersion raceClass = iota + 1
	// noVersion: the operation does not move the version (a rename of a model, MCP server or agent, where concurrent renames
	// are last write wins by design, and archive and unarchive), so every caller succeeds.
	noVersion
	// oneDeletion: one caller deletes, the others are NOT_FOUND or ABORTED.
	oneDeletion
)

// raceCall is the request of caller i, naming version v.
type raceCall func(i, v int) (int, map[string]any)

// racePrepare may replace the call of the lockOp and may add a check of the end state (nil: none). It runs on the test
// goroutine, before the race, and so does the check, after it.
type racePrepare func(t *testing.T, a *api, id string, call raceCall) (raceCall, func(*testing.T))

type lockRace struct {
	class raceClass
	// table holds the row the operation locks, which the test holds while the callers arrive. A binding operation locks
	// the row of its server first.
	table   string
	prepare racePrepare
}

// lockRaces classifies every operation of lockedRequests.
var lockRaces = map[string]lockRace{
	"model update":                 {class: noVersion, table: "ai_models", prepare: renameTheModel},
	"model archive":                {class: noVersion, table: "ai_models", prepare: storedOnce("ai_models", "NOT is_active", "model.archive", "model.archived", "modelId")},
	"model unarchive":              {class: noVersion, table: "ai_models", prepare: storedOnce("ai_models", "is_active", "model.unarchive", "model.unarchived", "modelId")},
	"model delete":                 {class: oneDeletion, table: "ai_models"},
	"prompt update":                {class: oneVersion, table: "prompts"},
	"prompt delete":                {class: oneDeletion, table: "prompts"},
	"skill update":                 {class: oneVersion, table: "skills"},
	"skill delete":                 {class: oneDeletion, table: "skills"},
	"MCP server update":            {class: noVersion, table: "mcp_servers", prepare: renameTheServer},
	"MCP server archive":           {class: noVersion, table: "mcp_servers", prepare: storedOnce("mcp_servers", "archived_at IS NOT NULL", "mcp_server.archive", "mcp_server.archived", "serverId")},
	"MCP server unarchive":         {class: noVersion, table: "mcp_servers", prepare: storedOnce("mcp_servers", "archived_at IS NULL", "mcp_server.unarchive", "mcp_server.unarchived", "serverId")},
	"MCP server delete":            {class: oneDeletion, table: "mcp_servers"},
	"MCP binding update":           {class: oneVersion, table: "mcp_servers"},
	"MCP binding delete":           {class: oneDeletion, table: "mcp_servers"},
	"persona update":               {class: oneVersion, table: "personas"},
	"persona delete":               {class: oneDeletion, table: "personas"},
	"mock user update":             {class: oneVersion, table: "mock_users"},
	"mock user delete":             {class: oneDeletion, table: "mock_users"},
	"channel update":               {class: oneVersion, table: "workspace_channels"},
	"channel delete":               {class: oneDeletion, table: "workspace_channels"},
	"agent update":                 {class: noVersion, table: "agents", prepare: updateTheAgent},
	"agent delete":                 {class: oneDeletion, table: "agents"},
	"environment promotion policy": {class: oneVersion, table: "environments", prepare: changeThePolicy},
	"environment enabled":          {class: oneVersion, table: "environments", prepare: switchTheEnvironment},
}

// contentRaces change what a version pins, for the two updates whose call in lockRaces only renames.
var contentRaces = map[string]lockRace{
	"model update": {class: oneVersion, table: "ai_models", prepare: func(t *testing.T, a *api, id string, _ raceCall) (raceCall, func(*testing.T)) {
		return func(_, v int) (int, map[string]any) {
			return a.rest(t, "PUT", "/api/v1/accounts/"+a.tn.Account.ID+"/models/"+id, a.tn.Owner.UserID, withBody(map[string]any{"spec": map[string]any{
				"name": uniqueName("gpt"), "provider": "openai", "providerModelId": "gpt-4.1-mini", "authStrategy": "api_key", "capabilities": []string{"vision"},
			}}, &v, false))
		}, nil
	}},
	"MCP server update": {class: oneVersion, table: "mcp_servers", prepare: func(t *testing.T, a *api, id string, _ raceCall) (raceCall, func(*testing.T)) {
		return func(_, v int) (int, map[string]any) {
			return a.rest(t, "PUT", "/api/v1/accounts/"+a.tn.Account.ID+"/mcp-servers/"+id, a.tn.Owner.UserID,
				withBody(map[string]any{"spec": map[string]any{"name": uniqueName("mock"), "transport": "sse"}}, &v, false))
		}, nil
	}},
}

// renamed has every caller send a name of its own. Which one is last is not defined; the stored name is one of them.
func renamed(t *testing.T, a *api, id, table, path string, body func(name string) map[string]any) (raceCall, func(*testing.T)) {
	t.Helper()
	names := make([]string, raceCallers)
	for i := range names {
		names[i] = uniqueName("renamed")
	}
	call := func(i, v int) (int, map[string]any) {
		return a.rest(t, "PUT", "/api/v1/accounts/"+a.tn.Account.ID+path+id, a.tn.Owner.UserID, withBody(body(names[i]), &v, false))
	}
	return call, func(t *testing.T) {
		t.Helper()
		if got := platformtest.Value[string](a.s.Env, `SELECT name FROM `+table+` WHERE id = $1`, id); !slices.Contains(names, got) {
			t.Errorf("the stored name is %q, want one of %v", got, names)
		}
	}
}

func renameTheModel(t *testing.T, a *api, id string, _ raceCall) (raceCall, func(*testing.T)) {
	t.Helper()
	return renamed(t, a, id, "ai_models", "/models/", func(name string) map[string]any {
		return map[string]any{"spec": map[string]any{"name": name, "provider": "openai", "providerModelId": "gpt-4.1", "authStrategy": "api_key", "capabilities": []string{"vision"}}}
	})
}

func renameTheServer(t *testing.T, a *api, id string, _ raceCall) (raceCall, func(*testing.T)) {
	t.Helper()
	return renamed(t, a, id, "mcp_servers", "/mcp-servers/", func(name string) map[string]any {
		return map[string]any{"spec": map[string]any{"name": name, "transport": "streamable_http"}}
	})
}

// updateTheAgent races updates of the description: the name of an agent never changes, so every caller sends the stored one.
func updateTheAgent(t *testing.T, a *api, id string, _ raceCall) (raceCall, func(*testing.T)) {
	t.Helper()
	name := platformtest.Value[string](a.s.Env, `SELECT name FROM agents WHERE id = $1`, id)
	descriptions := make([]string, raceCallers)
	for i := range descriptions {
		descriptions[i] = uniqueName("described")
	}
	call := func(i, v int) (int, map[string]any) {
		return a.rest(t, "PUT", "/api/v1/accounts/"+a.tn.Account.ID+"/agents/"+id, a.tn.Owner.UserID,
			withBody(map[string]any{"name": name, "description": descriptions[i]}, &v, false))
	}
	return call, func(t *testing.T) {
		t.Helper()
		if got := platformtest.Value[string](a.s.Env, `SELECT description FROM agents WHERE id = $1`, id); !slices.Contains(descriptions, got) {
			t.Errorf("the stored description is %q, want one of %v", got, descriptions)
		}
		if got := platformtest.Value[string](a.s.Env, `SELECT name FROM agents WHERE id = $1`, id); got != name {
			t.Errorf("the name became %q, want %q", got, name)
		}
	}
}

// storedOnce checks an archive or unarchive: the row is flipped, and only one caller changed it. The others see the
// new state behind the row lock and return without writing, so there is one audit row and one outbox event.
func storedOnce(table, flipped, action, event, key string) racePrepare {
	return func(t *testing.T, a *api, id string, call raceCall) (raceCall, func(*testing.T)) {
		t.Helper()
		row := `SELECT count(*) FROM ` + table + ` WHERE id = $1 AND ` + flipped
		if n := a.s.Env.Count(row, id); n != 0 {
			t.Fatalf("before the race the row is already %s", flipped)
		}
		return call, func(t *testing.T) {
			t.Helper()
			if n := a.s.Env.Count(row, id); n != 1 {
				t.Errorf("after the race the row is not %s", flipped)
			}
			if n := a.s.Env.Count(`SELECT count(*) FROM audit_events WHERE account_id = $1 AND resource_id = $2 AND action = $3`, a.tn.Account.ID, id, action); n != 1 {
				t.Errorf("%d audit rows %s, want 1", n, action)
			}
			if n := a.s.Env.Count(`SELECT count(*) FROM outbox_events WHERE account_id = $1 AND payload->>'`+key+`' = $2 AND event_type = $3`, a.tn.Account.ID, id, event); n != 1 {
				t.Errorf("%d outbox events %s, want 1", n, event)
			}
		}
	}
}

// storedEnvironment reads one environment of the account as it is stored.
func storedEnvironment(t *testing.T, a *api, name string) map[string]any {
	t.Helper()
	status, out := a.rest(t, "GET", "/api/v1/accounts/"+a.tn.Account.ID+"/environments", a.tn.Owner.UserID, nil)
	if status != http.StatusOK {
		t.Fatalf("list environments = %d %v", status, out)
	}
	for _, e := range out["environments"].([]any) {
		if env := e.(map[string]any); env["name"] == name {
			return env
		}
	}
	t.Fatalf("environment %s is not in %v", name, out)
	return nil
}

// changeThePolicy has every caller store the same number of approvals, one that is not the stored one.
func changeThePolicy(t *testing.T, a *api, name string, _ raceCall) (raceCall, func(*testing.T)) {
	t.Helper()
	stored, _ := storedEnvironment(t, a, name)["promotionMinApprovals"].(float64)
	approvals := int(stored)%5 + 1
	return func(_, v int) (int, map[string]any) {
		policy := map[string]any{"requireApproval": true, "approverRoles": []string{"owner"}, "minApprovals": approvals, "progressDeadlineSeconds": 60}
		return a.rest(t, "PUT", "/api/v1/accounts/"+a.tn.Account.ID+"/environments/"+name+"/promotion-policy", a.tn.Owner.UserID,
			withBody(map[string]any{"policy": policy}, &v, false))
	}, nil
}

// switchTheEnvironment has every caller store the opposite of the stored value.
func switchTheEnvironment(t *testing.T, a *api, name string, _ raceCall) (raceCall, func(*testing.T)) {
	t.Helper()
	enabled, _ := storedEnvironment(t, a, name)["enabled"].(bool)
	return func(_, v int) (int, map[string]any) {
		return a.rest(t, "PATCH", "/api/v1/accounts/"+a.tn.Account.ID+"/environments/"+name, a.tn.Owner.UserID,
			withBody(map[string]any{"enabled": !enabled}, &v, false))
	}, nil
}

// behindTheLock makes the callers overlap: an administrator's transaction takes the lock, the n callers start, and the
// lock is given back only when all of them wait for it, directly or behind one another. A test in which they never
// all wait fails.
func behindTheLock(t *testing.T, a *api, n int, call func(i int), lock string, args ...any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), raceCallTimeout)
	defer cancel()
	// The holder and the polling take two of the connections of the admin pool.
	holder, err := a.s.Env.Admin.Begin(ctx)
	if err != nil {
		t.Fatalf("begin the holder of the lock: %v", err)
	}
	defer func() { _ = holder.Rollback(context.Background()) }()
	if tag, err := holder.Exec(ctx, lock, args...); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("take the lock %q: %d rows, %v", lock, tag.RowsAffected(), err)
	}
	var pid int32
	if err := holder.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatalf("read the pid of the holder: %v", err)
	}

	var callers sync.WaitGroup
	var returned atomic.Int32
	for i := range n {
		callers.Add(1)
		go func() {
			defer callers.Done()
			defer returned.Add(1)
			call(i)
		}()
	}

	var waiting int64
	for deadline := time.Now().Add(barrierTimeout); ; time.Sleep(10 * time.Millisecond) {
		// A second waiter for a row queues behind the first and not behind the holder, hence the recursion.
		waiting = a.s.Env.Count(`WITH RECURSIVE blocked(pid) AS (
				SELECT pid FROM pg_stat_activity WHERE $1::int = ANY(pg_blocking_pids(pid))
				UNION
				SELECT s.pid FROM pg_stat_activity s JOIN blocked b ON b.pid = ANY(pg_blocking_pids(s.pid))
			) SELECT count(*) FROM blocked`, pid)
		if waiting == int64(n) || int(returned.Load()) == n || time.Now().After(deadline) {
			break
		}
	}
	early := returned.Load()
	if err := holder.Rollback(ctx); err != nil {
		t.Errorf("give the lock back: %v", err)
	}
	callers.Wait()
	if waiting != int64(n) {
		t.Fatalf("%d of %d callers waited for the lock (%d had returned while it was held)", waiting, n, early)
	}
}

func raceOnOneVersion(t *testing.T, a *api, op lockOp, race lockRace) {
	t.Helper()
	id, current := op.create(t, a)
	call := raceCall(func(_, v int) (int, map[string]any) { return op.call(t, a, id, &v, false) })
	var endState func(*testing.T)
	if race.prepare != nil {
		call, endState = race.prepare(t, a, id, call)
	}
	if race.class == noVersion && endState == nil {
		t.Fatal("an operation that every caller wins needs a check of the end state")
	}
	if status, version := op.read(t, a, id); status != http.StatusOK || version != current {
		t.Fatalf("before the race: GET = %d at version %d, want 200 at version %d", status, version, current)
	}
	statuses := make([]int, raceCallers)
	answers := make([]map[string]any, raceCallers)
	key := "id"
	if race.table == "environments" {
		key = "environment_name"
	}
	behindTheLock(t, a, raceCallers, func(i int) { statuses[i], answers[i] = call(i, current) },
		`SELECT 1 FROM `+race.table+` WHERE account_id = $1 AND `+key+` = $2 FOR UPDATE`, a.tn.Account.ID, id)

	// grpcCode is the code in the body of a refusal: 409 alone does not tell ABORTED from ALREADY_EXISTS.
	grpcCode := func(i int) codes.Code {
		c, _ := answers[i]["code"].(float64)
		return codes.Code(c)
	}
	won := 0
	for i, status := range statuses {
		if status == http.StatusOK {
			won++
			continue
		}
		switch race.class {
		case oneVersion:
			if status != http.StatusConflict || grpcCode(i) != codes.Aborted {
				t.Errorf("caller %d = %d %v, want 409 ABORTED", i, status, answers[i])
			} else if got := currentVersionOf(answers[i]); got != strconv.Itoa(current+1) {
				t.Errorf("caller %d: the error names current version %q, want %d: %v", i, got, current+1, answers[i])
			}
		case oneDeletion:
			notFound := status == http.StatusNotFound && grpcCode(i) == codes.NotFound
			aborted := status == http.StatusConflict && grpcCode(i) == codes.Aborted
			if !notFound && !aborted {
				t.Errorf("caller %d = %d %v, want NOT_FOUND or ABORTED", i, status, answers[i])
			}
		case noVersion:
			t.Errorf("caller %d = %d %v, want 200", i, status, answers[i])
		}
	}
	wantWon, wantStatus, wantVersion := 1, http.StatusOK, current
	switch race.class {
	case oneVersion:
		wantVersion = current + 1
	case noVersion:
		wantWon = raceCallers
	case oneDeletion:
		wantStatus, wantVersion = http.StatusNotFound, 0
	}
	if won != wantWon {
		t.Errorf("%d of %d callers succeeded, want %d: %v", won, raceCallers, wantWon, statuses)
	}
	if status, version := op.read(t, a, id); status != wantStatus || version != wantVersion {
		t.Errorf("after the race: GET = %d at version %d, want %d at version %d", status, version, wantStatus, wantVersion)
	}
	if endState != nil {
		endState(t)
	}
}

// currentVersionOf is the current_version in the ErrorInfo of a version conflict.
func currentVersionOf(answer map[string]any) string {
	details, _ := answer["details"].([]any)
	for _, d := range details {
		info, _ := d.(map[string]any)
		if info["reason"] == "VERSION_CONFLICT" {
			metadata, _ := info["metadata"].(map[string]any)
			return fmt.Sprint(metadata["current_version"])
		}
	}
	return ""
}

// withCallTimeout bounds every request through the gateway, and with it the gRPC call and the transaction behind it.
func withCallTimeout(a *api) {
	next := a.gateway
	a.gateway = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), raceCallTimeout)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// checkControlOracle applies the rules of the control database to the account. No reconciler runs, so the outbox is
// not drained (CP-O1).
func checkControlOracle(t *testing.T, a *api) {
	t.Helper()
	db := stdlib.OpenDBFromPool(a.s.Env.Admin)
	defer func() { _ = db.Close() }()
	oracle.Check(t, db, oracle.Scope{Account: a.tn.Account.ID, Skip: []string{"CP-O1"}})
}

// The plan (stress-test-plan.md, section 6 B) asks for 8 callers, through gRPC and REST, and one winner on every
// locked operation. This test differs:
//   - 6 callers: all of them wait for the lock inside a transaction, so each holds a connection of the pool of 8.
//   - REST only: the table of lockOps has REST calls. The gateway forwards them to the gRPC server, so the gRPC
//     interceptors and services run, but no gRPC client sends these requests.
//   - Three classes, not one winner everywhere: a rename, an archive and an unarchive do not move the version, so no
//     caller is stale and all succeed; after a deletion there is no version, and the others may be NOT_FOUND.
func TestOfSixCallersOnOneVersionEveryLockedOperationEndsAsItsClassSays(t *testing.T) {
	a := newAPI(t)
	withCallTimeout(a)
	ops := map[string]lockOp{}
	for _, op := range lockOps() {
		ops[op.name] = op
	}
	listed := map[string]bool{}
	for message, name := range lockedRequests {
		listed[name] = true
		race, classified := lockRaces[name]
		if !classified || race.class == 0 {
			t.Errorf("%s: the operation %q has no class in lockRaces", message, name)
			continue
		}
		op, ok := ops[name]
		if !ok {
			t.Errorf("%s: the operation %q is not in lockOps", message, name)
			continue
		}
		t.Run(name, func(t *testing.T) { raceOnOneVersion(t, a, op, race) })
	}
	for name := range lockRaces {
		if !listed[name] {
			t.Errorf("lockRaces classifies %q, which no request of lockedRequests names", name)
		}
	}
	for name, race := range contentRaces {
		t.Run(name+" of the content", func(t *testing.T) { raceOnOneVersion(t, a, ops[name], race) })
	}
	// CP-V1: the counter of every versioned row still equals the number of its version rows.
	checkControlOracle(t, a)
}

func TestConcurrentDeployRollbackAndRevokeOnOneGenerationLetOneWin(t *testing.T) {
	const callers = 12
	a := newAPI(t, platformtest.WithMaxConns(callers+4))
	account, owner := a.tn.Account.ID, a.tn.Owner.UserID
	agent, _ := a.s.Publish(t, a.tn, "support")
	// Version 1 is what a rollback returns to and version 2 is deployed. Each deploy caller names a version of its own
	// (3 to 6): a deploy of the release that is already active is answered with success and changes nothing.
	for v := 2; v <= 2+callers/3; v++ {
		a.s.Republish(t, a.tn, agent.ID, float64(v)/10)
	}
	for generation, version := range []int32{1, 2} {
		if _, err := a.deploys.DeployAgentRelease(as(owner), &controlplanev1.DeployAgentReleaseRequest{
			AccountId: account, AgentId: agent.ID, Environment: "dev", Version: version, ExpectedGeneration: int64(generation),
		}); err != nil {
			t.Fatalf("deploy version %d: %v", version, err)
		}
	}
	// Both were observed healthy, so a rollback has a known-good release whichever release is active when it looks.
	a.s.Env.Exec(`UPDATE agent_rollout_revisions SET status = 'completed' WHERE agent_id = $1`, agent.ID)

	errs := make([]error, callers)
	kinds := [3]string{"deploy", "rollback", "revoke"}
	// Each of the three takes the advisory lock of the agent and environment before it reads the generation.
	behindTheLock(t, a, callers, func(i int) {
		ctx, cancel := context.WithTimeout(as(owner), raceCallTimeout)
		defer cancel()
		switch kinds[i%3] {
		case "deploy":
			_, errs[i] = a.deploys.DeployAgentRelease(ctx, &controlplanev1.DeployAgentReleaseRequest{AccountId: account, AgentId: agent.ID, Environment: "dev", Version: int32(3 + i/3), ExpectedGeneration: 2})
		case "rollback":
			_, errs[i] = a.deploys.RollbackDeployment(ctx, &controlplanev1.RollbackDeploymentRequest{AccountId: account, AgentId: agent.ID, Environment: "dev", ExpectedGeneration: 2})
		case "revoke":
			_, errs[i] = a.rollouts.RevokeAgentRollout(ctx, &controlplanev1.RevokeAgentRolloutRequest{AccountId: account, AgentId: agent.ID, Environment: "dev", ExpectedGeneration: ptr(int64(2))})
		}
	}, `SELECT pg_advisory_xact_lock(hashtextextended($1 || ':' || $2, 0))`, agent.ID, a.tn.Account.EnvironmentID("dev"))

	var winners []string
	winner := 0
	for i, err := range errs {
		switch {
		case err == nil:
			winners = append(winners, kinds[i%3])
			winner = i
		case code(err) != codes.Aborted:
			t.Errorf("caller %d (%s) = %v, want ABORTED", i, kinds[i%3], err)
		}
	}
	if len(winners) != 1 {
		t.Fatalf("the winners are %v, want exactly one", winners)
	}
	t.Logf("the winner is %v", winners)
	if n := a.s.Env.Count(`SELECT count(*) FROM agent_rollout_revisions WHERE agent_id = $1`, agent.ID); n != 3 {
		t.Errorf("%d revisions are stored, want 3", n)
	}
	if g := a.s.Env.Count(`SELECT generation FROM agent_rollouts WHERE agent_id = $1`, agent.ID); g != 3 {
		t.Errorf("the generation is %d, want 3", g)
	}
	// The winner's request is what is stored: a deploy activates its own version, a rollback returns to version 1, and a
	// revoke keeps version 2 and stops serving it.
	kind := kinds[winner%3]
	version, state := 3+winner/3, "ACTIVE"
	switch kind {
	case "rollback":
		version = 1
	case "revoke":
		version, state = 2, "REVOKED"
	}
	if n := a.s.Env.Count(`SELECT count(*) FROM agent_rollouts r JOIN agent_versions v ON v.id = r.agent_version_id
		WHERE r.agent_id = $1 AND v.version = $2 AND r.state = $3`, agent.ID, version, state); n != 1 {
		t.Errorf("after a %s won, version %d is not the one that is %s", kind, version, state)
	}
	if n := a.s.Env.Count(`SELECT count(*) FROM agent_rollout_revisions d JOIN agent_rollouts r
			ON r.agent_id = d.agent_id AND r.environment_id = d.environment_id AND r.release_id = d.release_id AND r.agent_version_id = d.agent_version_id
		WHERE d.agent_id = $1 AND d.generation = 3 AND d.kind = $2`, agent.ID, kind); n != 1 {
		t.Errorf("%d revisions of kind %s at generation 3 name the active release, want 1", n, kind)
	}
	// CP-G1 and CP-G2, with the other rules.
	checkControlOracle(t, a)
}
