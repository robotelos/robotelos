<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Design: delete the rollout of an agent in one environment (undeploy)

> Status: TARGET | 2026-12-15 | Built: revoke (#62, PR #89). Delete: not built. The live kind check (gate, section 3) ran on 2026-12-15 with partial answers; the build still waits for the decisions left to the build design (section 3, "Result of the live kind check")

Status line of 2026-12-04, kept as "Status when written": PROPOSED for the delete part; the explicit revoke (section 4, issue #62) is BUILT in this change: field `revoked`, apply rules, `RevokeAgentRollout`, CLI `revoke rollout`, MCP tool `revoke_agent_rollout` and the UI action "Stop serving" (not yet merged). Rollout delete is not built. Owner decisions taken 2026-12-04 (section 7). Facts below were read from `main` at 8a75b267; items marked UNKNOWN were not verified.

Update 2026-12-15: the revoke is merged (PR #89, commit f180aefd, an ancestor of `main` at 8f708137). The delete part (issue #63) is decided by the owner on 2026-12-15 (section 7, decisions 5 to 11) and is TARGET. It is gated: it is not built before the live kind check of section 3. The 2026-12-15 facts were read from `main` at 8f708137.

## 1. Why

Until issue #62, stopping an agent in an environment worked like this: applying the rollout with no `spec.version` sets the state `REVOKED`, bumps the generation, and the gateway stops serving the agent (ADR 0018, decision 4; checked on a live kind install on 2026-12-03, the call returned 200). That is "scale to zero", not "undeploy": the row of `agent_rollouts` stays, its revisions in `agent_rollout_revisions` stay, and both point at the agent's releases with `ON DELETE RESTRICT`. So `DeleteAgent` is refused for ever ("a rollout, a deployment or a promotion of this agent ... still uses one of its releases: remove it first"), and so are the prompt and the model the release uses. There is no way to remove a rollout through the Control API.

How comparable tools do it: in Argo Rollouts the rollout owns its history (ReplicaSets) and deleting the rollout garbage-collects it; in Argo CD deleting an Application with the cascade finalizer deletes what it manages. The history belongs to the object, and the lasting record lives elsewhere (Git, events). This design follows that: deleting a rollout removes its revisions and observations, and the audit record stays.

The immediate user is the install test, which creates an agent, a model and a prompt on every run and cannot remove them.

## 2. Proposal

One new operation, `DeleteAgentRollout`, on the service `AgentRollouts`:

- Route: `DELETE /api/v1/accounts/{account_id}/agents/{agent_id}/environments/{environment}/rollout`.
- Allowed only when the rollout is `REVOKED`. A rollout that serves (`ACTIVE`, including a canary in progress) is refused with `FAILED_PRECONDITION` and the text "revoke the rollout first". Deleting never stops a running agent; revoke does.
- `expected_generation` optional, as in apply: a rollout that has moved on is `ABORTED` (VERSION_CONFLICT). No `force` (nothing to override: the state check is the guard).
- Idempotent: deleting a rollout that does not exist returns `NOT_FOUND`, as `GetAgentRollout` does. The CLI and the test treat `NOT_FOUND` after a delete as done.
- Permission: `PermDeploymentsManage`, the same as a revoke (the heavier action).
- In one transaction: delete the rows of `agent_rollout_observations`, `agent_rollout_connections` (added 2026-12-15) and `agent_rollout_revisions` of this agent and environment, then the row of `agent_rollouts`; write an outbox event and an audit record (the 2026-12-04 proposal named them `rollout.deleted` and `rollout.delete`; superseded on 2026-12-15 by decision 9 in section 7: the build design fixes the names) with the agent, the environment, the last generation and the version it last served. The audit record and the event are the lasting trace.
- Promotions: `promotion_requests` reference releases of the agent too. A promotion that names a release of this agent in this environment's pipeline is not touched by deleting a rollout. `DeleteAgent` keeps refusing while a promotion request exists. Deleting promotions is not part of this slice (section 6).
- `DeleteAgent` is unchanged. After the rollout rows of every environment are gone, and no promotion names the agent, `DeleteAgent` already deletes releases and versions (lifecycle.go:230-242). Prompts and models are freed once no release names them.

### What changes in the data rules

`db/AGENTS.md` (lines 19-22) forbids deleting data except the ADR 0031 purge and the revision retention, and the ADR names rollout history as retention-only. This design needs an exception for the rows of one rollout, deleted only while `REVOKED`, with the audit record as the trace. It also needs grants: `robotelos_app` has no `DELETE` on `agent_rollouts` today (grants were read only in part, so this is UNKNOWN for `agent_rollout_revisions` and the observations beyond the retention and fleet grants). The migration adds the narrowest grant that works and a pgTAP test that proves a role without it cannot delete. The ADR change: ADR 0018 gets a decision "a revoked rollout can be deleted with its history", ADR 0031 gets a line that this is not the purge.

#### Update 2026-12-15: the rows, the grants and the policies (read on `main` at 8f708137)

The owner granted the exception on 2026-12-15 (section 7, decision 5). It is recorded in `db/AGENTS.md`, ADR 0018 and ADR 0031.

- **Rows deleted.** All rows of the one rollout (account, agent, environment), in one transaction:
  - the row of `agent_rollouts`;
  - every row of `agent_rollout_revisions`, also a revision that a promotion names. `promotion_requests.deployment_id` has no foreign key (`db/control/migrations/20261117100001_control_plane_resources.sql:664`), so the delete is not refused by the database; the promotion keeps an id that no longer resolves. Today the reconciler never deletes such a revision (`runtime/controlplane/internal/reconcile/reconcile.go:119`, `NOT EXISTS (... p.deployment_id = d.id)` in `PruneRevisions`). The build must reconcile the two rules and test what a promotion shows after its revision is gone.
  - every row of `agent_rollout_observations`;
  - every row of `agent_rollout_connections` (`db/control/migrations/20261118380000_deployment_connections.sql:12-36`). Its primary key is `(account_id, agent_id, environment_id, generation, slot, server_id)` and holds no rollout id. A rollout applied again under the same agent and environment starts at generation 1 again (`runtime/controlplane/deploy/deploy.go:398`, column default `generation ... DEFAULT 1`), so leftover rows would collide on that key.
- **Grants.** The Control API runs as `robotelos_app` (`runtime/controlplane/deploy/deploy.go:34-35`). That role has no `DELETE` on any of the four tables today:
  - `agent_rollouts` (created as `active_agent_versions`): `SELECT, INSERT, UPDATE` (`20261117100001_control_plane_resources.sql:922`);
  - `agent_rollout_revisions` (created as `deployments`): `SELECT, INSERT` (line 921); `DELETE` only for `robotelos_control` (`20261118280000_revision_retention.sql:9`);
  - `agent_rollout_observations` (created as `agent_deployment_status`): `SELECT` (line 923); `DELETE` only for `robotelos_fleet` (`20261118310000_fleet_delete_observations.sql:11`);
  - `agent_rollout_connections`: `SELECT, INSERT` (`20261118380000_deployment_connections.sql:77`).
  The tables were renamed by `20261118210000_rollout_table_names.sql`, which keeps grants and policies.
- **Policies.** The first three tables have the policy `account_isolation ... FOR ALL TO robotelos_app` (`20261117100001_control_plane_resources.sql:853`), so a `DELETE` grant is enough there. `agent_rollout_connections` has per-command policies for `robotelos_app`, `FOR SELECT` and `FOR INSERT` only (`20261118380000_deployment_connections.sql:62-69`). Under forced row-level security a `DELETE` there removes nothing without a new `FOR DELETE` policy.
- **Where it is built.** A new forward-only migration with the `DELETE` grants for `robotelos_app`, the `FOR DELETE` policy on `agent_rollout_connections` and a pgTAP test. It belongs in the build pull request of issue #63, not in this design change.

## 3. What happens in the fleet and the gateway

- A revoked rollout is already unloaded and reported by the fleet. The data-database row of `serving_releases` is already `REVOKED` (written by the release writer, which has no `DELETE`). Deleting the control-plane row changes neither: the gateway keeps refusing the agent.
- UNKNOWN when written: what the fleet agent does when a rollout vanishes from its snapshot, and whether it leaves its observation row behind (the fleet has `DELETE` on observations). Partly answered on 2026-12-15 (subsection "Result of the live kind check" below): after a plain SQL delete no observation row came back, the fleet logged nothing, and the data-plane pointer of an `ACTIVE` rollout stayed `ACTIVE` until it turned `REVOKED` about four minutes later. What a delete that writes an event would do is still UNKNOWN.

### Gate: the live kind check (decided 2026-12-15)

The delete is not built before this check has run on a live kind install and its result is written here. The check answers:

1. What the fleet agent does when the rollout row disappears from its snapshot. Does it keep serving, unload, log an error, or write an observation row again after the delete? Partly answered on 2026-12-15 (Q1 below): no log line, no observation row written again; the pointer of an `ACTIVE` rollout stayed `ACTIVE` for 4 min 14 s, then turned `REVOKED`. Whether the gateway answered in that time is UNKNOWN.
2. Applying the same rollout again after a delete (open question, section 7, decision 11). The new row starts at generation 1 (`runtime/controlplane/deploy/deploy.go:398`). The data-plane pointer moves forward only within an epoch (`db/data/migrations/20261118230000_pointer_epoch.sql:22-37`): a lower generation is refused unless the control epoch changed. So a fresh generation 1 may never reach the data plane while the old pointer row stays at a higher generation. Answered on 2026-12-15 (Q2 below): in the 95 s watched, the re-applied rollout did not reach the data plane; it is `Degraded`.
3. A promotion that is pending, or in state `applying`, when the rollout is deleted. The reconciler settles an `applying` promotion by joining its revision (`runtime/controlplane/internal/reconcile/reconcile.go:559-571`). After the delete that join finds no row, so the promotion may stay `applying` for ever. Partly answered on 2026-12-15 (Q3 below): it stayed `applying` for the 95 s watched; "for ever" is not shown.
4. How the fleet is told that a rollout is gone (event routing). The reconciler names fleets for `deployment.changed` (`reconcile.go:317`) and for no other rollout event (`reconcile.go:348`). The check shows which event, if any, makes the fleet notice the delete; the build design then fixes the event and audit names. Not answered on 2026-12-15: the plain SQL delete wrote no event, and no event was tried (Q1 below).

Answers not given in the subsection below stay UNKNOWN.

### Result of the live kind check (2026-12-15)

How it ran: commit ac72d255, images `sha-ac72d25`, on an own kind cluster that was torn down afterwards; control plane and one non-production fleet agent (no production fleet agent). The deletes were raw SQL as the database role `robotelos`, in one transaction per step (Q1: both rollouts together), over the four tables of section 2. They were not made by a `DeleteAgentRollout`, so the grants and policies of section 2 remain read in the migrations, not run, and no outbox event or audit record was written by the delete. No chat was sent to the gateway.

- **Q1 and Q4: the fleet after a delete.** Two rollouts in `dev` were deleted: one `REVOKED`, one `ACTIVE`.
  - No outbox event was written and the fleet revision did not move (`fleet_revisions` of the non-production fleet stayed at 5). The fleet agent logged no line after the delete, and no observation row was written again in the 7 min 45 s watched.
  - `REVOKED` rollout: nothing changed. Its data-plane pointer (`serving_releases`) stayed `REVOKED`.
  - `ACTIVE` rollout: the data-plane pointer stayed `ACTIVE` until it turned `REVOKED` 4 min 14 s after the delete (at 17:35:14 UTC), with its generation unchanged at 1, no log line and no observation row. That this was the fleet agent's periodic resync is a reading of the default `ResyncEvery = 5 * time.Minute` (`fleet/agent.go:184-185`), not observed. Whether the gateway still answered as the agent in those minutes is UNKNOWN (no chat was tried).
  - Whether an event would make the fleet unload at once is UNKNOWN (not run).
- **Q2: apply the same rollout again after a delete.** Both deleted rollouts were applied again. Each restarted at generation 1 (state `ACTIVE`, revision `applying`), and the fleet logged a WARN "release not activated" with "the active pointer holds another release: it holds generation 1 (REVOKED), not 1". The rollout phase is `Degraded`; the agent did not come back in the 95 s watched. The refusal is the pointer rule in `releasestore/releasestore.go:184-185` (move only to a higher generation or a new control epoch); the text is at line 205. Leftover rows in `agent_rollout_connections` on re-apply: UNKNOWN (the test agents had no MCP servers, so there were none).
- **Q3: promotions at delete time.** No production fleet agent ran.
  - Promotion in state `applying`: its `prod` rollout rows were deleted. The promotion stayed `applying` for the 95 s watched, `get rollout` answered `NotFound`, and the control plane logged no line above DEBUG. "For ever" is not shown.
  - Promotion awaiting approval: it has no `prod` rollout row, so a delete in `prod` has nothing to remove.
  - Variant: the source (`dev`) rows of an awaiting promotion were deleted, then the promotion was approved. The approval succeeded and created a `prod` rollout at generation 1; it stayed `applying` for the 30 s watched, which says nothing about the delete (no production fleet agent ran).
- **Q5 (an extra question, not in the gate list above): what the gateway does after a delete.** Database state only: `REVOKED` rows stay in `serving_releases` after the delete. Read in the code, not run: a `REVOKED` pointer gives `ErrNotActive` (`releasestore/releasestore.go:390-396`), which the gateway maps to "This agent is not deployed here." (`runtime/dataplane/internal/releaseagent/agent.go:178-179`). What a live chat answers is UNKNOWN.

Open, to decide in the build design (readings of the code and of the result above, not run):

- Allow the delete only for `REVOKED` rollouts (as section 2 says), and/or tell the fleet through an event.
- Clean the data-plane pointer together with the rollout, or continue the generations of a rollout applied again, so that a re-apply is not refused by `releasestore/releasestore.go:184-185`.
- Refuse, or settle, a promotion that is pending or `applying` when its rollout is deleted.
- Whether any event reaches a fleet: the reconciler routes only `deployment.changed` to fleets (`reconcile.go:317`).

## 4. Parity

| Capability | CLI | MCP | UI | SDK / Control API |
|---|---|---|---|---|
| Revoke, before #62 | `apply` of an `AgentRollout` without a version; no verb | none | none (the page shows `REVOKED`, no button) | `PUT .../rollout` with no version, or the older `POST ...:revoke` (`RevokeDeployment`), which the CLI maps to apply |
| Revoke, after this slice | `robotelos revoke rollout AGENT ENVIRONMENT [--generation N]`, or `revoked: true` in the manifest | `revoke_agent_rollout` | button "Stop" (confirm) | `POST .../rollout:revoke`, or `spec.revoked` in `PUT .../rollout` |
| Delete a rollout (new) | `robotelos delete rollout AGENT ENVIRONMENT [--generation N]` | `delete_agent_rollout` (MCP has no rollout tool today) | action "Delete rollout" on a revoked rollout, behind the existing confirm dialog (steering.tsx), through the SDK, not a raw fetch | `DELETE .../rollout` |

A person cannot delete a rollout they cannot stop in the same place, so the explicit revoke is in scope; the other rollout actions of MCP (apply, get, advance) are not.

### Revoke becomes explicit (decision of 2026-12-04, issue #62)

Status of this part: BUILT in the backend; CLI, MCP and UI in this change (see the status line at the top). Recorded in [ADR 0018](../adr/0018-agent-rollouts-and-promotions-as-desired-state-resources.md), amendment 2026-12-04.

Today "revoke" is `spec.version` left out of an apply. That is not explicit: a manifest with a forgotten field stops an agent, and a rollout that is stopped has no version to read back. Argo Rollouts has no stop by omission. A state that must last and survive a `get | apply` is a field of the spec, and the verb sets it: `spec.paused` (the `pause` command patches `{"spec":{"paused":true}}`, `cmd/pause/pause.go:36`) and `spec.replicas: 0`. Only a one-off action that cancels a running update is a status field (`status.abort`, `cmd/abort/abort.go:30`). A revoke lasts until someone serves again, so it is a spec field, like `paused`:

- `AgentRolloutSpec` gets `revoked` (bool, default false). `spec.version` is required in every apply; an apply without it is `INVALID_ARGUMENT` with the text "spec.version is required". The branch "no version means revoke" in `deploy/rollout.go` (lines 147-156) and the special cases for a nil version (lines 95-101) go.
- `revoked: true` stops serving: state `REVOKED`, generation +1, a revision of kind `revoke`. A rollout keeps its last version in the spec while revoked, so `get -o yaml | apply` is round trip safe, and `status.state` shows `REVOKED`. `revoked: false` (or an apply of a new version without the field) serves again. Applying `revoked: true` to a rollout that does not exist is `NOT_FOUND`, as today's `FAILED_PRECONDITION "nothing is deployed"` is replaced; applying it to a revoked rollout changes nothing and keeps the generation.
- `RevokeAgentRollout` (`POST .../rollout:revoke`, optional `expected_generation`, permission `PermDeploymentsManage`) is the verb over that field, as `pause` is over `paused`: it sets `revoked: true` on the current spec and returns the `AgentRollout`. It is a new service method; the existing `Revoke()` (deploy.go:529) is not reused (it needs an exact generation, bumps the generation again on a revoked rollout, returns `FAILED_PRECONDITION`, and returns a `Deployment`).
- A promotion gate does not apply to `revoked: true`, also in production (as today).
- `get -o yaml` of a revoked rollout therefore shows `spec.version: N`, `spec.revoked: true`, and `status.state: REVOKED`.
- The older `RevokeDeployment` RPC (`POST ...environments/{env}:revoke`) duplicates the new one and is removed (greenfield; no compatibility). Its CLI mapping to `apply AgentRollout` goes with it.
- **Rules for `revoked: true` (plan check, round two).** (a) A revoke takes no strategy, steps or pause: with any of them the apply is `INVALID_ARGUMENT` ("stopping takes no strategy", as today). (b) `spec.version` must be the version the rollout stores now (the stable one); another version is `FAILED_PRECONDITION` ("revoke the version that is deployed, or apply the new version first"). (c) A revoke during a canary ends the candidate (as today) and keeps the stable version; the read-back shows the stable version with `revoked: true`. (d) The production promotion gate tests `!revoked` instead of `Version != nil`, so a revoke is never turned into a promotion. (e) A pending promotion is not cancelled by a revoke (as today). If it is approved later, it applies a version and serves again: this is a known gap, recorded here and not solved in this slice.
- Docs: ADR 0018 decisions 1, 4, 9 (it says `RevokeDeployment` stays), 14 and line 206 are rewritten, the CLI verb list at its line 74 is corrected, and DO17 and MA-DECL-20 of the declarative design ("an omitted `spec.version` keeps meaning stop serving") are reworded to the field `revoked`. Site pages with an `AgentRollout` example are checked: `concepts/agents-and-environments.md:74`, `walkthrough.md:234`, `reference/cli/resources.md:27`, `reference/control-plane-api.md:72`, `operate/ship-an-agent.md:121,168,210`, `operate/release-gradually.md:19`.

The UI's rollout page reads with a raw `fetch` (`deployments/_lib/api.ts`), which breaks the standing rule that UI requests go through `sdk/control-api-ts`. The new action uses the SDK; the old reads are not migrated here.

## 5. Tests, first

0. Explicit revoke: apply without `spec.version` is `INVALID_ARGUMENT` and leaves the rollout unchanged; apply with `revoked: true` sets `REVOKED` and generation+1, a repeat changes nothing, none existing is `NOT_FOUND`; `RevokeAgentRollout` does the same through the verb, with `ABORTED` on a stale `expected_generation`, a refusal without `PermDeploymentsManage`, and no promotion gate in prod; `get -o yaml` of a revoked rollout shows version, `revoked: true` and `status.state: REVOKED`, and applying that output again changes nothing; applying `revoked: false` serves again; the old `RevokeDeployment` route is gone; every test and manifest that revoked by an empty spec (for example `platformcmds_integration_test.go:233`) uses the field or the verb.
1. Service tests (`deploy`, with the PostgreSQL integration tests): deleting an `ACTIVE` rollout is refused and nothing is removed; a stale `expected_generation` is `ABORTED`; deleting a `REVOKED` rollout removes the rollout, its revisions, its observations and its rows in `agent_rollout_connections` (added 2026-12-15) and writes the audit record and the event; a second delete is `NOT_FOUND`; another account's agent is `NOT_FOUND`; a caller without `PermDeploymentsManage` is refused; a rollout of another environment of the same agent is untouched; a promotion naming the agent still blocks `DeleteAgent`.
2. pgTAP: the grant, and that a role without it cannot delete from `agent_rollouts`. Added 2026-12-15: the `DELETE` grants for `robotelos_app` on all four tables, and the `FOR DELETE` policy on `agent_rollout_connections` (the account's own rows are deleted; another account's rows are not).
3. Chain: after revoke and delete of every rollout, `DeleteAgent` succeeds, then `DeletePrompt` and `DeleteModel` succeed (they are refused while a release uses them).
4. CLI, MCP and SDK: one test each for the new verb or tool, and one that the CLI help lists them (parity).
5. UI: a unit test for the action state (offered only when `REVOKED`) and the e2e spec against the real stack.
6. Install test (`k8sinstall`): `t.Cleanup` revokes, waits for the fleet to unload, deletes the rollout, the agent, the prompt and the model, and fails if any is still there; after the revoke the gateway no longer answers as that agent.

## 6. Not in this slice

- Deleting promotions and promotion approvals: an agent that was promoted stays undeletable; that needs its own decision.
- The ADR 0031 purge of old unused versions and tombstones.
- Retention changes for revisions of rollouts that still serve.
- Migrating the deployments page to the SDK.

## 7. Decisions (taken by the owner on 2026-12-04, following the proposals; Argo Rollouts as the model)

1. **Data rule:** a revoked rollout and its history may be deleted, with an audit record and an event as the trace.
2. **Scope of the verbs:** the revoke verb, tool and button are in scope, and revoke is explicit (section 4): no more `spec.version: null`.
3. **Promotions:** they keep blocking `DeleteAgent`; their deletion is a separate decision.
4. **Audit detail:** the last generation and the version served.

### Decisions of 2026-12-15 (owner, issue #63)

5. **Named data exception.** A `REVOKED` rollout may be deleted together with all its rows: the rollout row, its revisions (also those a promotion names through `deployment_id`), its observations and its connections (section 2, update 2026-12-15). The rule of the reconciler that protects a revision a promotion names (`reconcile.go:119`) must be reconciled with this in the build.
6. **New database privilege.** `robotelos_app` gets `DELETE` on `agent_rollouts`, `agent_rollout_revisions`, `agent_rollout_observations` and `agent_rollout_connections`, and `agent_rollout_connections` gets a `FOR DELETE` policy. A new forward-only migration and a pgTAP test, in the build pull request, not in this one.
7. **Gate.** What the fleet does when a rollout row disappears is UNKNOWN (section 3). It is verified on a live kind install before the build. Update 2026-12-15: the check ran with raw SQL deletes and gave partial answers (section 3, "Result of the live kind check (2026-12-15)"). The build waits for the decisions that subsection leaves to the build design.
8. **Scope.** The whole chain of the install test is in scope: revoke, delete the rollout, delete the agent, delete the prompt, delete the model. Issue #64 depends on #63.
9. **Answers.** A second delete of a rollout that is already deleted answers `NOT_FOUND` (idempotent). A rollout that is not revoked answers `FAILED_PRECONDITION`. The delete is audited and writes an outbox event. The audit and event names are not fixed here; the build design fixes them. Reason: the reconciler tells fleets only about `deployment.changed` among the rollout events (`runtime/controlplane/internal/reconcile/reconcile.go:317`); any other event type reaches no fleet (`reconcile.go:348`). So a new type such as `rollout.deleted` would reach no fleet. How the fleet is told is part of the live kind check (section 3).
10. **ADR 0031, point 4.** A deleted rollout no longer protects its last three releases.
11. **Open, not decided.** Applying the same rollout again after a delete, and a promotion pending or `applying` at delete time. Both are part of the live kind check (section 3). Update 2026-12-15: the check showed that a re-apply after a delete restarts at generation 1 and is refused by the data-plane pointer (`Degraded`), and that an `applying` promotion stayed `applying` for the 95 s watched after its rollout rows were deleted. Both stay open and are decided in the build design.

## 8. What is not verified

Status of 2026-12-15: the grants and policies of section 2 were read in the migrations, not run. The live kind check of section 3 ran on 2026-12-15 with raw SQL deletes as the role `robotelos` (commit ac72d255, images `sha-ac72d25`, own kind cluster, torn down); its observed results are in section 3. Still not verified: what the gateway answers after a delete (no chat was sent); whether an event makes the fleet unload at once, and which event reaches a fleet (only `deployment.changed` is routed, `reconcile.go:317` and `:348`; no event was tried); that the pointer change after 4 min 14 s came from the periodic resync (`fleet/agent.go:184-185`, read, not observed); whether an `applying` promotion stays `applying` beyond the 95 s watched; a production fleet agent (none ran); leftover rows of `agent_rollout_connections` on re-apply (the test agents had none). The audit and event names are open until the build design; the deploy service writes names with the prefix `deployment.` today, for example `deployment.changed`.

Text of 2026-12-04: the fleet agent's behaviour when a rollout disappears (section 3). Whether the `deleting_agent` setting used by `DeleteAgent` (lifecycle.go:223) interacts with the guard triggers for releases in a way that blocks the chain of test 3. The remaining grants on rollout tables. How the UI renders a danger confirm. Linux.
