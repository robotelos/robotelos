# ADR 0063: One assistant address and the release it follows

- **Status:** Proposed, 2026-12-28 (robotelos/robotelos#774). The owner chose decisions 1 to 4 one by one on 2026-12-28.
- **Implemented:** no. The resolver and the primary conversation are robotelos/robotelos#593; the personalization of an instance is
  robotelos/robotelos#642.
- **Date:** 2026-12-28
- **Scope:** What one personal assistant is, how every client of the same person finds the same one and its primary conversation, and
  which release its work runs on as releases change.
  - Out of scope: personalization parameters and resources (robotelos/robotelos#642, #643 to #648); the memory of an assistant
    (robotelos/robotelos#596); the rollout resources themselves (robotelos/robotelos#450).
- **Depends on:** [ADR 0018](0018-agent-rollouts-and-promotions-as-desired-state-resources.md) (rollouts, the per-conversation pin),
  [ADR 0023](0023-agent-visibility-addressing-and-tenant-isolation.md) (directory, owner-only agents),
  [ADR 0049](0049-effective-revision-of-a-release-and-its-connections.md) (effective revision of a pin, Proposed),
  [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md) (the engine owns progression; steps and Operations).
- **Amends:** ADR 0018 decision 3 (a release is chosen once per conversation) for assistant conversations only; requirement FR-134
  of the requirements wiki (no silent repinning). Both are named in decision 1; nothing else is overridden.
- **Evidence:** the code on `main` at f9d943fa, read on 2026-12-28, not run: `db/data/migrations/20261118200000_conversation_releases.sql`
  (pin key account, conversation, agent, environment), `runtime/dataplane/internal/split/router.go` and `pins.go` (first admission
  pins), `runtime/dataplane/engine/types.go` (`AgentAdmitter`: a run reads its conversation's pin at every call, not frozen with the
  input), `runtime/dataplane/engine/bindings.go` and `taskplanner.ApprovalFingerprint` (a yes holds only for the capability version
  and values it was given), `ui/app/workspace/[account]/chat/_lib/threads.ts` (the list of a person's threads is kept in the browser).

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
- A yes holds only for what was asked. The approval fingerprint already includes the capability's version and the values the step will
  send (`approvalFingerprint`). If the new release changes either, the yes no longer matches and the person is asked again. A release
  that changes only instructions or the model does not change what an approved step sends, and asks nothing again.
- A plan made under the old release stays the plan; a step whose capability the new release no longer offers stops the run with the
  existing reason (`capability_changed`), and the goal is replanned as today.
- **FR-134** changes from "no silent repinning" to "no silent change of what the person agreed to": moving work is allowed, changing
  an approved action without a new yes is not.
- ADR 0018's `pinned: keep | drain` does not apply to assistant conversations; ordinary conversations keep the first pin and the policy
  exactly as today.

### 2. The environment is part of the assistant's identity

A staging and a production assistant of the same person and agent are two assistants, each with its own primary conversation and, later,
its own memory. Nothing moves between environments. This follows ADR 0023, where the directory is read per environment, and keeps test
data out of real conversations.

### 3. A canary is decided per assistant

When a rollout has a candidate, an assistant is in it or not as a whole: its chat turns and all its goals run on the same release. The
canary share counts assistants (a stable hash of the instance id against `candidate_percent`, the match evaluated over the instance's
principal), not conversations or goals. A rollback moves the assistant back at its next safe point under decision 1.

### 4. One instance record for personal and shared agents

An **assistant instance** is the key (account, environment, agent, verified principal). For an owner-only personal agent the principal
is its owner (`AllowedSubject`); for an agent shared by many people of an account, each verified principal has their own instance on the
same definition and release. This is the only registry of assistants; robotelos/robotelos#642 keeps only what personalizes an instance.

- Each instance has exactly one **primary conversation**. Resolving it is atomic and idempotent: concurrent first calls from two new
  devices get the same instance and the same conversation; a restart or a cleared browser finds them again.
- Every read is scoped to the caller's account and verified principal. An instance of another principal of the same account is unknown,
  never forbidden (as ADR 0023 decision 4).
- An instance is opt-in per agent (a personal profile). Ordinary sessions, group conversations, task conversations and agent-to-agent
  calls keep working as today, with the first-pin rule.
- No process per person: an instance is rows, served by the shared gateway and engine.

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
- A new release that changes the version of an approved step's capability asks again; one that changes only instructions does not.
- A canary at 50 % puts whole assistants on one release: every goal and turn of an assistant names the same release.
- A staging and a production instance of the same principal and agent are separate.
- Ordinary sessions, group conversations and agent-to-agent calls keep the first pin (the existing tests stay unchanged).
