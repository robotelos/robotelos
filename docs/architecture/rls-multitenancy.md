# Row level security (RLS) with PostgreSQL and Go

> Status: IMPLEMENTED | 2026-11-25 | Built for the conversation tables, by its own status line. The one point that was out of date (row level security is also on the execution tables, migration `20261113120400_execution_rls.sql`) is corrected in the status paragraph; the rest of the body was not re-checked. Rules for new tables: `db/AGENTS.md`.

Status when written: **built for the conversation tables**, 2026-11-12 (migrations `0002` to `0004`, `runtime/dataplane/conversations/postgres`, pgTAP tests in `db/tests/conversations-rls.test.sql`). Not yet on the execution tables (`robotelos_executions`, `robotelos_dispatch_outbox`). **Since then (checked 2026-11-25):** the execution tables have row level security too (migration `db/migrations/20261113120400_execution_rls.sql`, which begins "Row level security for the execution tables"). It answers: does RLS, as Supabase uses it, work with plain PostgreSQL and Go, and how do we use it?

## Short answer

Yes. RLS is a PostgreSQL feature (`ALTER TABLE ... ENABLE ROW LEVEL SECURITY` plus `CREATE POLICY`), not a Supabase one. Supabase's contribution is the plumbing: PostgREST puts the caller's JWT claims into a per-request setting and switches to a non-bypass role, and the policies read the claims through helpers such as `auth.uid()`. (That description of Supabase is from my own knowledge; none of the three sources below mention Supabase.) In Go you do the same two steps yourself: **set the tenant for the transaction**, and let policies filter by it.

## What the sources say

