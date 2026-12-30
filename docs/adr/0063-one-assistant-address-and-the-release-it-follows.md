# ADR 0063: One assistant address and the release it follows

- **Status:** Accepted, 2026-12-28 (robotelos/robotelos#774). The owner chose decisions 1 to 4 one by one and accepted the ADR with
  decision 5 and the rules added after review.
- **Implemented:** in part. The instance and its primary conversation are in (robotelos/robotelos#593, plan section 3.64): every direct
  conversation a principal starts with a personal agent is the primary conversation, with no new kind of conversation (the owner's
  choice of 2026-12-28; other conversations of an instance can come later). Decision 1 is in for chat (plan section 3.65): a
  conversation with a personal released agent chooses the eligible release at every turn, and its pin stays the record of where it
  started. Moving a running goal between two steps waits until the goal engine admits releases in production. The bucket of
  decision 3 is in (plan section 3.66): the rollout places a personal agent's direct conversations in the bucket of their instance.
  A match over labels of the instance waits for robotelos/robotelos#642, and goals for the engine's admission. The release on the
  Operation row and revocation are later slices of robotelos/robotelos#593; the personalization of an
  instance is robotelos/robotelos#642.
- **Date:** 2026-12-28
- **Amended by:** [ADR 0065](0065-goals-belong-to-an-owner-conversations-are-streams.md) (2026-12-29): instances exist for every agent, goals of every agent move to the eligible release at safe points, and the cleanup keeps an instance while the owner has open goals (decisions 1, 8 and 9).
- **Scope:** What one personal assistant is, how every client of the same person finds the same one and its primary conversation, and
  which release its work runs on as releases change.
  - Out of scope: personalization parameters and resources (robotelos/robotelos#642, #643 to #648); the memory of an assistant
    (robotelos/robotelos#596); the rollout resources themselves (robotelos/robotelos#450).
- **Depends on:** [ADR 0018](0018-agent-rollouts-and-promotions-as-desired-state-resources.md) (rollouts, the per-conversation pin),
  [ADR 0023](0023-agent-visibility-addressing-and-tenant-isolation.md) (directory, owner-only agents),
  [ADR 0049](0049-effective-revision-of-a-release-and-its-connections.md) (effective revision of a pin, Proposed),
  [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md) (the engine owns progression; steps and Operations).
- **Amends**, for assistant conversations only (ordinary conversations keep every rule as it is):
  - ADR 0018 decision 16: a release is chosen once, when a conversation starts, and `pinned: keep | drain`;
  - ADR 0023 decision 1: "conversations already pinned keep their release";
  - ADR 0049 (Proposed) slice S3b and decision 5: the first pin keeps its effective revision whatever the pointer does later;
  - requirement FR-134 of the requirements wiki and the acceptance of robotelos/robotelos#593, which ask that accepted runs keep their
    exact pinned configuration.
  - Not affected: ADR 0025 (per-user credentials) and ADR 0029, which robotelos/robotelos#642 names: they decide how a call is
    authorized, not which release serves it, and an instance changes neither.
- **Evidence:** the code on `main` at f9d943fa, read on 2026-12-28, not run: `db/data/migrations/20261118200000_conversation_releases.sql`
  (pin key account, conversation, agent, environment), `runtime/dataplane/internal/split/router.go` and `pins.go` (first admission
  pins), `runtime/dataplane/engine/types.go` (`AgentAdmitter`: a run reads its conversation's pin at every call, not frozen with the
  input), `runtime/dataplane/engine/bindings.go` and `taskplanner.ApprovalFingerprint` (a yes holds only for the capability version
  and values it was given), `ui/app/workspace/[account]/chat/_lib/threads.ts` (the list of a person's threads is kept in the browser).

## In short

**Problem.** A conversation kept the release it started on for its whole life. A personal assistant has one conversation for months, so it would never get a fix. A person also had no fixed address for their assistant, so a new device started from nothing.

**Options.**

- Keep each conversation on its first release for ever
- Move at once, also in the middle of a run
- Let each release say what happens
- Move the assistant to the current release at a safe point (chosen)

**Decision.** An assistant and all its goals move to the release that is current for them before the next step, never in the middle of one. If a move changes something the person agreed to, they are asked again. The environment is part of the assistant's identity, so test and production assistants are separate. A trial release takes an assistant as a whole, with its chat and its goals.

## Context

A conversation is pinned to the release it was first admitted to, for its whole life (ADR 0018). That suits a session that ends. A
personal assistant has one conversation the person keeps for months: pinned once, it would never get a bug fix, a security fix or a new
feature. The owner does not want old work bound to an old release for ever.

The person also has no stable address for their assistant: which threads exist is kept in the browser (`threads.ts`), so a new device
or a cleared browser starts from nothing. Two issues planned a decision on this (robotelos/robotelos#593 for the address and the
release, robotelos/robotelos#642 for an instance of a shared agent per person); this ADR is the one decision for both.

## Decisions

### 1. Work moves to the eligible release at the next safe point

An assistant's conversation and every goal in it follow the release that the rollout makes eligible for the assistant now (decision 3),
not the release they started on.

- A **safe point** is the start of a step: before the engine makes a model call or sends an Operation. A step already started finishes on
  the release it started on. No Operation is ever sent half under one release and half under another; an Operation that is `UNKNOWN`
  is settled as today, and its lookup uses the release that sent it.
- The engine reads the release at each safe point, as it already reads the conversation's pin at each call (`AgentAdmitter`). For an
  assistant, the admitter answers the eligible release instead of the first pin, and records the release each step ran on.
- A yes holds only for what was asked. The approval fingerprint holds the values a step will send (`approvalFingerprint`): if they
  change, the person is asked again. A release that changes only instructions or the model does not change what an approved step sends,
  and asks nothing again.
- Today a release carries no capabilities: the catalog belongs to the engine (`Config.Catalog`), and a capability's version is pinned in
  the plan. A plan made under the old release stays the plan. When a capability's version changed, the existing gate refuses the send
  (`CAPABILITY_CHANGED`, `fireGate`), the run stops with `capability_changed`, and the goal is planned again, with a new yes where the new
  plan needs one. Once releases carry capabilities (ADR 0058), the same gate applies.
- A revoke wins over the safe point. A step in flight on a release that is revoked sends nothing more (`ReleaseChecker`, as today); its
  next safe point uses the eligible release. When no release is eligible, the goal pauses and the person is told.
- **FR-134** changes from "no silent repinning" to "no silent change of what the person agreed to": moving work is allowed, changing
  an approved action without a new yes is not.
- ADR 0018's `pinned: keep | drain` does not apply to assistant conversations; ordinary conversations keep the first pin and the policy
  exactly as today.
- The Operation row records the release digest and effective revision that sent it, so that the lookup of an `UNKNOWN` Operation uses
  the release that sent it, after any number of moves.

### 2. The environment is part of the assistant's identity

A staging and a production assistant of the same person and agent are two assistants, each with its own primary conversation and, later,
its own memory. Nothing moves between environments. This follows ADR 0023, where the directory is read per environment, and keeps test
data out of real conversations.

### 3. A canary is decided per assistant

When a rollout has a candidate, an assistant is in it or not as a whole. Its chat turns and all its goals run on the same release.

- The share counts assistants. The bucket is today's `split.Bucket`, salted with the candidate's release id as now, over the instance id
  instead of the conversation id.
- The match is evaluated over labels of the instance and its principal (account, environment, principal), not over labels of the client
  a turn came from, so the answer does not change from one device to the next.
- A rollback moves the assistant back at its next safe point under decision 1.

### 4. One instance record for personal and shared agents

An **assistant instance** is the key (account, environment, agent, verified principal). For an owner-only personal agent the principal
is its owner (`AllowedPrincipal`); for an agent shared by many people of an account, each verified principal has their own instance on the
same definition and release. This is the only registry of assistants; robotelos/robotelos#642 keeps only what personalizes an instance.

- Each instance has exactly one **primary conversation**. Resolving it is atomic and idempotent: concurrent first calls from two new
  devices get the same instance and the same conversation; a restart or a cleared browser finds them again.
- Every read is scoped to the caller's account and verified principal. An instance of another principal of the same account is unknown,
  never forbidden (as ADR 0023 decision 4).
- An instance is opt-in per agent (a personal profile). Every goal the instance's principal starts with it, in the primary conversation
  or in another conversation of the instance, follows decision 1. Ordinary sessions, group conversations, task conversations of other
  agents and agent-to-agent calls keep working as today, with the first-pin rule.
- A principal who leaves the account, or an owner-only agent whose `AllowedPrincipal` changes, loses the instance at once: its goals stop
  with the existing reason for a revoked authority, nothing more is sent, and the instance answers "unknown". Its rows are kept for the
  account's retention, not handed to the new owner.
- No process per person: an instance is rows, served by the shared gateway and engine.

### 5. Migration when an agent opts in

- Conversations that exist when an agent opts in stay ordinary conversations with their first pin; none is moved into an instance.
- The primary conversation is created on the first resolve after the opt-in. The browser's list of threads (`threads.ts`) stays a list
  of ordinary conversations; the client shows the primary conversation first.
- An agent that opts out keeps its instances' rows; their goals finish on the release they are on at that moment, under the first-pin
  rule, and no new goal starts in the instance.

## Alternatives considered

- **Bind each goal to its release for ever.** Rejected by the owner: old goals would never get bug or security fixes.
- **Move immediately, even inside a run.** Rejected: a call in flight would be cancelled and planned again, which repeats work and
  questions, and an Operation could be half old, half new.
- **Let each release say whether running goals move.** Not chosen: the safe point already lets fixes reach old goals; a per-release
  switch adds a second policy without a case that needs it.
- **Internal rollover into a new conversation per release.** Rejected: a second register of conversation segments, and the person would
  see the history split.
- **One assistant across environments.** Rejected: staging data would reach production conversations.
- **Canary per goal.** Rejected: one assistant would behave in two ways at once, and a fault of the candidate could not be traced to an
  assistant.
- **Keep the existing binding only.** Rejected: an agent shared by many people would need a second registry later.

## Consequences

- The data database gets an instance table and a primary-conversation link (robotelos/robotelos#593); `conversation_releases` keeps its
  role for ordinary conversations. Each step records the release digest and effective revision it ran on, so a reader of the ledger can
  tell which release did what.
- ADR 0049: the effective revision travels with the release a step runs on, not with a pin made once. A step of an assistant without a
  revision gets no MCP call, as a pin without one does today.
- Evaluations and telemetry name the release per step, not per conversation.
- The rollout's canary statistics for assistants count instances.

## Verification (to build with robotelos/robotelos#593)

- Two new devices of the same principal resolve the same instance and primary conversation concurrently; a cleared browser finds them.
- A principal of the same account gets "unknown" for another principal's instance.
- A release promoted while a goal waits: the goal's next step runs on the new release; a step in flight finishes on the old one; the
  ledger records both.
- A capability whose version changed stops the run with `capability_changed` and the goal is planned again with a new yes; a release
  that changes only instructions asks nothing again.
- A revoke during a step sends nothing more; with no eligible release the goal pauses and the person is told.
- A rollback moves the assistant back at its next safe point; a withdrawn effective revision gives no MCP call; a stale client resolves
  the same instance and sees the steps of the new release.
- The lookup of an `UNKNOWN` Operation uses the release recorded on its row after the assistant moved.
- A canary at 50 % puts whole assistants on one release: every goal and turn of an assistant names the same release.
- A staging and a production instance of the same principal and agent are separate.
- Ordinary sessions, group conversations and agent-to-agent calls keep the first pin (the existing tests stay unchanged).
