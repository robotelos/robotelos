# ADR 0066: How long things are kept and how they are erased

- **Status:** Accepted, 2026-12-29 (robotelos/robotelos#300). The owner accepted it with the three recommendations under "Decided by the owner".
- **Date:** 2026-12-29
- **Scope:** The retention and erasure of the things of [ADR 0059](0059-a-graph-of-the-things-capabilities-return.md): `robotelos_things`,
  `robotelos_thing_links` and the facts of scope `resource`.
  - Out of scope: the conversation journal ([ADR 0004](0004-retention-erasure-and-gdpr.md)), the goals, runs and Operations
    ([ADR 0065](0065-goals-belong-to-an-owner-conversations-are-streams.md), decision 9), backups and legal holds (ADR 0004).
- **Depends on:** ADR 0059 (decision 11), ADR 0065 (decision 9).

## In short

**Problem.** Robotelos keeps what it booked, such as a table or a ride, so that a person can cancel it later. Without a rule for how long this data stays, it may be kept only in tests, and a cancel cannot be offered in production.

**Options.**

- Keep a thing for a period after it is over, then delete it (chosen)
- Delete things together with their conversation
- Wait until all erasure is built at once
- Encrypt the values and destroy the key

**Decision.** A thing is deleted 90 days after it is over, with its links and facts, but never while open work still needs it. A command also deletes the things of one person on request. This does not erase the conversation or the record of what was done.

## Context

ADR 0059 keeps what a capability made, such as a table or a ride, as a thing with an identity. Its decision 11 allows this for simulated
data only until a rule for retention and erasure is accepted. So the engine refuses to keep things outside `local` and `dev`. A cancel
needs the kept thing, so the product cannot offer a cancel in production.

ADR 0065, decision 9, already says that an ended goal and its Operations are kept for a period set per environment and then purged by a
job, and that erasure is per owner. It does not name things. `db/AGENTS.md` forbids deleting data except for named exceptions, and none
covers these tables.

The same booking data is in the Operation ledger already (input and result of the step). Things add an index over it that lasts longer
than the conversation.

## Decision

1. **A thing is kept until a retention period after it is over.** It is over at `ends_at`, else at `starts_at`, else at `created_at`. The
   period is set per environment. A thing with no period set is not written outside `local` and `dev`.
2. **A thing still in use is not deleted.** It stays while the run that made it, a run that ends it, or a goal that keeps an effect on it
   is open.
3. **What goes together.** The thing, every link from or to it, and its facts of scope `resource` are deleted in one transaction. An id
   of a deleted thing that another row still holds (`robotelos_goal_effects.thing_id`) points to nothing, as it does today when no thing
   was kept.
4. **The retention command does it.** `runtime/cmd/retention` deletes in bounded batches under the role `robotelos_retention`. A
   forward-only migration grants that role `SELECT` and `DELETE` on the two tables and on facts of scope `resource` only. `db/AGENTS.md`
   records this as a further limited exception to "do not delete data".
5. **Erasure of one owner's things** is a subcommand of the same command, given the account and the owner. It deletes what decision 3
   names, without waiting for the period; open work of that owner is ended first, as ADR 0065 says. It records counts, never content.
   The subject index of ADR 0004 replaces the account and owner input when it is built.
   *Note (2026-12-29):* the command asks the engine to stop each open run and succeeds once none is left, so it is run again until
   it does. It does not end a standing goal: while one of the owner is not ended, nothing is erased.
6. **Keeping things outside `local` and `dev`** is allowed once decisions 1 to 5 are built, with a period set. ADR 0059, decision 11, is
   then replaced by this rule.
   *Note (2026-12-29):* built. The engine and the retention command read the period from `ROBOTELOS_THINGS_RETENTION`. The engine
   cannot see whether the command runs; that is for the deployment.

## Consequences

- A cancel can be offered in production as far as retention is concerned. The other gates of
  [design-cancel-with-approval.md](../architecture/design-cancel-with-approval.md) still hold.
- After the period, "cancel the table last May" answers that there is no such booking. It is over by then.
- This does not erase the Operation ledger or the journal. A full erasure of a person needs ADR 0004 and ADR 0065 to be built. Until
  then, decision 5 must not be described as erasing a person's data.
- One more job must run in each environment that keeps things. If it does not run, data stays longer than the rule says.

## Alternatives considered

- **Keep and purge things with their conversation.** A thing outlives its conversation (ADR 0059) and belongs to an owner, not to a
  conversation (ADR 0065). Rejected.
- **Wait for ADR 0004 and do all erasure at once.** Cleanest, and it keeps the cancel out of production until the whole of ADR 0004 is
  built. Rejected for now.
- **Encrypt the values and destroy a key (ADR 0004, decision 3).** Covers backups. It needs key management that is not built; things can
  take it over when it is.

## Decided by the owner

Accepted on 2026-12-29:

1. **The period** is 90 days after a thing is over. It covers questions about a recent booking and keeps little. A lawyer has not
   reviewed it.
2. **The exception to "do not delete data"** (decision 4) is allowed, limited to these rows.
3. **Production before ADR 0004** is allowed for things, because the same data is already in the ledger.
