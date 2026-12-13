# Plan: environment binding changes roll out like releases

Status: draft. Decided by the owner on 2026-12-12; corrected after the plan check of 2026-12-12. Open owner questions are listed at the end.

## Model

- A release (tag and digest) is environment-independent and is staged dev, stg, prod unchanged (ADR 0013 decision 4, ADR 0018). This plan does not change it.
- The binding revision already exists: the rows of `agent_rollout_connections` (binding version, url, `secret_ref` per server, slot and generation). No new table and no new column.
- A change of the definition (prompt, skill, tools, model choice) is a new release. A change of a binding value is the same release with new connections: a new rollout generation.
- The unit a canary or blue/green rolls, and a conversation is pinned to, is (release, its connections). An unchanged binding creates nothing.
- No separate rollout concept for secrets. This amends ADR 0032 decision 1 (connection rollout).

## Verified today (origin/main 7c6e2c7b)

- A generation changes only with the release: `deploy/rollout.go` `planActivation` writes nothing for the same version; a candidate with the stable release is refused (`deploy/deploy.go:379-381`, `releasestore/releasestore.go:158-159`).
- Traffic split, pins and the bucket salt are keyed by release id (`runtime/dataplane/internal/split/`, `db/data/migrations/20261118190000_release_candidate.sql`).
- Connections are written per generation (`deploy/connections.go`), reach the fleet snapshot (`fleetsync.go`), and the fleet's `Activate` drops them; the data plane reads none.
- Before slice 1a, every ACTIVE generation re-resolved them from the current binding, so a step, a completion, an abort or a rollback could change them (#445).
- The MCP URL is not in the artifact; the model `secretRef` name is.
- There is no query for "which agents use reference X".

Not verified: that every change of a definition dependency (prompt, skill) produces a new release (`agents.createRelease` compares revision and document).

## Slices

Each slice is one issue and one reviewed pull request, test first.

- **1a. A rollout keeps the connections it pinned (#445).** A release is pinned when it becomes candidate or stable; later generations of the same release carry them, decided by release id; a rollback restores those of the revision it picks and pins anew when that revision has none. No schema change, release digest unchanged.
- **1b. A binding-only change makes a new generation (#448).** Owner decision 2026-12-12: an explicit field, `AgentRollout.spec.connections` (server, binding version, scope). Step (i), dev and staging, immediate only: built 2026-12-13 (revision kind `rebind`, migration `20261213100000`, CLI and read-only console; MCP has no rollout apply, gap stays). Equal or absent writes nothing; a differing version writes one generation of the same release; a strategy or a running candidate refuses it; a gated environment refuses a change. No data-plane effect yet (slice 2). Step (ii), production approval that names the binding state: open.
- **2. Canary identity and the binding in the run** (former slices 2 and 3, merged). Data schema, router, bucket salt, conversation pins, fleet refusal; the fleet stores the connections and the data plane reads them for the pinned pair. Acceptance: a candidate with the same release and other connections takes its share; a pinned conversation keeps its pair, also after a newer one is stable; rollback restores the previous pair.
- **3. Secret version in the binding** with #333 and #442: the connection names an exact version id, no fallback; a revoked version fails closed; the component is its own role; the gateway holds no model key. A version any live generation pins cannot be purged.
- **4. Apply a change to all agents that use a reference or server** (CLI, MCP, UI): preview, select, confirm; `agents.deploy` checked per agent; one operation id, idempotent; one generation per agent with the chosen strategy; partial success reported.

Order: 1a, 1b, 2, then 3 and 4 independently. Model bindings get no per-environment table in this plan.

## Owner questions

1. Who approves a binding-only change in prod, and is the binding fixed at request or at approval? (Slice 1a pins at approval.)
2. Is the credential fallback of 2026-12-04 withdrawn?
3. What does a rollback do when the target's pinned secret version was revoked since?
4. Are model bindings in scope at all?

## Left out

Separate credential canary and automatic fallback on authentication failures (design-secrets 3c), a separate connection rollout, cross-environment copies of binding values.