Read on 2026-11-12: [dev.to, "PostgreSQL RLS in Go"](https://dev.to/__8fa66572/postgresql-rls-in-go-architecting-secure-multi-tenancy-4ifm), [common-fate/tenancy](https://github.com/common-fate/tenancy) (README and `tenancy.go`, `executor.go`; the tests, migrations and the SQL definition of `set_tenant` were not read) and [voxire.com](https://voxire.com/blog/postgresql-rls-multitenant-go-earlier version/). They are short; two of the three do not cover many of the topics that matter.

| Topic | What they show |
|---|---|
| Passing the tenant | `SELECT set_config('app.current_tenant', $1, true)` inside the transaction (dev.to, voxire): the third argument `true` makes it **transaction-local**. `common-fate/tenancy` instead checks out a connection and calls `set_tenant($1)` outside a transaction, which is session-scoped in effect. |
| Policy | `ENABLE` **and `FORCE`** row level security (the owner otherwise bypasses it); `CREATE POLICY ... FOR ALL TO app_user USING (tenant_id = current_setting('app.current_tenant_id', true)::bigint) WITH CHECK (...)`. `WITH CHECK` stops a wrong `tenant_id` on insert or update. The application role has no `BYPASSRLS`. |
| Pools | Transaction-local settings do not leak between requests. voxire also shows a session-level `SET`, which contradicts its own advice. dev.to says to use transaction pooling with PgBouncer and never statement pooling. |
| Missing setting | With `current_setting(name, true)` an unset value is `NULL` and the query returns no rows. Without the second argument it raises an error. The dev.to migration phase that treats an unset value as "allow all" is **fail-open**. |
| Performance | Only anecdotes: voxire claims under 1 ms overhead on indexed tables, dev.to has small benchmarks. Nothing on caching the setting lookup. |
| Testing | dev.to: Testcontainers and a test that a foreign tenant gets `sql.ErrNoRows`. No pgTAP in any source. |
| Warnings | Keep superuser out of application connections; jobs that must cross tenants need a dedicated `BYPASSRLS` role; RLS does not fix a wrong policy, shared tables or caches; views need `security_invoker = true` (PostgreSQL 15 and later). |

**`common-fate/tenancy`** is small (about 20 stars, no releases, MIT). From the code I read: a failure of the reset call is swallowed in `Close`, so a connection could return to the pool still carrying a tenant; `GetID` and `FromContext` panic if nothing was opened; every `Conn` call checks out a new connection. **We should not depend on it.** The part we need is about forty lines.

## What we already know from our own work

From the earlier review of the TypeScript runtime (verified then in code and on PostgreSQL 17.6): the `robotelos_runtime` role was created with `BYPASSRLS`, so RLS there protected nothing; and a custom setting reads as an **empty string** (not `NULL`) after it has been set locally once on a connection, so a policy must use `NULLIF(current_setting('robotelos.account_id', true), '')`.

## What was built, and how it differs from the first sketch

- `account_id` on every conversation table, set from the conversation's home account. Migration `0002` was edited in place (nothing was deployed); later changes are new migrations.
- `robotelos_conversation_homes(conversation_id, account_id)` is outside RLS so that the store can learn the account from a conversation id before it opens the tenant transaction. It reveals only that mapping.
- The store sets `robotelos.account_id` with `set_config(..., true)` at the start of **every** transaction (`Update`, `View`, `Wait`, `Receipt`, `Create`). `Create` takes the account from the context (`store.WithAccount`) and fails closed without one.
- Every store call carries a scope in its context: `store.WithAccount` for a principal's account, `store.AsSystem` for the server's own work. The store refuses a call with no scope (`store.ErrNoAccount`), and a call whose account is not the conversation's home account gets not found (`store.ErrNotFound`), the same answer as for a conversation that does not exist (issue #410).
- Policies use `(SELECT NULLIF(current_setting('robotelos.account_id', true), ''))`, `FOR ALL TO robotelos_app`, with `USING` and `WITH CHECK`, and `FORCE ROW LEVEL SECURITY`.
- `robotelos_worker` has no `BYPASSRLS` since migration `20261213121804`. It is granted only the queue and execution tables and reaches them across accounts through its `worker_*` policies, so it cannot read conversation data (tested). The decision between a narrow role and a general `BYPASSRLS` role went to the narrow role.
- The tables for the assistant's participation in a call (migration `20261216200418_participation_store.sql`, robotelos/robotelos#533; nothing uses them yet) have three roles of their own, all without `BYPASSRLS`. `robotelos_participation` works for one account at a time, with the same `account_isolation` policy as `robotelos_app`; it deletes nothing, and a restrictive policy keeps it from writing `written_off`. `robotelos_participation_sweeper` reads a few columns of all accounts through `participation_sweep` (with `closing_at`, which only a trigger writes) and writes nothing. `robotelos_participation_operator` (a person's login, one per person) sees all accounts but only activations that are not `ended`, may change only `state` and `updated_at` of a `closing` activation to `written_off`, and inserts into `robotelos_participation_write_offs`, whose trigger makes the write-off (no update, no delete). The controller and the sweeper have no right on that table. None of the three has a right on a conversation, goal or operation, and no other role has a right on these tables.
- The journal and the receipts are **append-only for the application** by grant (no `UPDATE`, no `DELETE`), which is tested.
- **What the tests prove.** pgTAP: roles and flags, RLS enabled and forced on every table (a new table with an `account_id` and no policy fails), isolation between two accounts, an empty or missing account matches nothing, a wrong-account write is refused, history cannot be changed. Go: the whole store suite runs with the application connected as `robotelos_app`.
- **What it does not prove.** The store derives the account from the conversation, so RLS here guards against queries that forget a condition and against bugs that mix conversations of different accounts. Who may enter a conversation is still decided by the membership checks in the server (INV-13).

## The design as first sketched

**Pattern.** In Go, one helper opens the transaction and sets the tenant first:

```go
func WithTenant(ctx context.Context, db *sql.DB, account string, fn func(*sql.Tx) error) error {
    tx, err := db.BeginTx(ctx, nil)
    ...
    defer tx.Rollback()
    // transaction-local: it ends with the transaction and cannot leak through the pool
    if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, account); err != nil { ... }
    if err := fn(tx); err != nil { return err }
    return tx.Commit()
}
```

