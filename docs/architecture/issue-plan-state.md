<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# GitHub issue plan state

> Status: TARGET | 2026-12-19 | Authority and persistence rules for Issues #797 and #798; implementation is partial and tracked by the issues.

## Decision

The issue body is authoritative for its scope and acceptance criteria. One versioned, CLI-managed comment on the same repository-qualified issue is authoritative for the implementation plan and its operational state: stable criterion and task IDs, dependencies, task lifecycle, evidence references, blockers, open decisions, and branch/commit/PR checkpoints. A human-readable Markdown checklist is generated from that comment's structured payload. It is not a second editable copy.

Git contains long-lived specifications, architecture decisions, templates, skills, source code and tests. An implementation plan for a specific issue, its progress, and a local plan cache are not committed by default. Local plan caches must be ignored and are never evidence of remote persistence.

Persisted planning state and code availability are separate facts. The canonical plan can be recovered from GitHub even if a referenced branch or commit is not remotely accessible. A checkpoint says a commit is remotely accessible only when an authorized remote check was observed and cited as evidence.

## Identity and binding

- The plan has a schema version, stable plan ID, positive revision, repository and issue identity, exact issue-body SHA-256 digest, creation/update timestamps, and a digest of its initialization draft.
- Each acceptance criterion has an explicit stable ID, its mapped text, the exact unique source fragment from the issue body, and the task IDs and checks that cover it. Initializing against a different issue body is a stale-plan conflict. Never infer identity from display order or repeated numbering.
- Task-to-criterion links are bidirectional and must agree. Dependencies must point to existing tasks and be acyclic.
- Initialization requires every acceptance criterion to map to a task. Structurally valid saved plans with an uncovered criterion remain readable for recovery; `plan next` reports the gap and `plan validate` fails the completeness check.
- A task marked done needs completion proof or evidence. That state does not mark its criteria passed. A criterion marked passed needs current passing evidence for every declared check, linked to the same criterion and code revision. Partial evidence leaves checks outstanding; not-applicable remains open until an authorized waiver is recorded, even when it has a rationale.
- For an existing criterion without checks, apply the online `acceptance.checks` operation with its `targetId` and a nonempty `checks` list. Use the online `checkpoint.advance` operation to set a different commit and explicitly make prior passing criteria stale. The evidence remains available for review. Ordinary `checkpoint.set` rejects a checkpoint change that would invalidate passing criteria.
- Use `plan next --require-ready --json` as a read-only gate. It emits the status view and exits unsuccessfully while any task is unfinished, a blocker remains, or any acceptance criterion lacks coverage or current verification.
- Evidence stores references and observation time, not copied CI logs or source material. Keep the underlying artifact in its normal system (CI, commit, PR, or document).
- If a reference is too verbose for the comment budget, `evidence.reference` can replace only its locator. Result, check ID, acceptance links, timestamp, and code revision remain immutable. A shortened locator must still resolve to the original evidence; offline reconciliation fingerprints the prior evidence so concurrent edits conflict.

## GitHub persistence and recovery

The authenticated `gh` CLI is the transport. Commands require an explicit repository and issue for writes, pass structured data without shell interpolation, store no credential, and perform no implicit issue, project, close, merge or organization mutations. The managed comment has unique begin/end and payload/projection markers. A parser rejects duplicate or malformed markers, unknown schema fields, edited projections, and payloads above the supported comment size. The rendered comment is limited to 63 KiB, below GitHub's 64 KiB limit. The replayable operation history allows 128 records in v1/v2 and 256 in v3-v5. Either limit can bind first.

