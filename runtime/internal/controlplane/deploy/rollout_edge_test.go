//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy_test

import (
	"errors"
	"math"
	"strings"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
)

// Edge cases written to find bugs, not to describe the happy path.

// classified reports whether err is one of the errors a caller can act on. Anything else is an
// internal failure, which a user must never see for a mistake of their own.
func classified(err error) bool {
	for _, kind := range []error{core.ErrNotFound, core.ErrInvalid, core.ErrForbidden, core.ErrFailedPrecondition, core.ErrConflict} {
		if errors.Is(err, kind) {
			return true
		}
	}
	return false
}

func TestHostileIdentifiersAreRefusedAsTheCallersMistake(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	ctx := f.env.Ctx()
	ids := []string{"", "not-a-uuid", strings.Repeat("a", 5000), "' OR 1=1 --", "00000000-0000-0000-0000-000000000000", "../../etc/passwd", "a\x00b", "\xff\xfe"}
	envs := []string{"", "DEV", "dev ", "dev'; DROP TABLE agents; --", "dev\x00", strings.Repeat("e", 1000), "\xff"}
	label := func(s string) string {
		s = strings.ToValidUTF8(s, "?")
		if len(s) > 20 {
			s = s[:20]
		}
		return strings.ReplaceAll(s, "\x00", "NUL")
	}
	check := func(what string, err error) {
		t.Helper()
		if err == nil {
			t.Errorf("%s was accepted", what)
		} else if !classified(err) {
			t.Errorf("%s gave an unclassified (internal) error: %v", what, err)
		}
	}
	for _, id := range ids {
		_, err := f.deploy.ApplyRollout(ctx, f.developer, deploy.ApplyRolloutInput{AgentID: id, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(1)}})
		check("applying a rollout of the agent id "+label(id), err)
		_, err = f.deploy.GetRollout(ctx, f.reporter, id, "dev")
		check("reading the rollout of the agent id "+label(id), err)
		_, err = f.deploy.ListRolloutRevisions(ctx, f.reporter, id, "dev", 10)
		check("listing the revisions of the agent id "+label(id), err)
	}
	for _, env := range envs {
		_, err := f.deploy.ApplyRollout(ctx, f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: env, Spec: deploy.RolloutSpec{Version: ver(1)}})
		check("applying to the environment "+label(env), err)
		_, err = f.deploy.GetRollout(ctx, f.reporter, a.ID, env)
		check("reading the environment "+label(env), err)
	}
	for _, v := range []int{0, -1, math.MaxInt32 + 1, 1 << 40, math.MaxInt64} {
		_, err := f.deploy.ApplyRollout(ctx, f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: &v}})
		check("applying the version number "+strings.Repeat("#", 1), err)
	}
	for _, g := range []int64{-1, math.MaxInt64, math.MinInt64} {
		_, err := f.deploy.ApplyRollout(ctx, f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(1)}, ExpectedGeneration: &g})
		check("applying with the generation precondition", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM agent_rollouts`); n != 0 {
		t.Fatalf("%d rollouts after hostile input", n)
	}
}

func TestAnotherAccountCannotReachOrDecideThisAccountsRollouts(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	pending := f.applyProd(t, a, 1, nil)
	other := f.env.NewAccount()
	stranger := core.Actor{UserID: other.Owner.ID, AccountID: other.ID} // an owner, but of another account
	ctx := f.env.Ctx()

	if _, err := f.deploy.ApplyRollout(ctx, stranger, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(1)}}); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("applying a rollout of another account's agent = %v, want ErrNotFound", err)
	}
	if _, err := f.deploy.GetRollout(ctx, stranger, a.ID, "dev"); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("reading another account's rollout = %v, want ErrNotFound", err)
	}
	if _, err := f.deploy.ListRolloutRevisions(ctx, stranger, a.ID, "dev", 10); err != nil {
		if !errors.Is(err, core.ErrNotFound) {
			t.Errorf("listing another account's revisions = %v, want ErrNotFound or an empty list", err)
		}
	} else if revs, _ := f.deploy.ListRolloutRevisions(ctx, stranger, a.ID, "dev", 10); len(revs) != 0 {
		t.Errorf("another account saw %d revisions", len(revs))
	}
	for name, call := range map[string]func() error{
		"approving": func() error {
			_, err := f.deploy.ApprovePromotion(ctx, stranger, pending.Status.PendingPromotion, "x")
			return err
		},
		"rejecting": func() error {
			_, err := f.deploy.RejectPromotion(ctx, stranger, pending.Status.PendingPromotion, "x")
			return err
		},
		"cancelling": func() error {
			_, err := f.deploy.CancelPromotion(ctx, stranger, pending.Status.PendingPromotion)
			return err
		},
		"reading": func() error {
			_, err := f.deploy.GetPromotion(ctx, stranger, pending.Status.PendingPromotion)
			return err
		},
	} {
		if err := call(); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("%s another account's promotion = %v, want ErrNotFound", name, err)
		}
	}
	// The promotion is untouched.
	p, err := f.deploy.GetPromotion(ctx, f.reporter, pending.Status.PendingPromotion)
	if err != nil || p.State != deploy.PromotionAwaitingApproval {
		t.Fatalf("the promotion = %+v, %v; want it still awaiting approval", p, err)
	}
}

func TestEvidenceMustBeForThisReleaseInTheUpstreamEnvironmentAndNotFailedSince(t *testing.T) {
	f := newFixture(t)
	f.acct.EnableEnvironment("stg")
	a, _ := f.publish(t, "support")
	f.republish(t, a.ID, 0.3)
	f.apply(t, a, "dev", ver(1), gen(0))
	f.apply(t, a, "stg", ver(1), gen(0))
	record := func(version int, env string, passed bool) {
		t.Helper()
		if _, err := f.deploy.RecordEvaluation(f.env.Ctx(), f.developer, deploy.EvaluationInput{AgentID: a.ID, VersionNumber: version, Environment: env, Name: "regression", Passed: passed}); err != nil {
			t.Fatal(err)
		}
	}
	wantRefused := func(why string) {
		t.Helper()
		if _, err := f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "prod", Spec: deploy.RolloutSpec{Version: ver(1)}}); !errors.Is(err, core.ErrFailedPrecondition) {
			t.Fatalf("%s: err = %v, want ErrFailedPrecondition", why, err)
		}
	}

	record(1, "dev", true) // the wrong environment: stg is the upstream of prod
	wantRefused("evidence from dev while staging is on")
	record(2, "stg", true) // the wrong release
	wantRefused("evidence for another version")
	record(1, "stg", true)
	record(1, "stg", false) // it passed, then it failed: the latest word counts
	wantRefused("a failure after a pass")
	record(1, "stg", true)
	r, err := f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "prod", Spec: deploy.RolloutSpec{Version: ver(1)}})
	if err != nil || r.Status.PendingPromotion == "" {
		t.Fatalf("after a fresh pass: %+v, %v", r, err)
	}
}

func TestApprovingAfterTheEnvironmentMovedOnIsRefusedAndChangesNothing(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	f.republish(t, a.ID, 0.3)
	// Production runs version 1, then someone asks for version 2 and, meanwhile, production is stopped.
	first := f.applyProd(t, a, 1, nil)
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, first.Status.PendingPromotion, ""); err != nil {
		t.Fatal(err)
	}
	f.apply(t, a, "dev", ver(2), gen(1))
	if _, err := f.deploy.RecordEvaluation(f.env.Ctx(), f.developer, deploy.EvaluationInput{AgentID: a.ID, VersionNumber: 2, Environment: "dev", Name: "r", Passed: true}); err != nil {
		t.Fatal(err)
	}
	second := f.applyProd(t, a, 2, gen(1))
	stop, err := f.deploy.ApplyRollout(f.env.Ctx(), f.maintainer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "prod", Spec: deploy.RolloutSpec{Version: ver(1), Revoked: true}, ExpectedGeneration: gen(1)})
	if err != nil || stop.Generation != 2 {
		t.Fatalf("stopping production = %+v, %v", stop, err)
	}
	_, err = f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, second.Status.PendingPromotion, "late")
	if err == nil {
		t.Fatal("a promotion requested against generation 1 was approved after production moved to generation 2")
	}
	if !classified(err) {
		t.Fatalf("the refusal is an internal error: %v", err)
	}
	got, _ := f.deploy.GetRollout(f.env.Ctx(), f.reporter, a.ID, "prod")
	if got.Generation != 2 || got.Status.State != "REVOKED" {
		t.Fatalf("production = %+v, want it left stopped at generation 2", got)
	}
}

func TestADecidedPromotionCannotBeDecidedAgain(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	first := f.applyProd(t, a, 1, nil).Status.PendingPromotion
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, first, ""); err != nil {
		t.Fatal(err)
	}
	for name, call := range map[string]func() error{
		"approving twice":            func() error { _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, first, ""); return err },
		"rejecting an approved one":  func() error { _, err := f.deploy.RejectPromotion(f.env.Ctx(), f.maintainer, first, ""); return err },
		"cancelling an approved one": func() error { _, err := f.deploy.CancelPromotion(f.env.Ctx(), f.developer, first); return err },
	} {
		if err := call(); !errors.Is(err, core.ErrFailedPrecondition) {
			t.Errorf("%s = %v, want ErrFailedPrecondition", name, err)
		}
	}
	if n := f.env.Count(`SELECT count(*) FROM agent_rollout_revisions WHERE environment_name = 'prod'`); n != 1 {
		t.Fatalf("%d production revisions after repeated decisions, want 1", n)
	}
	if n := f.env.Count(`SELECT count(*) FROM promotion_approvals WHERE promotion_id = $1`, first); n != 1 {
		t.Fatalf("%d approval rows for one promotion, want 1", n)
	}
}

func TestOnlyTheRequesterCancelsAndASupersededPromotionCannotBeApproved(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	f.republish(t, a.ID, 0.3)
	req := f.applyProd(t, a, 1, nil).Status.PendingPromotion
	if _, err := f.deploy.CancelPromotion(f.env.Ctx(), f.maintainer, req); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a maintainer cancelling someone else's request = %v, want ErrForbidden", err)
	}
	// Supersede it with version 2.
	f.apply(t, a, "dev", ver(2), gen(1))
	if _, err := f.deploy.RecordEvaluation(f.env.Ctx(), f.developer, deploy.EvaluationInput{AgentID: a.ID, VersionNumber: 2, Environment: "dev", Name: "r", Passed: true}); err != nil {
		t.Fatal(err)
	}
	f.applyProd(t, a, 2, nil)
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, req, ""); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("approving a superseded promotion = %v, want ErrFailedPrecondition", err)
	}
	if _, err := f.deploy.GetRollout(f.env.Ctx(), f.reporter, a.ID, "prod"); err != nil {
		if errors.Is(err, core.ErrNotFound) {
			t.Fatal("the pending promotion for version 2 vanished")
		}
	}
}

func TestChangingYourMindBackAndForthLeavesOneWaitingPromotion(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	f.republish(t, a.ID, 0.3)
	// Evidence for both versions in dev, switching dev between them.
	f.apply(t, a, "dev", ver(2), gen(1))
	if _, err := f.deploy.RecordEvaluation(f.env.Ctx(), f.developer, deploy.EvaluationInput{AgentID: a.ID, VersionNumber: 2, Environment: "dev", Name: "r", Passed: true}); err != nil {
		t.Fatal(err)
	}
	f.apply(t, a, "dev", ver(1), nil)
	ask := func(version int) string {
		t.Helper()
		f.apply(t, a, "dev", ver(version), nil)
		return f.applyProd(t, a, version, nil).Status.PendingPromotion
	}
	p1 := ask(1)
	p2 := ask(2)
	p3 := ask(1)
	if p1 == p2 || p2 == p3 || p1 == p3 {
		t.Fatalf("each change of mind should be its own promotion: %s %s %s", p1, p2, p3)
	}
	if n := f.env.Count(`SELECT count(*) FROM promotion_requests WHERE state = 'awaiting_approval'`); n != 1 {
		t.Fatalf("%d promotions awaiting approval, want 1", n)
	}
	if n := f.env.Count(`SELECT count(*) FROM promotion_requests WHERE state = 'cancelled'`); n != 2 {
		t.Fatalf("%d cancelled promotions, want 2", n)
	}
	got, _ := f.deploy.GetRollout(f.env.Ctx(), f.reporter, a.ID, "prod")
	if got.Status.PendingPromotion != p3 {
		t.Fatalf("the waiting promotion is %s, want the latest %s", got.Status.PendingPromotion, p3)
	}
}

func TestConcurrentRequestsForProductionLeaveExactlyOneWaitingPromotion(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	const callers = 8
	var wg sync.WaitGroup
	ids := make([]string, callers)
	errs := make([]error, callers)
	for i := range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "prod", Spec: deploy.RolloutSpec{Version: ver(1)}})
			ids[i], errs[i] = r.Status.PendingPromotion, err
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("caller %d: %v", i, err)
		}
	}
	if n := f.env.Count(`SELECT count(*) FROM promotion_requests WHERE state = 'awaiting_approval'`); n != 1 {
		t.Fatalf("%d promotions awaiting approval after %d identical requests, want 1", n, callers)
	}
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("callers were given different promotions: %v", ids)
		}
	}
}

func TestConcurrentApprovalsOfOnePromotionApplyItOnce(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	id := f.applyProd(t, a, 1, nil).Status.PendingPromotion
	const callers = 6
	var wg sync.WaitGroup
	errs := make([]error, callers)
	for i := range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, id, "")
		}()
	}
	wg.Wait()
	wins := 0
	for _, err := range errs {
		switch {
		case err == nil:
			wins++
		case classified(err):
		default:
			t.Errorf("unclassified error: %v", err)
		}
	}
	if wins != 1 {
		t.Fatalf("%d of %d concurrent approvals succeeded, want 1", wins, callers)
	}
	if n := f.env.Count(`SELECT count(*) FROM agent_rollout_revisions WHERE environment_name = 'prod'`); n != 1 {
		t.Fatalf("%d production revisions, want 1", n)
	}
	if n := f.env.Count(`SELECT count(*) FROM promotion_approvals WHERE promotion_id = $1`, id); n != 1 {
		t.Fatalf("%d approvals recorded, want 1", n)
	}
}

func TestConcurrentRolloutsOfOneEnvironmentNeverLoseAGeneration(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	for i := range 3 {
		f.republish(t, a.ID, 0.1*float64(i+2))
	}
	f.apply(t, a, "dev", ver(1), gen(0))
	const callers = 12
	var wg sync.WaitGroup
	for i := range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(i%4 + 1)}})
			if err != nil {
				t.Errorf("caller %d: %v", i, err)
			}
		}()
	}
	wg.Wait()
	r, err := f.deploy.GetRollout(f.env.Ctx(), f.reporter, a.ID, "dev")
	if err != nil {
		t.Fatal(err)
	}
	revisions, _ := f.deploy.ListRolloutRevisions(f.env.Ctx(), f.reporter, a.ID, "dev", 100)
	if int64(len(revisions)) != r.Generation {
		t.Fatalf("%d revisions for generation %d: a generation is missing or doubled", len(revisions), r.Generation)
	}
	seen := map[int64]bool{}
	for _, rev := range revisions {
		if seen[rev.Generation] {
			t.Fatalf("generation %d appears twice", rev.Generation)
		}
		seen[rev.Generation] = true
	}
	if revisions[0].VersionNumber != *r.Spec.Version {
		t.Fatalf("the newest revision is version %d but the rollout says %d", revisions[0].VersionNumber, *r.Spec.Version)
	}
}