The conversation store already runs every operation in a transaction, so the setting goes into `Update`, `Create` and `View`.

**Policy.**

```sql
ALTER TABLE robotelos_conversations ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_conversations FORCE ROW LEVEL SECURITY;
CREATE POLICY account_isolation ON robotelos_conversations
  FOR ALL TO robotelos_app
  USING      (account_id = NULLIF(current_setting('robotelos.account_id', true), ''))
  WITH CHECK (account_id = NULLIF(current_setting('robotelos.account_id', true), ''));
```

A missing or empty setting gives `NULL`, the comparison is never true, and the query sees nothing (fail-closed). Wrapping the call as `(SELECT NULLIF(current_setting(...), ''))` lets PostgreSQL evaluate it once per statement instead of per row; that is common advice, but not in the sources and not measured by us.

**Roles.**
- An owner role runs migrations and owns the tables; applications never log in as it.
- `robotelos_app`: no `BYPASSRLS`, not the owner, only the grants it needs. The gateway and the control role use it.
- Work that crosses tenants (a worker claiming the next agent turn from any account) gets its own narrow role, with access to the queue table only; after it claims a row it opens a tenant-scoped transaction for the actual work. Prefer this to a general `BYPASSRLS` role.

**Schema.** Every conversation table needs an `account_id` column (`robotelos_conversations`, events, members, receipts, pending approvals), because a policy that joins to the conversation row costs a lookup on every row. Today the account lives only inside the first event's content (`home_account`). Because nothing is deployed yet, migration `0002` can be changed instead of adding a migration on top.

**An important caveat: RLS is a backstop, not authorization.** A Robotelos conversation has participants from **different accounts** (parties, other organisations). Row ownership is per **home account**, and the participants are checked by the application (INV-13: attribution is not authority). So the gateway authorizes the caller first and then opens the transaction **in the conversation's home account**; RLS makes sure that a bug in that code path cannot read another account's rows, which is what it is good for. It does not replace the membership checks.

**Failure policy.** A missing tenant is an error in Go (the helper refuses an empty account) and returns nothing in SQL (fail-closed). Never an "allow all" branch.

## Testing it (where pgTAP pays off most)

pgTAP is a good fit because the guarantees live in the database, not in Go. See `db/tests/` and `features/local-development.md`.
- `policies_are`, `policy_cmd_is`, `has_role`, and `rolbypassrls = false` for `robotelos_app`.
- `relrowsecurity` **and** `relforcerowsecurity` are true on every conversation table (a test that lists the tables, so a new table without RLS fails).
- Isolation: as `robotelos_app`, set account A, insert; set account B, `is_empty('SELECT ... FROM robotelos_conversation_events')`; with no setting, empty; `WITH CHECK` refuses an insert with the wrong `account_id`.
- A Go test that a store operation without an account fails before touching the database.

## Decisions that were open (now taken)

1. `account_id` and the roles were added, and RLS was turned on together with the queue (done).
2. Cross-tenant workers use a narrow role (done).
3. **Done since** (this point first read "still open"; checked 2026-11-25): RLS on the existing execution tables, migration `db/migrations/20261113120400_execution_rls.sql`; see the next section.

## Execution tables (migration 20261113120400)

`robotelos_executions`, `robotelos_execution_events` and `robotelos_dispatch_outbox` carry `tenant_id` and are under the same kind of policy
(`tenant_isolation`, bound to `robotelos.account_id`). The split of duties follows from it:

- `robotelos_app` admits and reads executions of one account (`Admit`, `Get` open a tenant-bound transaction); it can insert but never update.
- `robotelos_worker` claims across accounts (`Claim`, `Complete`, `MarkUnknown`, `Release`, through `WithWorkerDatabaseURL`) and may update the
  projection and the outbox and append events, but it cannot create an execution.
- `FORCE` is not set on these tables, so the owner (the migration role, the single-connection dev setup) still works. The services never run
  as the owner. Test: `TestExecutionsAreSeparatedByAccount`.
