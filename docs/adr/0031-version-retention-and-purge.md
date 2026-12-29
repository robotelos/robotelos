# ADR 0031: Version retention: unused old versions are purged by a housekeeping job

- **Status:** Accepted as direction, 2026-11-26 (owner decisions D8 and D10 of that day). The former open points were decided later that day; one detail is open (below).
- **Implemented:** no. TARGET. Nothing of it is built.
- **Date:** 2026-11-26
- **Scope:** Old versions of authored resources in the control database. Not engine tables, conversations or their retention (ADR 0004 is Proposed; task T1 of ADR 0026 stays "not now").
- **Depends on:** ADR 0013, ADR 0018; `db/AGENTS.md` (the no-delete rule and its exception).

## In short

**Problem.** Every versioned resource kept all its versions forever, and declarative files make the number of versions grow with normal use.

**Options.**

- Keep every version forever
- Delete by age alone
- Purge only unused, old versions

**Decision.** A housekeeping job purges a version only if it is unused and its last use is older than a configurable interval. The current version and the two before it are always kept.

## Context

Every authored resource that is versioned keeps all its versions: a version is created when content changes and is never removed on its own. With declarative files and references that follow the newest version (the authoring contract, section 5.5) the number of versions grows with normal use.

## Decision

1. A housekeeping job purges old versions automatically.
2. A version is purged only if it is **both** unused **and** its last use is older than a configurable interval.
3. The current version and the two next-older existing versions are always kept (fixed).
4. The owner explicitly authorized narrowing the no-delete rule of `db/AGENTS.md` for this purge. The exception covers this purge and nothing else.

## Constraints on any design

The first two are stated in other documents. The rest were read in the migrations on 2026-11-26, nothing executed.

- **Pinned definitions.** [PRD](../PRD.md) section 3, item 4: agent definitions and releases are immutable, and executions pin their definition, policy, environment and bindings. A purge must not remove what such a pin needs. Reading applied here (the requirement is not rewritten): immutable means a version is never changed; removing the content of an unused version, with a tombstone, is compatible as long as no pin needs it.
- **History and audit.** ADR 0013 gives the control database the retention "keep history and audit". A purge has to be reconciled with it.
- **Triggers block deletion.** Version rows are guarded `BEFORE UPDATE OR DELETE`: `db/control/migrations/20261117100001_control_plane_resources.sql` (dependency versions, about lines 200 to 216; agent versions, about 327 to 333; releases, about 514 to 524), redefined or added for models, prompts, skills, MCP servers, bindings and tools in `20261118320000_models.sql`, `20261118340000_prompts.sql`, `20261118350000_skills.sql` and `20261118360000_mcp_servers.sql`. The purge needs a narrow, named way through them in a new, forward-only migration. It does not drop the guards.
- **Usage crosses databases.** Control and data databases share no query or foreign key (ADR 0013). If usage cannot be established, the version is treated as used and kept.
- **Tenant isolation.** The purge works per account under row-level security. A version of one account is never judged or removed by data of another.
- **Version numbers are never reused.** A purged number stays gone; the next version takes the next number after the highest ever given.
- **Revision references.** ADR 0018, "Open questions" (about line 188), leaves open how long rollout revisions are kept and whether a version a revision references can ever be deleted. The second question is answered by point 4 below for history entries older than the last three rolled-out releases per environment; how long revisions are kept stays open.
- **Deletion order.** An `AgentVersion` holds prompt, skill and other dependency versions by `RESTRICT` keys. A tombstoned holder drops its dependency references, so the prompt and skill versions it held become free (still subject to points 2, 4 and 7).

## Decided points (owner, 2026-11-26; not built)

1. **Interval:** platform-wide, set by the operator, default 90 days. The purge is **off by default**.
2. **Age** counts from last use, which must be recorded. Existing versions start at the introduction of that record.
3. **Kinds:** all versioned resources, built stepwise, starting with `AgentRelease` (today `AgentVersion`). Credentials need a stricter rule (early delete, at most one kept for rollback), to be designed with ADR 0032.
4. **Used:** referenced by drafts, releases, rollouts, open approvals, running conversations or executions, plus the last three rolled-out releases per environment. Unknown counts as used. Used versions always stay. Rollout-history revisions older than the last three rolled-out releases per environment do **not** protect a release: those history entries show the tombstone, and a rollback or undo to a tombstoned entry is refused.
5. **Previews:** only published releases count for the keep rule of an `Agent`; preview versions are not protected by it.
6. **Evidence:** a tombstone stays (number, digest, who and when created, when deleted); the content is removed.
7. **Keep rule:** the current version and the two next-older existing versions, fixed.
8. **Visibility:** a preview and the tombstones on the CLI, the MCP tools and the web UI. The preview exists before anything can be deleted and shows at least the next 14 days.

**Open detail:** dependency versions (prompt, skill and others) have no digest, so what their tombstone holds in its place is not decided (DO24).

**Note (2026-12-15, owner decision, issue #63; TARGET, not built).** A `REVOKED` rollout may be deleted with all its rows: the rollout, its revisions, its observations and its connections ([design-delete-rollout.md](../architecture/design-delete-rollout.md); [ADR 0018](0018-agent-rollouts-and-promotions-as-desired-state-resources.md), section of 2026-12-15). This is not the purge of this ADR. It is a second named exception to the no-delete rule of `db/AGENTS.md`; point 4 of the Decision ("this purge and nothing else") is left as written. For point 4 of the decided points: a deleted rollout no longer protects its last three releases. The constraint "Revision references" above still holds for rollouts that exist.

A story that depends on an open point stays blocked until it is settled. The slices are MA-DECL-27 to MA-DECL-30, MA-DECL-35 and MA-DECL-36 in [the task list](../architecture/robotelos-agent/ROBOTELOS-AGENT-TASKS.md).

## Alternatives considered

- **Keep every version for ever.** The state today. Rejected by the owner's request for a purge.
- **Delete by age alone.** Not chosen: a version in use must stay.

## Consequences

- The history of a resource has gaps. Readers must not assume contiguous version numbers.
- A reference to a purged number is refused like any unknown version.

## Verification

None: nothing is built. Each slice writes its failing test first.
