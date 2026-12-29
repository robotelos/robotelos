//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package split_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/platformtest"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

var ctx = context.Background()

type rig struct {
	db     *platformtest.DataDB
	writer *releasestore.Writer
	router *split.Router
	acct   string
	agent  string
}

func newRig(t *testing.T) rig {
	t.Helper()
	db := platformtest.NewDataDB(t)
	w, err := releasestore.NewWriter(db.Writer)
	if err != nil {
		t.Fatal(err)
	}
	r, err := releasestore.NewReader(db.App)
	if err != nil {
		t.Fatal(err)
	}
	rt, err := split.NewRouter(r, db.App)
	if err != nil {
		t.Fatal(err)
	}
	return rig{db: db, writer: w, router: rt, acct: uuid.NewString(), agent: uuid.NewString()}
}

func (r rig) item(env string, gen int64, artifact string) fleet.Item {
	return fleet.Item{
		AccountID: r.acct, AgentID: r.agent, Environment: env, Generation: gen, State: "ACTIVE",
		ReleaseID: uuid.NewString(), Digest: fleet.ReleaseDigest([]byte(artifact)), SchemaVersion: 1, Artifact: artifact,
	}
}

func cand(artifact string, percent int, match string) *releasestore.Candidate {
	return &releasestore.Candidate{ReleaseID: uuid.NewString(), Digest: fleet.ReleaseDigest([]byte(artifact)), SchemaVersion: 1, Artifact: artifact, Percent: percent, Match: match}
}

func (r rig) route(t *testing.T, env, conversation string) split.Choice {
	t.Helper()
	c, err := r.router.Route(ctx, r.acct, r.agent, env, split.Conversation{ID: conversation})
	if err != nil {
		t.Fatalf("Route(%s): %v", conversation, err)
	}
	return c
}

func (r rig) pins(t *testing.T) int {
	t.Helper()
	var n int
	if err := r.db.Admin.QueryRow(ctx, `SELECT count(*) FROM conversation_releases WHERE account_id = $1`, r.acct).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAConversationKeepsItsReleaseAfterThePointerMoves(t *testing.T) {
	r := newRig(t)
	stable := r.item("dev", 1, `{"v":1}`)
	if err := r.writer.Activate(ctx, stable, cand(`{"v":2}`, 100, "")); err != nil {
		t.Fatal(err)
	}
	first := r.route(t, "dev", "conv-a")
	if first.Variant != split.Candidate || first.Release.Artifact != `{"v":2}` {
		t.Fatalf("first = %+v", first)
	}
	// The candidate becomes the stable release, then a newer one replaces that.
	if err := r.writer.Activate(ctx, r.item("dev", 2, `{"v":3}`), nil); err != nil {
		t.Fatal(err)
	}
	again := r.route(t, "dev", "conv-a")
	if again.Release.ReleaseID != first.Release.ReleaseID || again.Variant != split.Candidate || again.Release.Artifact != `{"v":2}` {
		t.Fatalf("after the pointer moved: %+v, want the first release", again)
	}
	if fresh := r.route(t, "dev", "conv-b"); fresh.Release.Artifact != `{"v":3}` || fresh.Variant != split.Stable {
		t.Fatalf("a new conversation = %+v, want the new stable release", fresh)
	}
}

func TestARollbackLeavesRunningConversationsOnTheirRelease(t *testing.T) {
	r := newRig(t)
	if err := r.writer.Activate(ctx, r.item("dev", 1, `{"v":1}`), cand(`{"v":2}`, 100, "")); err != nil {
		t.Fatal(err)
	}
	onCandidate := r.route(t, "dev", "conv-a")
	// Rollback: the same stable release again, no candidate, at a higher generation.
	if err := r.writer.Activate(ctx, r.item("dev", 2, `{"v":1}`), nil); err != nil {
		t.Fatal(err)
	}
	if got := r.route(t, "dev", "conv-a"); got.Release.ReleaseID != onCandidate.Release.ReleaseID || got.Variant != split.Candidate {
		t.Fatalf("running conversation moved: %+v", got)
	}
	if got := r.route(t, "dev", "conv-new"); got.Variant != split.Stable {
		t.Fatalf("new conversation after rollback = %+v", got)
	}
}

func TestAConversationKeepsItsReleaseWhenTheAgentIsStopped(t *testing.T) {
	r := newRig(t)
	it := r.item("dev", 1, `{"v":1}`)
	if err := r.writer.Load(ctx, it); err != nil {
		t.Fatal(err)
	}
	first := r.route(t, "dev", "conv-a")
	if err := r.writer.Unload(ctx, it.Key()); err != nil {
		t.Fatal(err)
	}
	if got := r.route(t, "dev", "conv-a"); got.Release.ReleaseID != first.Release.ReleaseID {
		t.Fatalf("a stopped agent changed a running conversation: %+v", got)
	}
	if _, err := r.router.Route(ctx, r.acct, r.agent, "dev", split.Conversation{ID: "conv-new"}); !errors.Is(err, releasestore.ErrNotActive) {
		t.Fatalf("a new conversation on a stopped agent: %v, want ErrNotActive", err)
	}
}

func TestStartingTheSameConversationOnManyNodesAtOnceGivesOneChoice(t *testing.T) {
	r := newRig(t)
	if err := r.writer.Activate(ctx, r.item("dev", 1, `{"v":1}`), cand(`{"v":2}`, 50, "")); err != nil {
		t.Fatal(err)
	}
	const nodes = 40
	got := make([]split.Choice, nodes)
	var wg sync.WaitGroup
	for i := range nodes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := r.router.Route(ctx, r.acct, r.agent, "dev", split.Conversation{ID: "contended"})
			if err != nil {
				t.Errorf("node %d: %v", i, err)
			}
			got[i] = c
		}()
	}
	wg.Wait()
	for i, c := range got {
		if c.Release.ReleaseID != got[0].Release.ReleaseID || c.Variant != got[0].Variant {
			t.Fatalf("node %d chose %+v, node 0 chose %+v", i, c, got[0])
		}
	}
	if n := r.pins(t); n != 1 {
		t.Fatalf("%d pins for one conversation", n)
	}
}

