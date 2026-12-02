//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy_test

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

// A desired-state change, its revision, its audit record and its outbox event are one transaction: when the last of
// them cannot be written, none of them is. The outbox write is made to fail by a trigger that exists in the test only.
func TestAChangeWhoseOutboxEventCannotBeWrittenLeavesNothingBehind(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	a, _ := f.publish(t, "support")
	f.apply(t, a, "dev", ver(1), gen(0)) // v1 is active at generation 1
	f.republish(t, a.ID, 0.3)

	count := func(q string) int64 { return platformtest.Value[int64](f.env, q, a.ID) }
	revisions := count(`SELECT count(*) FROM agent_rollout_revisions WHERE agent_id = $1`)
	audits := platformtest.Value[int64](f.env, `SELECT count(*) FROM audit_events WHERE account_id = $1`, f.acct.ID)
	events := platformtest.Value[int64](f.env, `SELECT count(*) FROM outbox_events WHERE account_id = $1`, f.acct.ID)

	f.env.Exec(`CREATE FUNCTION test_refuse_outbox() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'the outbox is unavailable'; END $$`)
	f.env.Exec(`CREATE TRIGGER test_refuse_outbox BEFORE INSERT ON outbox_events FOR EACH ROW EXECUTE FUNCTION test_refuse_outbox()`)
	_, err := f.deploy.ApplyRollout(ctx, f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(2)}, ExpectedGeneration: gen(1)})
	if err == nil {
		t.Fatal("a change was committed although its outbox event could not be written")
	}
	f.env.Exec(`DROP TRIGGER test_refuse_outbox ON outbox_events`)

	if g := count(`SELECT generation FROM agent_rollouts WHERE agent_id = $1 AND environment_name = 'dev'`); g != 1 {
		t.Fatalf("the generation moved to %d", g)
	}
	if got := count(`SELECT count(*) FROM agent_rollout_revisions WHERE agent_id = $1`); got != revisions {
		t.Fatalf("%d revisions, was %d: a revision outlived its change", got, revisions)
	}
	if got := platformtest.Value[int64](f.env, `SELECT count(*) FROM audit_events WHERE account_id = $1`, f.acct.ID); got != audits {
		t.Fatalf("%d audit records, was %d: an audit record outlived its change", got, audits)
	}
	if got := platformtest.Value[int64](f.env, `SELECT count(*) FROM outbox_events WHERE account_id = $1`, f.acct.ID); got != events {
		t.Fatalf("%d outbox events, was %d", got, events)
	}
	// With the fault gone the same change goes through, as generation 2.
	r, err := f.deploy.ApplyRollout(ctx, f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(2)}, ExpectedGeneration: gen(1)})
	if err != nil || r.Generation != 2 {
		t.Fatalf("retry = %+v, %v, want generation 2", r, err)
	}
}
