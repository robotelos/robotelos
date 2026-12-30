# ADR 0049: Effective revision of a release and its connections

- **Status:** Proposed, 2026-12-14 (issue #480; the plan passed the plan check, two owner decisions are recorded below).
- **Implemented:** partly. Part 1 (identity, protocol, verification) is built. Part 2 is split into slices: S1 (the
  schema in the data database, decision 7) and S2 (the fleet rule of decision 6) are built. S3a built: the release
  writer (`releasestore.Writer.Activate`) recomputes each slot's document, stores it and writes the revisions with the
  pointer, stamped with its generation and control epoch; it succeeds for an item with revisions only when the pointer
  then holds exactly them (an item without a control epoch is refused), and the fleet reports them
  (`fleet.RevisionRuntime`). The reader hands out a revision only with a usable stamp and a stored document that hashes
  to it and names the pointer's account, agent, environment and digest; otherwise the slot has no revision, and a
  document that does not hold sets `Active.RevisionError` while the releases still serve (the router logs it, without
  document content). S3b built; MCP stays dormant until #470: a conversation pin stores the revision it was chosen with
  (`conversation_releases.effective_revision`, NULL without one; the first pin keeps it whatever the pointer does
  later), the engine hands it to react, react writes it into the input of every MCP call and settles a call of a pin
  without one as `no_revision` (never sent; the run goes on), the connection key carries it and the runner refuses a key
  with any empty part, and `mcpconn.Lookup` reads the connection from the stored document under the key's account,
  re-hashes it, checks account, agent, environment and release and refuses a server whose `authType` is not `none` or
  that has a `secretRef`. Nothing in production builds the lookup yet.
  A mark that cannot be read still fails closed: the fleet agent passes the
  release writer as the mark reader, so a read error turns an item without a revision Degraded until the next sync.
  Rollback behaviour is issue #492.
- **Date:** 2026-12-14
- **Amended by:** [ADR 0063](0063-one-assistant-address-and-the-release-it-follows.md) (2026-12-28), for assistant conversations: slice S3b and decision 5, the first pin no longer keeps its effective revision for the life of the conversation.
- **Scope:** How the release an agent runs and the MCP connections it reaches in one environment get one identity, how
  that identity crosses the fleet protocol, and what a fleet does when it does not hold.

## In short

**Problem.** The digest of a release covers the agent, not the connections that an environment binds to its MCP servers. A new URL reached a fleet under the same digest, and nothing named the pair of release and connections.

**Decision.** The effective revision is a digest over the release and the exact connections served with it. The control plane sends it, and the fleet recomputes it before loading. If it does not match, the fleet loads nothing, keeps serving the earlier release and reports itself as degraded.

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
   confirms it stored it. Since S3a the release writer stores them, so a fleet agent that uses it reports them. The control plane keeps
   reported revisions in additive columns of `agent_rollout_observations` and `fleet_observed_objects`.
5. **D3 to D5** (part 2): content-addressed storage in the data database, written with the pointer, re-hashed on read;
   pins carry the revision and a NULL pin never gets MCP; the revision is part of the persisted tool input and of the
   MCP connection key. Persisted tool inputs already accept the optional field `effective_revision` (part 1), so an
   engine that reads inputs written later does not fail.
6. **Owner decision 2** (part 2, slice S2): once a fleet stored a revision for an agent and environment, it refuses later
   items without one, also after a restart; a revoke is exempt. The agent (`fleet.Options.Marks`, read by
   `releasestore.Writer.HasMark` from `effective_revision_marks`) reads the mark from the data database on every apply of
   an item without a stable revision, before the short-circuit for an unchanged item and never from what it remembers;
   a mark that appears later is seen at the next sync. A marked item is not loaded: the release that served keeps
   serving and the report is Degraded. A mark that cannot be read refuses the item as well (fail closed): a revision-less
   item that was Ready turns Degraded until a sync reads the mark again (at the latest after `ResyncEvery`, or the local
   resync while the control plane is unreachable), and after a restart with the data database unreachable it reports
   Degraded with no digest, because nothing was applied since the start. An agent whose runtime stores revisions
   (`fleet.RevisionRuntime`) is not built without marks. There is no escape: a mark is never removed (trigger, no
   DELETE grant), so a downgrade of the control plane, an item the control plane sends without a revision because it
   could not compute one, and a revoke followed by a reactivation without a revision all stay refused until items carry
   revisions again. The check and the load are two steps, so a mark set between them is not seen by that apply; the
   release writer therefore reads the mark again inside the transaction of `Activate`, after its pointer write (which
   waits for a concurrent activation of the same key to commit), and refuses an item without a revision with
   `releasestore.ErrRevisionRequired`, writing nothing (S3a).
7. **Storage schema** (part 2, slice S1, `db/data/migrations/20261215090000_effective_revisions.sql`). The data database
   keeps each revision document in `effective_revisions` as text, not jsonb, so the exact bytes can be hashed again on
   read; the database re-hashes it on insert, checks that it names the account it is stored under, and never changes or
   deletes it. `serving_releases` carries `effective_revision`, `candidate_effective_revision`, `revision_generation` and
   `revision_epoch`; a reader uses a revision only while `revision_generation = generation` and
   `revision_epoch = control_epoch`, so a pointer moved by an older writer, which does not touch these columns, has no
   usable revision. At the generation a pointer holds, the revisions may be filled once (ACTIVE pointer with an epoch,
   nothing else changed, the candidate revision exactly when there is a candidate). Every insert and update keeps the
   stamp pair (`revision_generation`, `revision_epoch`) NULL, as it was in both columns, or sets it to exactly the
   pointer's own (`generation`, `control_epoch`); a stamp ahead, or an old generation next to a new epoch, is refused,
   because it would become usable once an older writer moves the pointer there with another release. The two stamps are
   set together, never on a pointer without an epoch, and only with a stable revision; a pointer without a revision
   keeps neither a stamp nor a candidate revision. A write that stamps names stored documents whose `agent`,
   `environment` and `releaseDigest` (and the candidate document's `releaseDigest`) are the pointer's own. A new epoch
   clears a stamp the write leaves unchanged, so a return to the old epoch cannot revive it. `conversation_releases`
   carries the revision of a pin. `effective_revision_marks` holds, insert only, the first usable revision of each agent and
   environment; a trigger on `serving_releases` sets it, and only the release writer may read it. That mark is what
   owner decision 2 rests on. The release writer may also insert a mark directly, and nothing checks that the document of
   that revision names the agent and environment of the mark. This fails closed: a wrong mark only makes the fleet refuse
   items without a revision for that agent and environment.

## Consequences

- Rollout order: migrations, control plane, gateways and engines, fleet agents. The data migration of decision 7 runs
  before every binary: its columns are nullable and an older writer keeps working, while a gateway built with it refuses
  a data database that lacks it (`checkDataSchema`). Every old/new combination verifies:
  the field is stripped for an old agent and ignored by an old control plane.
- A control database restore needs `rotate-epoch` as before.
- An older data-plane binary rejects a tool input with the new field; that matters only once part 2 writes it.
- Control characters in a document: the canonical encoder writes a control character inside a string as a JSON escape
  (`\u0000` to `\u001f`), so the stored text holds none raw and PostgreSQL `text` accepts it. The revision hashes those
  exact bytes; a reader re-hashes the stored text as it is and decodes the escapes afterwards, so a value with control
  characters (a URL an operator typed badly) keeps its revision and reaches the lookup unchanged. Whether such a URL
  is usable is the MCP client's egress check, not the revision's.
- Agent downgrade: a fleet agent rolled back to a build without revisions sends items without one. Once a mark exists
  for an agent and environment, the release writer refuses such an item (decision 6), so the pointer stays on the last
  item with a revision; the agent is frozen there until a build with revisions runs again. A mark is never removed,
  not by a downgrade and not by the writer.
- For #470 (wiring MCP in production), resolved by moving the packages, not by an exception: the transport library is
  `runtime/internal/mcpclient` (`rt-shared`, used by both planes), the lookup and runner are `runtime/dataplane/mcpconn`
  and ReAct's provider is `runtime/dataplane/mcptools` (both `rt-dataplane`, under the data-plane Depguard rule;
  `internal/architecture/components.yaml`). A lookup refusal (`ErrRevisionRefused`, `ErrNotFound`,
  `ErrIncompleteKey`) happens before anything is sent: the runner classifies it as not sent (`mcpconn.ErrNotSent`), so
  the call is settled for the model and never `UNKNOWN`. Secrets (`authType` other than `none`, a `secretRef`) are
  refused by the lookup until #333 and #443 resolve them.

## Not decided here

- Rollback behaviour of a revision (issue #492).