func TestTheShareOverRealConversationsIsCloseToThePercentage(t *testing.T) {
	r := newRig(t)
	if err := r.writer.Activate(ctx, r.item("dev", 1, `{"v":1}`), cand(`{"v":2}`, 20, "")); err != nil {
		t.Fatal(err)
	}
	cands := 0
	for i := range 500 {
		if r.route(t, "dev", fmt.Sprintf("conversation-%d", i)).Variant == split.Candidate {
			cands++
		}
	}
	if cands < 70 || cands > 130 { // 100 expected
		t.Fatalf("%d of 500 conversations on the candidate at 20%%", cands)
	}
	if n := r.pins(t); n != 500 {
		t.Fatalf("%d pins, want 500", n)
	}
}

func TestOnlyMatchingConversationsReachTheCandidate(t *testing.T) {
	r := newRig(t)
	if err := r.writer.Activate(ctx, r.item("dev", 1, `{"v":1}`), cand(`{"v":2}`, 100, "robotelos.io/channel=preview")); err != nil {
		t.Fatal(err)
	}
	pv, err := r.router.Route(ctx, r.acct, r.agent, "dev", split.Conversation{ID: "p", Attributes: split.Attributes{Channel: "preview"}})
	if err != nil || pv.Variant != split.Candidate {
		t.Fatalf("preview = %+v, %v", pv, err)
	}
	if web := r.route(t, "dev", "w"); web.Variant != split.Stable {
		t.Fatalf("a conversation without the attribute = %+v", web)
	}
}

func TestAccountsDoNotShareConversationsOrPins(t *testing.T) {
	r := newRig(t)
	other := uuid.NewString()
	for _, acct := range []string{r.acct, other} {
		it := r.item("dev", 1, fmt.Sprintf(`{"v":"%s"}`, acct))
		it.AccountID = acct
		if err := r.writer.Load(ctx, it); err != nil {
			t.Fatal(err)
		}
	}
	a := r.route(t, "dev", "same-id")
	b, err := r.router.Route(ctx, other, r.agent, "dev", split.Conversation{ID: "same-id"})
	if err != nil {
		t.Fatal(err)
	}
	if a.Release.AccountID == b.Release.AccountID || a.Release.Artifact == b.Release.Artifact {
		t.Fatalf("one conversation id served two accounts the same release: %+v %+v", a, b)
	}
	// The app role bound to one account cannot see another's pin.
	var seen int
	if err := r.db.App.QueryRow(ctx, `SELECT count(*) FROM conversation_releases`).Scan(&seen); err == nil && seen != 0 {
		t.Fatalf("an unbound connection saw %d pins", seen)
	}
}