Initialization is idempotent for a stable draft and issue body. Repository names are normalized case-insensitively before preview or writes. Existing v1 comments retain their original plan ID; init recognizes that ID using the comment's original repository spelling. It refuses multiple managed comments, malformed state, a foreign owner, changed issue scope/body, or a different draft. Before create, it reads the issue and comments; after create it reads back and validates the unique canonical comment. Before POST, it durably writes a small, permission-restricted pending intent under the ignored workspace `.cache/robotelos-arc/plans/` directory and serializes init attempts with a sibling lock. If the read-after-write cannot find the comment, later init calls remain blocked while the intent exists, even when GitHub comment listing is eventually consistent. Once the comment appears, init reconciles it and removes the intent. If an operator confirms the create did not happen, `plan init --confirm-no-comment` explicitly clears the pending intent before another POST. The intent records only repository, issue, plan, draft and issue-body digests; it is not authoritative plan state and must never be committed.

Read-only recovery (`show`, `validate`, `next`) is available to any identity that can read the issue and managed comment. Comment authorship is checked for edits and explicit reconciliation writes; a reader must not be forced to become the plan owner to inspect or resume work.

Every mutation names a stable operation ID and the revision plus payload digest the caller read. Before v5, the receipt key is the operation ID in epoch zero; in v5 it is `(receiptEpoch, operationId)`. A matching retained key and digest is a successful replay; reusing that key for different input is a conflict. An unmatched expired epoch is rejected. Immediately before PATCH, the CLI re-reads the issue body and canonical comment ID/body; after a successful or ambiguous edit, it reads back and validates the persisted operation. Revision checks detect stale readers but the GitHub comment API has no compare-and-swap, so a concurrent change can still land between the final check and GitHub applying the PATCH. Writers for one issue therefore run serially; the implementation must not claim atomic multi-writer protection.

Schema v3 stores compact JSON and retains the same readable Markdown checklist. The CLI still reads v1 and v2 comments in their original format. To free space in an existing comment, apply `{"operationId":"compact-plan-format","kind":"format.compact"}` through `plan apply` with the current revision and digest. This explicit online operation retains the plan identity, evidence, and all prior operation records. Update the CLI in other agent workspaces before migrating so they can read v3.

A new plan uses the v4 comment format. For an older plan, the explicit online mutation `format.compress` migrates the comment to v4. The typed JSON is stored as one gzip stream encoded in base64. The readable Markdown checklist stays in the same comment. The CLI still displays the full JSON with `plan show`. Both the rendered comment and decompressed JSON have size limits, and the CLI verifies the decoded content against the checklist. Update other agent workspaces before migrating so they can read v4.

`robotelos-arc plan task start|done|block|add` changes one task of an issue or sub-issue. It reads the current revision, digest and receipt epoch itself. `done` needs `--proof`, `block` needs `--reason`, and `add` needs a title and at least one acceptance criterion; it refuses a title that an open or finished task already has unless `--task` names a new ID, so a retry adds nothing twice. A new task makes its passed criteria stale.

`robotelos-arc plan publish` writes a generated status block to the start of the issue body. The block shows every acceptance criterion and task with a check mark, the plan revision and the checked commit. `--done "<start of the text>"` also ticks a check list item that the issue text already has. `plan task` refreshes an existing block. The block ends with a digest of its text. If a person has written text into it, `plan publish` stops instead of removing that text; only clicked check marks are reset. It also stops if the plan comment belongs to another user. After `plan apply`, run `plan publish` again. The managed comment stays the source of truth.

The issue digest covers the scope only. The status block at the start of the body and check marks do not change it; every other byte does. An older CLI build rejects the plan of an issue with a status block.

The CLI reads issues and comments through the GitHub REST API. Claude Code cloud sessions append a fixed attribution line to every issue and comment they write. The CLI ignores exactly that line at the end of an issue body and after the end marker of a plan comment; any other text outside the markers is still rejected as a manual edit.

