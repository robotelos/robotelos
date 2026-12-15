# ADR 0049: Effective revision of a release and its connections

- **Status:** Proposed, 2026-12-14 (issue #480; the plan passed the plan check, two owner decisions are recorded below).
- **Implemented:** partly. Part 1 (identity, protocol, verification) is built; storage, pins and lookup are part 2; the
  rule that a fleet refuses an item without a revision once it stored one is part 2; rollback behaviour is issue #492.
- **Date:** 2026-12-14
- **Scope:** How the release an agent runs and the MCP connections it reaches in one environment get one identity, how
  that identity crosses the fleet protocol, and what a fleet does when it does not hold.

## Context

A release digest covers the compiled artifact, not the connections an environment binds to its MCP servers. A rebind
(a new URL, another binding version) reaches a fleet as a new snapshot with the same release digest, and nothing names
the pair. A conversation pinned to a release must later call exactly the connections that were served with it.

## Decision

1. **D1 identity.** The effective revision is `sha256:` and the hex SHA-256 of a canonical JSON document:
   `{"schema":1,"account","agent","environment","releaseDigest","connections":[{"server","serverVersion",
   "bindingVersion","transport","authType","url","secretRef"}]}`. Strings and integers only, fields in this order,
   connections sorted by server id, no HTML escaping, no trailing newline, `[]` when there are none. A duplicate server,
   an empty required field or invalid UTF-8 is refused. The server name and the slot are not part of it. The encoder
   and golden vectors live in package `fleet` (`fleet/revision.go`).
2. **D2 protocol.** The control plane computes the revision of each slot (stable and candidate) before the snapshot
   digest. An item whose revision cannot be computed is sent without one and logged; it never fails the snapshot of the
   fleet. The revision is sent only to an agent that sets `GetSnapshotRequest.supports_effective_revisions` (over HTTP
   the query parameter `supports_effective_revisions=true`); an older agent receives the snapshot without revisions and
   a digest computed over what it receives. The fields are `omitempty`, so a snapshot without revisions keeps its digest.
3. **D2 verification.** The agent recomputes every revision an item carries before it loads it. A mismatch, or a
   revision on only one of the two slots, refuses the whole item: no load, the release that served keeps serving, the
   report is Degraded. A refused revision blocks the release update of that agent and environment (owner decision 1).
   A revoke applies whatever it carries. The short-circuit of the agent compares the revisions it verified.
4. **D2 reporting.** A fleet reports a revision (`StatusReport` and `ObservedObject` fields) only when its runtime
   confirms it stored it. Until the data plane stores revisions (part 2) no fleet reports one. The control plane keeps
   reported revisions in additive columns of `agent_rollout_observations` and `fleet_observed_objects`.
5. **D3 to D5** (part 2): content-addressed storage in the data database, written with the pointer, re-hashed on read;
   pins carry the revision and a NULL pin never gets MCP; the revision is part of the persisted tool input and of the
   MCP connection key. Persisted tool inputs already accept the optional field `effective_revision` (part 1), so an
   engine that reads inputs written later does not fail.
6. **Owner decision 2** (part 2): once a fleet stored a revision for an agent and environment, it refuses later items
   without one, also after a restart; a revoke is exempt. A downgrade of the control plane freezes those items.

## Consequences

- Rollout order: migrations, control plane, gateways and engines, fleet agents. Every old/new combination verifies:
  the field is stripped for an old agent and ignored by an old control plane.
- A control database restore needs `rotate-epoch` as before.
- An older data-plane binary rejects a tool input with the new field; that matters only once part 2 writes it.

## Not decided here

- Rollback behaviour of a revision (issue #492).