func TestAnUnreadableMatchServesStableAndPinsIt(t *testing.T) {
	r := newRig(t)
	if err := r.writer.Activate(ctx, r.item("dev", 1, `{"v":1}`), cand(`{"v":2}`, 100, "team in (")); err != nil {
		t.Fatal(err)
	}
	c, err := r.router.Route(ctx, r.acct, r.agent, "dev", split.Conversation{ID: "c"})
	if err != nil || c.Variant != split.Stable {
		t.Fatalf("choice = %+v, %v; want the stable release served", c, err)
	}
}

func TestRoutingRefusesInvalidInputWithoutPinning(t *testing.T) {
	r := newRig(t)
	if err := r.writer.Load(ctx, r.item("dev", 1, `{"v":1}`)); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][3]string{"account": {"nope", r.agent, "dev"}, "agent": {r.acct, "nope", "dev"}, "environment": {r.acct, r.agent, ""}} {
		if _, err := r.router.Route(ctx, args[0], args[1], args[2], split.Conversation{ID: "c"}); err == nil {
			t.Errorf("bad %s accepted", name)
		}
	}
	if _, err := r.router.Route(ctx, r.acct, r.agent, "dev", split.Conversation{}); !errors.Is(err, split.ErrInvalidConversation) {
		t.Errorf("empty conversation: %v", err)
	}
	if n := r.pins(t); n != 0 {
		t.Fatalf("%d pins after refused requests", n)
	}
}

// ADR 0063 decision 1 (robotelos/robotelos#593): a conversation of a personal agent follows the eligible release. A new stable
// release and a rollback reach it at its next call, while an ordinary conversation started at the same time keeps its first pin.
// A stopped agent leaves it without a release, not on its old one.
func TestAConversationThatFollowsMovesWithThePointer(t *testing.T) {
	r := newRig(t)
	if err := r.writer.Activate(ctx, r.item("dev", 1, `{"v":1}`), nil); err != nil {
		t.Fatal(err)
	}
	follows := func() (split.Choice, error) {
		return r.router.Route(ctx, r.acct, r.agent, "dev", split.Conversation{ID: "assistant", Attributes: split.Attributes{Follows: true}})
	}
	first, err := follows()
	if err != nil || first.Release.Artifact != `{"v":1}` || !first.Follows {
		t.Fatalf("first = %+v, %v", first, err)
	}
	ordinary := r.route(t, "dev", "ordinary")
	fix := r.item("dev", 2, `{"v":2}`)
	if err := r.writer.Activate(ctx, fix, nil); err != nil {
		t.Fatal(err)
	}
	// A later call that does not say it follows still does: the pin says so.
	if got := r.route(t, "dev", "assistant"); got.Release.Artifact != `{"v":2}` || !got.Follows {
		t.Fatalf("after a new stable release: %+v, want the fix", got)
	}
	if got := r.route(t, "dev", "ordinary"); got.Release.ReleaseID != ordinary.Release.ReleaseID {
		t.Fatalf("an ordinary conversation moved: %+v", got)
	}
	if err := r.writer.Activate(ctx, r.item("dev", 3, `{"v":1}`), nil); err != nil {
		t.Fatal(err)
	}
	if got, err := follows(); err != nil || got.Release.Artifact != `{"v":1}` {
		t.Fatalf("after a rollback: %+v, %v", got, err)
	}
	var stored string
	if err := r.db.Admin.QueryRow(ctx, `SELECT release_id::text FROM conversation_releases WHERE account_id = $1 AND conversation_id = 'assistant'`, r.acct).Scan(&stored); err != nil || stored != first.Release.ReleaseID {
		t.Fatalf("the pin is %q, %v; want the first release, written once", stored, err)
	}
	if err := r.writer.Unload(ctx, fix.Key()); err != nil {
		t.Fatal(err)
	}
	if _, err := follows(); !errors.Is(err, releasestore.ErrNotActive) {
		t.Fatalf("on a stopped agent: %v, want ErrNotActive", err)
	}
}

