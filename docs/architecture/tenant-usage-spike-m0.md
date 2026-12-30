<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Tenant usage: spike M0, findings

> Status: PLAN | 2026-12-03 | Findings of reading `main` at `0d3bf784`. No code was run and no test written; every claim is from reading the files named. It grounds milestone M0 of the tenant usage design (`tenant-usage-and-billing.md`, on branch `docs/tenant-usage-design`).

## 1. Does every model call reach the telemetry seam? (U0.1)

**By reading: yes, for this module.** The only calls of `genkit.Generate` are in `runtime/internal/models`, and each sits inside `callTelemetry.observe` (`telemetry.go:56`):

| Caller | Role label | Site |
|---|---|---|
| `Models.generate` (interpreter, chooser, narrator, planner) | `interpreter`, `chooser`, `narrator`, `planner` | `models.go:193` (`generateRaw`, `models.go:200`) |
| `Models.sendTools` (ReAct step) | `react` | `tools.go:135` |
| `Models.Complete` | `complete` | `complete.go:56` |

Everything else that says `Generate` (`evalkit`, `narrator`, `evals/wrappers.go`, `robotelos-eval/pacer.go`) is an interface or wrapper that ends in these three.

Who opens `models.Models`: the data plane engine role (`dataplane/engine_role.go:232`, narrator and planner), the gateway's goal agent (`gateway/agents.go:32`, interpreter, narrator, chooser), and the evaluation tools (`robotelos-eval`, `e2ecli`). The control plane's `controlplane/models` service only stores model configuration; it calls no model. **There is no authoring-assistant call path in this repository**, so the traffic class `authoring` has no writer. The slice should not define it until one exists.

A test is still needed (U0.1): a fake provider behind each of the three entry points, asserting one span and, later, one usage row per call. Reading is not proof, and a new `genkit.Generate` outside the seam would pass unnoticed.

## 2. What the seam knows, and what a usage row needs

`observe` receives role, provider, model, a request digest and the provider's `GenerationUsage`. It records **input and output tokens only** (`telemetry.go:62-78`). A usage row (design 4.1) also needs:

| Needed | Available at the seam? | Plan |
|---|---|---|
| `account_id` | No. The context carries no account. | Carry it in the context, set where the turn begins. |
| conversation, turn, agent version | The turn's span carries conversation and turn ids (`protocol/server/server.go:561`), not the context values. | Extend the per-turn `telemetry.ModelUsage` (`WithModelUsage`, `server.go:565`) into a usage origin: account, conversation, turn, attempt, agent version, traffic class. |
| traffic class | No. | Set by the caller that knows the origin: the server (a deployed release is `live`), the playground, the eval kit (`evaluation`). A call whose context has no origin fails a test rather than defaulting to `live`. |
| cached and reasoning tokens | Genkit's `GenerationUsage` has `CachedContentTokens`, `CacheWriteTokens` and `ThoughtsTokens`; the seam ignores them. | Record them; they are part of, or beside, the input and output counts (see the comment in genkit's `gen.go`), so the rating must say which it uses. |

## 3. Three corrections to the design

1. **`source_key` cannot be a provider call identity.** `observe` never sees one, and a retried turn is a new, billed call. The key is `(turn id, attempt, ordinal of the call in the attempt)`. "A retry writes once" then means the same *write* repeated writes once (a crash after the insert), not that a re-executed turn is free. Section 4.1 of the design is corrected accordingly.
2. **A failed call has no usage.** `observe` counts tokens only when `err == nil` (`telemetry.go:61`), but a provider can bill a call that failed on our side (timeout after the answer). The row for such a call is written with zero tokens and status `failed`, not skipped, as for `unmetered`. The real consumption is unknown, and the design must say so on the page's footnote.
3. **The reporting path cannot reuse the observation stream.** `FleetObserve` and `ReportStatusSeq` carry the **whole current set** with an epoch and a sequence and replace the previous set (`fleetsync/sequenced.go:17-23`). Usage is additive and must survive an agent restart (a new epoch), so it needs its own unary call with its own cursor, next to `ReportStatus` and `ReportPools` in `api/proto/robotelos/fleet/v1/fleet.proto`, not a new kind in the observation set.

## 4. Open and not verified

- **[unverified]** Whether the fleet agent can read the data database, or only the data plane process can. ADR 0013 says the engine never reads the control database and the agent pulls releases; it does not say how the agent would read usage. Two options: the agent reads a table through a read grant, or the data plane exposes a local endpoint the agent polls. To be decided in U0.2 with the owner of the fleet design.
- **[unverified]** Whether an Azure or Ollama response always fills `GenerationUsage`. The `unmetered` status covers it, but the share of unmetered calls decides whether the page is useful; measure it on the live Ollama and Azure paths.
- The latest migration on `main` is `20261126161500` (control) and `20261119180000` (data) on the branch I read, plus `20261203090000_model_provider_ollama.sql` (control); take the next timestamp when writing U1.2 and U4.1.

## 5. Permission shape (U0.3)

A permission is a row in `role_permissions (role, permission)` added by a migration with `ON CONFLICT DO NOTHING`, as `db/control/migrations/20261118180000_audit_permission.sql` does for `audit.read` (owner and maintainer). `usage.read` follows the same file shape.

## 6. Next

U0.1 as a failing test over the three entry points, then the origin in the context (U1.4 depends on it), then the decision of section 4's first point. The design document is amended with the three corrections of section 3 when it is merged.