Schema v5 adds a receipt epoch to bound replay metadata without splitting the authoritative comment. `plan show` and `plan next` display the current epoch; every v5 mutation must include it as `receiptEpoch`. Keep that value unchanged on retries. Old v1-v4 mutations omit the field and remain in epoch zero. Mutation digests preserve the legacy omitted-field encoding. Rotate receipts only through an online `operations.rotate` mutation with the current epoch and `keepReceipts` from 16 through 64, for example `{"operationId":"rotate-receipts-2026-12","kind":"operations.rotate","receiptEpoch":0,"keepReceipts":32}`. The rotation advances the epoch, keeps the requested number of recent receipts including its own receipt, and prunes the older receipts in the same comment edit. A retry of the rotation is recoverable while its old-epoch receipt is retained. An operation whose epoch has expired is rejected even when the caller supplies the latest revision and digest; it cannot be restamped into a new epoch. Offline queues record the epoch at creation, match receipts by `(epoch, operationId)`, and never rotate or restamp queued work. Reconciliation preflights the full queue and persists consecutive already-applied receipts as one cache rebase.

Each checkpoint adds a `remote_commit_access` evidence record. The online-only mutation `evidence.prune` removes the records of earlier checkpoints. It keeps the record of the current checkpoint, every record that a task or acceptance criterion names, and all other kinds of evidence.

The separate `operations.compact` mutation removes per-operation revisions and timestamps while retaining every operation ID and digest for retries. It upgrades v1 to v2 and preserves the schema of later plans. These mutations add a history record. A v1 or v2 plan at its operation limit can still migrate to a compact format when the rendered comment fits within the byte limit.

A plan comment is as public as its issue. Every plan change and every new plan, online or queued, is refused when it holds text that looks like a credential: GitHub tokens, AWS keys, private keys, `sk-` API keys, bearer headers and passwords in URLs. The error does not repeat the text. This catches pasted logs; it is not a full secret scan.

## Offline work and session recovery

Online state transitions persist to GitHub before they are reported successful. Offline work is an explicit mode that records operations in an untracked local cache with the base plan revision/digest, plan ID, canonical comment ID, stable operation IDs, and timestamps. Default cache filenames use lowercase repository names; snapshot and reconcile also resolve a unique prior mixed-case default filename so existing unpublished work remains reachable. If multiple case variants exist, choose one with `--cache`. Offline work does not update canonical state or imply remote persistence. Reconciliation first fetches canonical state and preflights the entire queue, classifying already-applied, replayable and conflicting work before the first PATCH. It rejects a replacement plan or comment, applies only a conflict-free queue prefix, then reads back and verifies. A conflict found before writes leaves the queue unchanged for explicit resolution. Local cache read/modify/write commands take an exclusive sibling lock directory so concurrent processes cannot drop each other's queued operations. A process crash can leave that lock behind; after confirming no writer is active, remove the sibling `.lock` directory and retry. Snapshot initialization refuses to replace an existing cache, which may contain unpublished work.

A fresh checkout or agent session recovers by reading and validating the issue comment, then checking each recorded code checkpoint separately. A remote plan and a remote code checkpoint are reported independently.

## Adoption and retention

Initialization supports exact dry-run preview. Migration from an existing checklist requires a reviewed mapping to the issue's exact acceptance text, tasks, dependencies, evidence references and progress. Publish one canonical comment, verify it from a fresh checkout, then remove the tracked operational plan. If migration is blocked, retain the input only as temporary uncommitted migration data and report the blocker; do not make it the authority again.

Issue #798 skill profiles use versioned Codex, Claude and Copilot assets. Install/update is idempotent and previewable, respects managed-file ownership, preserves user edits, and does not create symlinks or write outside the selected workspace. Skill recovery uses the same canonical issue state and its CLI.

## Implementation record

The Go implementation is in `internal/arcspec/plan` and the `robotelos-arc plan` commands. The CLI supports canonical initialization with durable ambiguous-create recovery, display, ready-task/acceptance-gap reporting with `plan next`, validation, revision-checked online operations, local snapshots and queuing, reconciliation preview, and explicit safe replay. `plan next` reports outstanding required checks independently of task completion, missing verification methods, uncovered criteria and not-yet-authorized not-applicable waivers. Remaining migration and publication work stays in the live #794 issue comment after migration.