// Many nodes starting a conversation that follows at once write one pin that follows, and all of them get the same choice.
func TestStartingAConversationThatFollowsOnManyNodesAtOnceGivesOneChoice(t *testing.T) {
	r := newRig(t)
	if err := r.writer.Activate(ctx, r.item("dev", 1, `{"v":1}`), cand(`{"v":2}`, 50, "")); err != nil {
		t.Fatal(err)
	}
	const nodes = 20
	got := make([]split.Choice, nodes)
	var wg sync.WaitGroup
	for i := range nodes {
		wg.Go(func() {
			c, err := r.router.Route(ctx, r.acct, r.agent, "dev", split.Conversation{ID: "contended", Attributes: split.Attributes{Follows: true}})
			if err != nil {
				t.Errorf("node %d: %v", i, err)
			}
			got[i] = c
		})
	}
	wg.Wait()
	for i, c := range got {
		if c.Release.ReleaseID != got[0].Release.ReleaseID || c.Variant != got[0].Variant || !c.Follows {
			t.Fatalf("node %d chose %+v, node 0 chose %+v", i, c, got[0])
		}
	}
	var follows int
	if err := r.db.Admin.QueryRow(ctx, `SELECT count(*) FILTER (WHERE follows) FROM conversation_releases WHERE account_id = $1`, r.acct).Scan(&follows); err != nil || follows != 1 || r.pins(t) != 1 {
		t.Fatalf("%d pins, %d of them follow (%v); want one that follows", r.pins(t), follows, err)
	}
}

// ADR 0063 decision 3: conversations of one cohort that follow, such as the segments of an assistant's conversation, run one
// variant on a real data database, and the share counts cohorts.
func TestTheConversationsOfACohortRunOneVariant(t *testing.T) {
	r := newRig(t)
	stable, first := r.item("dev", 1, `{"v":1}`), cand(`{"v":2}`, 30, "")
	if err := r.writer.Activate(ctx, stable, first); err != nil {
		t.Fatal(err)
	}
	const cohorts = 200
	onCandidate := 0
	for i := range cohorts {
		var first split.Variant
		for seg := range 2 {
			c, err := r.router.Route(ctx, r.acct, r.agent, "dev", split.Conversation{
				ID: fmt.Sprintf("assistant-%d-segment-%d", i, seg), Attributes: split.Attributes{Follows: true, Cohort: fmt.Sprintf("assistant-%d", i)},
			})
			if err != nil {
				t.Fatal(err)
			}
			if seg == 0 {
				first = c.Variant
			} else if c.Variant != first {
				t.Fatalf("assistant %d: the second segment runs %s, the first %s", i, c.Variant, first)
			}
		}
		if first == split.Candidate {
			onCandidate++
		}
	}
	if onCandidate < 40 || onCandidate > 80 {
		t.Fatalf("%d of %d assistants on a 30%% candidate", onCandidate, cohorts)
	}
	// Raising the share keeps every assistant on the candidate and adds more, at their next call.
	raised, c := stable, *first
	raised.Generation, c.Percent = 2, 60
	if err := r.writer.Activate(ctx, raised, &c); err != nil {
		t.Fatal(err)
	}
	stillOn := 0
	for i := range cohorts {
		got, err := r.router.Route(ctx, r.acct, r.agent, "dev", split.Conversation{
			ID: fmt.Sprintf("assistant-%d-segment-0", i), Attributes: split.Attributes{Cohort: fmt.Sprintf("assistant-%d", i)},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.Variant == split.Candidate {
			stillOn++
		}
		if split.Bucket(c.ReleaseID, fmt.Sprintf("assistant-%d", i)) < 30 && got.Variant != split.Candidate {
			t.Fatalf("assistant %d left the candidate when the share rose", i)
		}
	}
	if stillOn <= onCandidate {
		t.Fatalf("raising the share to 60%% left %d assistants on the candidate, %d before", stillOn, onCandidate)
	}
}
