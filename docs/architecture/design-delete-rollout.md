<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Design: delete the rollout of an agent in one environment (undeploy)

> Status: PROPOSED for the delete part; the explicit revoke (section 4, issue #62) is BUILT in this change: field `revoked`, apply rules, `RevokeAgentRollout`, CLI `revoke rollout`, MCP tool `revoke_agent_rollout` and the UI action "Stop serving" (not yet merged). Rollout delete is not built. Owner decisions taken 2026-12-04 (section 7). Facts below were read from `main` at 8a75b267; items marked UNKNOWN were not verified.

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
- In one transaction: delete the rows of `agent_rollout_observations` and `agent_rollout_revisions` of this agent and environment, then the row of `agent_rollouts`; write the outbox event `rollout.deleted` and an audit record `rollout.delete` with the agent, the environment, the last generation and the version it last served. The audit record and the event are the lasting trace.
- Promotions: `promotion_requests` reference releases of the agent too. A promotion that names a release of this agent in this environment's pipeline is not touched by deleting a rollout. `DeleteAgent` keeps refusing while a promotion request exists. Deleting promotions is not part of this slice (section 6).
- `DeleteAgent` is unchanged. After the rollout rows of every environment are gone, and no promotion names the agent, `DeleteAgent` already deletes releases and versions (lifecycle.go:230-242). Prompts and models are freed once no release names them.

### What changes in the data rules

`db/AGENTS.md` (lines 19-22) forbids deleting data except the ADR 0031 purge and the revision retention, and the ADR names rollout history as retention-only. This design needs an exception for the rows of one rollout, deleted only while `REVOKED`, with the audit record as the trace. It also needs grants: `robotelos_app` has no `DELETE` on `agent_rollouts` today (grants were read only in part, so this is UNKNOWN for `agent_rollout_revisions` and the observations beyond the retention and fleet grants). The migration adds the narrowest grant that works and a pgTAP test that proves a role without it cannot delete. The ADR change: ADR 0018 gets a decision "a revoked rollout can be deleted with its history", ADR 0031 gets a line that this is not the purge.

## 3. What happens in the fleet and the gateway

- A revoked rollout is already unloaded and reported by the fleet. The data-database row of `serving_releases` is already `REVOKED` (written by the release writer, which has no `DELETE`). Deleting the control-plane row changes neither: the gateway keeps refusing the agent.
- UNKNOWN: what the fleet agent does when a rollout vanishes from its snapshot, and whether it leaves its observation row behind (the fleet has `DELETE` on observations). The test below checks it on the live install before the code relies on it.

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
1. Service tests (`deploy`, with the PostgreSQL integration tests): deleting an `ACTIVE` rollout is refused and nothing is removed; a stale `expected_generation` is `ABORTED`; deleting a `REVOKED` rollout removes the rollout, its revisions and its observations and writes the audit record and the event; a second delete is `NOT_FOUND`; another account's agent is `NOT_FOUND`; a caller without `PermDeploymentsManage` is refused; a rollout of another environment of the same agent is untouched; a promotion naming the agent still blocks `DeleteAgent`.
2. pgTAP: the grant, and that a role without it cannot delete from `agent_rollouts`.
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

## 8. What is not verified

The fleet agent's behaviour when a rollout disappears (section 3). Whether the `deleting_agent` setting used by `DeleteAgent` (lifecycle.go:223) interacts with the guard triggers for releases in a way that blocks the chain of test 3. The remaining grants on rollout tables. How the UI renders a danger confirm. Linux.
