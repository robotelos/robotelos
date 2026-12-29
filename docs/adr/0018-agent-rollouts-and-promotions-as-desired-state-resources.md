# ADR 0018: Agent rollouts and promotions as desired-state resources

- **Status:** Accepted, 2026-11-25 (owner decision O7 of the architecture consolidation). Proposed 2026-11-18; the direction (desired state over commands, one way to do each thing, a small CLI) is the project owner's.
- **Implemented:** partly. The `AgentRollout` and `Promotion` resources, the canary and blue/green mechanism (decision 16, slices 1 to 4), preview versions (decision 17) and stored permissions with the environment policy (decision 18) are built; decision 13 is reserved and not built, and parts of 18 are not built. See "Amendments" at the end.
- **Date:** 2026-11-18
- **Amended by:** [ADR 0063](0063-one-assistant-address-and-the-release-it-follows.md) (2026-12-28), for assistant conversations (decision 1); [ADR 0065](0065-goals-belong-to-an-owner-conversations-are-streams.md) (2026-12-29), for goal runs: the split is stable per owner, not per conversation (decision 8).
- **Scope:** How a user says "this agent should run this version in this environment", and "this release should move to the next environment", in the Control API and the CLI. It does not decide any rollout strategy beyond `immediate`.
- **Depends on:** ADR 0013, 0014, 0015 and `api/proto/robotelos/controlplane/v1/platform.proto`.
- **Evidence:** the current `Deployments` and `Promotions` services and the `robotelos deploy`, `promote` and `deployment ...` commands; `robotelos agent apply -f`, which already treats an agent as a file; the Argo Rollouts documentation (Rollout spec, AnalysisTemplate and AnalysisRun, traffic management, the kubectl plugin), and the Kargo source (`akuity/kargo`, Apache-2.0, commit a307dec of 2026-11-16: `api/v1alpha1` types and the core-concept, freight, verification and promotion-window guides), all read on 2026-11-18. Ideas only; no Kargo code is copied.

## In short

**Problem.** Users changed what runs through commands (deploy, promote, rollback), each with its own flags. Upcoming needs (canary share, pauses, gates) would each add flags, and nothing was declarative or watchable.

**Options.**

- Keep commands and add flags
- A file format for the command arguments
- Two kinds of resource, AgentRollout and Promotion
- One desired-state resource applied with `robotelos apply`

**Decision.** Putting a version into an environment is a resource with a spec (what we want) and a status (what is true), applied with `robotelos apply -f`. The old deploy and promote commands go away once the resources exist.

## Context

Today a user changes what runs by calling a command: `deploy <agent> <version> --env dev`, `promote <agent> <version> --from dev --to prod`, `deployment rollback`, `deployment revoke`. Each command takes its own flags (`--expected-generation`, `--expected-target-generation`, `--comment`) and the server records the call as a *deployment* or *promotion* row.

This has three problems.

1. **The flags do not scale.** The next needs are known: a canary share, pauses, a list of gates, a progress deadline, what makes a rollout abort. Each becomes another flag on a command that already takes eight, and a different way of spelling the same thing in the console, the REST API and CI.
2. **There is no object to point at.** "What should `support` run in `prod`?" is answered by the newest row in a history. A deployment is a verb in the past tense, so it cannot be diffed, kept in Git, reviewed, applied twice with the same result, or watched for status.
3. **The words overlap.** Users cannot tell *deploy* from *deployment* and *promote* from *promotion*, because one name stands for both the action and the record.

Argo Rollouts solves the same problem inside a cluster. A single `Rollout` object carries the desired version and the strategy (canary steps such as `setWeight`, `pause`, `analysis`; or blue-green with pre- and post-promotion analysis). Its status reports the phase and why it is paused. Reusable checks are separate resources (`AnalysisTemplate`, an `AnalysisRun` per use). Old ReplicaSets are the history, and the CLI (`get`, `promote`, `abort`, `retry`, `undo`) edits or reads that object. New capability arrived as new fields on the object, not as new commands. We take the pattern, not the feature set.

## Decision

1. **Desired state is a resource, and the CLI has one way to change it.** The interface for putting a version into an environment is an object with a `spec` (what we want) and a `status` (what is true), applied with `robotelos apply -f`. Once the resources exist, the CLI loses `deploy`, `promote`, `deployment rollback`, `deployment revoke` and the other commands that only edit a spec (owner decision, 2026-11-18: several ways to do the same thing is confusing). What remains is small and uniform: `apply`, `get`, `delete`, and the decisions that cannot be a spec edit (decision 3). See decision 14.

2. **`AgentRollout` is a resource per agent and environment.** `AgentRollout` `support/prod` exists once. It is named after Argo Rollouts' `Rollout` because it plays the same part: the desired version, later a strategy, and the progress of getting there. Its spec is the desired state; the rows we now call deployments become its **revisions** (history), each with the generation it produced.

   ```yaml
   apiVersion: robotelos.io/v1
   kind: AgentRollout
   metadata:
     account: acme
     agent: support
     environment: prod
   spec:
     version: 7                 # the immutable agent version to run
     paused: false              # stop applying further changes; the current version keeps running
     strategy:
       type: immediate          # the only type in this ADR; the field is reserved for later types
     revisionHistoryLimit: 20
   status:
     observedGeneration: 12
     phase: Ready               # Accepted, Progressing, Distributed, Applied, Ready, Degraded
     conditions: []             # type, status, reason, message, lastTransitionTime
     currentVersion: 7
     previousVersion: 6
   ```

   `metadata.generation` increases on every change to `spec`. `status.observedGeneration` is what the fleets last reported. The two are never merged: *distributed* is not *applied* and *applied* is not *ready*, as today.

3. **A promotion is a record the system derives from applying a rollout; it is not authored.** Users write one kind to change what runs, the `AgentRollout`, in every environment. What happens next depends on the target environment's **promotion policy**, which is data:
   - **No gate** (the default for `dev` and `stg`): the apply takes effect at once, as a new generation.
   - **Gated** (the default for `prod`): the apply does **not** change the rollout. The server creates a `Promotion`, returns the rollout unchanged with `status.pendingPromotion` set, and the CLI prints `agentrollout/support/prod generation 3 unchanged; promotion/<id> awaiting approval`. When the promotion is approved, the rollout gets its new generation; if it is rejected or cancelled, nothing changes.
   - **Records, not edits.** A `Promotion` is an immutable statement of what was asked and what it relied on (`agent`, `version`, the digest, the requester, the evidence that satisfied the policy) with a status that follows today's states (`awaiting_approval`, `approved`, `applying`, `succeeded`, `failed`, `rejected`, `cancelled`). It is read with `get promotion(s)` and decided with `approve`, `reject` and `cancel`; it is not an `apply` kind. The `RequestPromotion` RPC stays for API clients and creates the same record.
   - **One pending promotion per agent and environment.** Applying the same version again returns the pending one. Applying a different version **supersedes** it: the earlier promotion becomes `cancelled` with the reason "superseded", because the latest declared intent wins.
   - **The policy lives on the `Environment`, not in the rollout file** (`Environment.spec.promotion`: whether approval is needed, which upstream environment's passing `Evaluation` counts as evidence (default: the previous enabled environment), who may approve). Only maintainers and owners may edit it. The reason is Kargo's: it keeps auto-promotion a project-level setting because anyone able to edit a stage but not to promote would otherwise grant themselves the right. A developer who may apply rollouts must not be able to switch the gate off by editing the file.
   - **Who may do what.** A developer may apply a production rollout, which only *requests* a change. Approving needs the approver role, as today. A request and its approval are recorded with who, when and why. Whether a maintainer may approve their own request is a policy field (default: no).
   - **A decision is not an edit of any spec.** It is written by a different principal than the requester, so it stays a verb on the promotion, recorded in the audit trail.
   - There is one path to a gated environment and it passes through a promotion, so direct writes of `spec.version` on a gated `prod` never take effect on their own.

4. **Rollback, abort and retry are edits and status, not new commands with new parameters.**
   - *Rollback* is setting `spec.version` to a version in the revision history. There is no separate command.
   - *Pause* is `spec.paused`. *Revoke* is `spec.revoked: true` (nothing is served; the version stays in the spec). Amended 2026-12-04 (issue #62): it was `spec.version: null`; see the amendment "Revoke is explicit" below.
   - A rollout that failed or stalled is reported in `status` (phase and conditions with a reason). Nothing about it is a spec field, so re-applying the same file is always safe and a no-op if nothing changed.

5. **Concurrency uses the resource's own version, not a per-command flag.** `--expected-generation` and `--expected-target-generation` become the standard precondition: an apply or update that carries the `generation` (or an entity tag) it was based on is refused with `Aborted` if the resource moved. A plain `apply -f` without it is last write wins on the spec and is recorded as such.

6. **Reusable checks are separate resources later, and evidence stays as it is.** Argo's split of `AnalysisTemplate` (how to measure) from `AnalysisRun` (one result) is the right shape for Robotelos gates, but this ADR does not build it. The existing `Evaluation` record (`eval record`) remains the evidence a promotion policy can require. A later ADR may add a `Gate` template that produces evaluations automatically.

7. **Strategy is reserved here and designed in decision 16.** `spec.strategy.type` accepts `immediate` only until decision 16 is built.

8. **Naming: a promotion changes what an environment should run; the `AgentRollout` is that environment's desired state and how far the fleets have got.** Kargo draws the same line: a *promotion* changes the desired state of a stage, and making the actual state match is left to a GitOps agent. In Robotelos the fleet agent plays that role. We adopt the split, and we retire *deployment* as a user-facing noun, because it is the word users confuse with *deploy*:
   - **A promotion** is what applying a rollout to a gated environment creates (decision 3). There is no *source* field to write: the policy names the upstream environment whose evidence counts, and the promotion records which one satisfied it.
   - **AgentRollout** is the resource that holds the result and its progress (`status.phase`, per-fleet observation, revisions). It is read, not issued: `robotelos rollout status`, `rollout history`, `rollout rollback`, `rollout resume`, `rollout revoke`. (Corrected 2026-12-04 to match the code: the CLI reads with `get rollout|revisions` and acts with `apply`, `advance rollout`, `approve`, `reject`, `cancel`, `can-i`, plus `revoke rollout AGENT ENVIRONMENT [--generation N]`, the verb over `spec.revoked`; see decision 14.)
   - There is no `deploy` or `promote` command in the CLI (decision 14). Every environment is changed by `robotelos apply -f` with a rollout file; a gated environment answers with the promotion that now awaits approval.
   - The `Deployments` service and the REST routes stay for existing API clients (decision 9); the CLI does not keep them. The word *deployment* then appears only in those compatibility names.
   - Argo Rollouts uses *promote* for "continue past a pause". Robotelos's meaning is "change what an environment runs". The docs say so, and a rollout leaves `paused` by applying it with `paused: false`.
   - **Why not make `Promotion` the resource that holds the state.** A promotion is an event: there are many per environment over time, each immutable once decided, each with its own requester, approver and outcome. State is one object per agent and environment that changes by generation. Merging them would make either the history unreadable or the state unstable. Kargo keeps them apart too: `Promotion` is the event and `Stage` holds the current freight and history.
   - **Why `AgentRollout` and not `AgentDeployment`.** It follows Argo Rollouts, whose `Rollout` carries the version and the strategy. It leaves no *deploy* / *deployment* pair to confuse. It does not collide with the Kubernetes `Deployment` kind. `AgentDeployment` would have kept the confusing noun. The choice changes names only.

9. **Compatibility.** The existing RPCs (`DeployAgentVersion`, `RollbackDeployment`, `RequestPromotion`, ...) and their REST routes stay and are implemented on top of the resources, so no client breaks. `RevokeDeployment` and its route `POST ...environments/{env}:revoke` are **removed** (2026-12-04, issue #62: greenfield, no compatibility); `RevokeAgentRollout` (`POST .../rollout:revoke`) replaces them. New RPCs: `ApplyAgentRollout`, `GetAgentRollout`, `ListAgentRollouts`, `ListAgentRolloutRevisions`, `ApplyEnvironment`, `RevokeAgentRollout`. The CLI no longer maps each RPC to a command (decision 14); its test instead checks that every resource kind can be applied, got and deleted, and that nothing else changes desired state.

10. **Fleet sync is unchanged.** The fleet snapshot is derived from the resources as it is derived from the rows today (ADR 0015). Nothing in a cluster is touched by this ADR.

11. **Verification is recorded per release and environment, and gates the next one** (Kargo: `verifiedIn`). After a promotion reaches Ready, the environment is *verifying* until the evidence the policy requires has been recorded. A release that is verified in `dev` becomes available to promote to `stg`; one that failed is not. Today's `Evaluation` records are the evidence. Two additions from Kargo: a **soak time** (a release must have been Ready in the upstream environment for a minimum time) and **one promotion at a time per environment**: a second promotion queues until the first has settled, instead of being refused with `Aborted`. The generation precondition of decision 5 stays for edits to the spec.
12. **A verification override skips evidence and soak time, and nothing else.** For a hotfix, an approver may override the evidence and soak requirement for one version in one environment: the promotion is created with the override recorded (who, why), and still needs the approval the policy asks for. The release must still exist. This is Kargo's "manual approval" rule, renamed here because in Robotelos *approval* means a person's decision on a promotion, and Kargo's means "skip verification". It keeps a hotfix path from becoming a second, unaudited path.
13. **Reserved, not built:** *auto-promotion* (a policy that promotes a newly verified release to the next environment), *promotion windows* (freeze and allow periods), *fan-out across fleets* with `maxConcurrent` and `maxFailures` (an environment served by many fleets is rolled out in batches and stops on too many failures; Kargo does this for its targets), and *auto-rollback* to the last verified release on a failed verification. Each is an additive field on the environment policy or the promotion. Kargo ships auto-rollback only in its paid edition, which tells us it is the hardest of the four to get right.

14. **The CLI is small and uniform.** After this ADR the commands that change or read desired state are:
   - `robotelos apply -f FILE` creates or updates any resource (`Agent`, `AgentVersion`, `AgentRollout`, `Evaluation`, `Environment`, later `Fleet` and `RuntimePool`); it prints what changed, or that nothing did. `Promotion` is not an apply kind.
   - `robotelos get KIND [NAME]` reads one resource or a list, with `-o json|yaml` and `-w` to watch status until it settles; `robotelos delete KIND NAME` removes one where deletion exists (no rollout deletion exists yet; it is designed in [design-delete-rollout.md](../architecture/design-delete-rollout.md)).
   - `robotelos approve promotion ID` and `robotelos reject promotion ID` record a decision by a person other than the requester (decision 3). `robotelos cancel promotion ID` withdraws one.
   - `robotelos revoke rollout AGENT ENVIRONMENT [--generation N]` stops serving by setting `spec.revoked: true` on the current spec, as a pause command would set `spec.paused` (2026-12-04, issue #62). It is the verb over a spec field, not a second way to carry other state. `robotelos delete rollout` is designed in [design-delete-rollout.md](../architecture/design-delete-rollout.md) and is not part of this ADR.
   - Evidence is recorded by applying an `Evaluation` resource, not by `eval record`.
   - The account, login, `dev` and `db migrate` commands are unrelated and stay.
   Built so far (2026-11-18, including decision 3: applying a production rollout derives the promotion; the `Promotion` apply kind is gone; the policy is still the service's default gate, not yet the `Environment` data): `apply` for `Agent`, `AgentVersion`, `AgentRollout`, `Evaluation` and `Environment`; `get` for agents, drafts, versions (with their release), environments, rollouts, revisions and promotions; `approve`, `reject` and `cancel`. `Fleet` and `RuntimePool` are not resources yet, so `fleet ...` and `pool ...` keep their verbs until they are. Removed as soon as the resource commands exist: `deploy`, `promote`, `deployment status|history|rollback|revoke` (revoke returns in 2026-12-04 as `revoke rollout`, see decision 14), `eval record`, `promotion show|list`, `agent version create` and `agent release show` (read through `get`), `env enable|disable` (an `Environment` resource), and the `fleet` and `pool` verbs (the `Fleet` and `RuntimePool` resources). No aliases: this is a proof of concept, and two spellings of one action are what we are removing. Existing scripts must move to `apply`; the REST and gRPC API are unchanged.

15. **Labels and annotations on every resource; label selectors on lists; no field selectors.**
   - `metadata.labels` and `metadata.annotations` are string maps on every resource kind, stored as `jsonb` columns with a GIN index on labels. Keys and values follow the Kubernetes rules (a key is an optional DNS prefix and a name of at most 63 characters; a value at most 63 characters), because users already know them. Annotations are not queryable and are limited to 256 KiB in total.
   - Applying a file **replaces** the labels and annotations with what the file says; it does not merge. This keeps a file the whole truth.
   - **A change of metadata is not a change of spec.** It does not raise `generation`, create a revision, write an outbox event or change a fleet snapshot. It is audited.
   - A list (`get KIND -l SELECTOR`, `labelSelector` on the list RPCs) takes the Kubernetes selector grammar: `a=b`, `a==b`, `a!=b`, `a in (x,y)`, `a notin (x,y)`, `a` and `!a`, joined by commas. The numeric `>` and `<` forms are refused.
   - **The selector is evaluated in PostgreSQL, not in Go.** A small internal package parses it (with `k8s.io/apimachinery/pkg/labels`, so the grammar is not re-implemented) and translates the requirements into parameterised SQL on the `jsonb` column. Filtering after the query would break paging and counts. Row-level security still applies, so a selector only ever sees the caller's account.
   - **Safety.** Keys and values travel only as query arguments; the SQL text is built from fixed fragments and depends on the operators, never on user text. The only interpolated name, the column, must be a plain identifier. The condition is a parenthesised conjunction with no OR, so it can only narrow what the transaction may already read. It knows nothing about accounts: a list runs it inside `core.InTx` as `robotelos_app`, so row-level security bounds it, and a list is never run as `robotelos_control` with a user-supplied selector. Size limits: 2 KiB of text, 16 requirements, 50 values per set, 64 labels per resource.
   - **Field selectors are not offered.** A list takes typed filters of its own (environment, state, agent) where they are useful.
   - `k8s.io/apimachinery` is imported by that one package only; no other package in the platform module sees a Kubernetes type.
16. **Canary and blue/green are one mechanism: a stable release plus an optional candidate with a share and a match. Not a feature-flag product.** Status: slices 1 to 4 built. The slices, the tests and the open decisions are in [the implementation plan](../architecture/canary-and-blue-green-plan.md).
   - **What exists.** The data database holds one pointer per account, agent and environment (`serving_releases`: the release a conversation uses, with a forward-only generation). The earlier version (`apps/agent-runtime`) solves the same problem with a feature-flag service: an OpenFeature provider (Flagsmith) evaluates an `agent_routing` flag for a targeting key and returns a *variant key*; a table maps `(agent, environment, variant_key)` to an agent version; and each thread's first decision is stored in a thread-assignment table, so a thread keeps its version. The admin UI manages variants and assignments. The part worth keeping is the **sticky assignment** and the **variant to version map**. The part to leave out is the external flag service with its targeting rules, segments and UI.
   - **The data plane** (`serving_releases` gains four columns, all or none: `candidate_release_id`, `candidate_digest`, `candidate_percent` (0 to 100) and `candidate_match` (a label selector, possibly empty); a check says the candidate differs from the stable release, and the existing forward-only trigger covers the whole row, so stable and candidate always change together and atomically). A release is chosen **once, when a conversation starts**: the candidate if the conversation's match holds *and* a stable hash of its id falls within `candidate_percent`, otherwise the stable release. The chosen release id and `variant` (`stable` or `candidate`) are stored on the conversation, so a conversation never changes version mid-way (a conversation is durable, which a pod is not). Compiled releases are immutable and never removed while a conversation pins them, so a rollback does not break running conversations. Whether a rolled-back, still-running conversation moves to the stable release at its next turn is a policy field (`pinned: keep` or `drain`), default `keep`.
   - **Canary** is `percent: 5`, then 25, 50, 100. **Blue/green** is the same row with `percent: 100` and a `match` that selects test traffic (for example the `team=qa` claim of the user's token; the share applies within the match): the candidate (green) is exercised by test conversations only, and the flip is applying the new version as the stable one (a single generation change). The previous release stays in `compiled_releases`, so going back is one apply. There is no separate blue/green machinery.
   - **Targeting without a rules engine.** `candidate_match` reuses the label selector of decision 15, evaluated by the data plane in memory (`labels.Selector.Matches`) against **attributes the server knows and a client cannot choose**: the account, the channel, the caller class and labels set by the account on the conversation at creation by an authenticated caller. A client-supplied header is never a targeting input, so an end user cannot opt in or out of a canary. There are no per-user rules, no segments, no schedules.
   - **The control plane.** `spec.strategy` becomes `immediate` (today), `canary` (`steps: [{percent: 5}, {pause: 10m}, {percent: 25}, ...]`, optional `match`) or `blueGreen` (`match`, `autoPromote: false`). The spec stays constant while a rollout progresses, as in Argo Rollouts; a controller advances `status.currentStep` and **publishes the effective split** (stable, candidate, percent, match) to the fleet snapshot, with its own sequence number that feeds the pointer's forward-only generation. A new `spec.version` while one is in progress replaces the candidate (latest intent wins); `spec.paused` freezes the step; applying the stable version again is an abort, and the candidate share goes to zero in one step. A step's `pause` waits for the clock or for a person (`robotelos apply` with the next step released); automatic promotion needs a gate, and the gate is the evidence of decision 11 (evaluations and, later, error and quality rates per variant).
   - **Observation.** Every conversation, turn and metric carries the release digest and variant, so stable and candidate can be compared. The fleet reports the pointer's generation as now; the status gains the per-variant conversation counts when the data plane reports them.
   - **Pluggable decision.** The data plane asks one small interface, `Select(ctx, conversation) (release, variant)`, whose default is the percentage-and-match rule above. A deployment that already runs a flag service could provide an OpenFeature-backed implementation of the same interface. We do not build, host or manage flags.
   - **Not in scope:** user-facing flag management, per-user targeting, experiments with statistical analysis, and a traffic split between more than two releases.
17. **A draft is tested on dev as a preview version, which can never be promoted.** Status: built (2026-11-18).
   - **Why not test the draft itself, or in `dev` unmarked.** `dev` is the first step of the promotion path, and what runs there is the evidence production relies on. An unnumbered, moving draft would make that evidence meaningless. The earlier version keeps a `draft` environment apart from `dev` for this reason. The first design here was the same (a fourth environment that follows the draft). It was replaced because it needed changes to the environment catalog, the data database constraints, the fleet snapshot and the release tables, and a preview version reuses all of them.
   - **What a preview is.** A numbered, immutable version with status `preview` and its own release, built from the draft by `AgentVersion` with `spec.preview: true` (the API's `CreateAgentVersionRequest.preview`). It takes the next version number, never becomes the agent's current version, and is returned again while the draft is unchanged. If the draft has not changed since a *published* version, that version is returned: it is already testable.
   - **Where it runs.** In `dev` only. Applying it to `stg` or `prod`, deploying it, rolling it back there, or requesting a promotion of it is refused with a precondition failure that says it is a preview. A published version cannot use a preview as a sub-agent.
   - **The way to production.** Publishing after a preview makes a new published version. If the draft is unchanged, its release is byte for byte the one that was tested (the same digest, so what was tested is what ships), but evidence is per version: the published version must run in dev and be evaluated itself before a promotion is accepted.
   - **Cost.** Previews take version numbers (gaps in the published sequence) and stay in the history; a retention rule for old previews is not built. The permission to build one is `agents.update`.
18. **Permissions are fine-grained and stored in Postgres; approval is a policy of the environment. Not OPA, for now.** Status: built, except per-account customisation of the role table (2026-11-18).
   - **What the earlier version has** (`apps/web/supabase/migrations`): the same five roles, an `app_permissions` enum of dotted names (`agents.deploy`, `deployments.manage`, `environments.manage`, `approvals.review`, `agents.read` ...), a `role_permissions` table that maps roles to permissions, and a `has_permission(user, account, permission)` function. The mapping is seeded once for the whole installation; I found no per-account customisation of it. API access from outside goes through gateway-issued tokens and an *exposure binding* that fixes the account, never a claim in the token.
   - **Built.** The three fixed levels in the code are gone. Every operation asks for a permission by name, and a role holds it when `role_permissions` says so (`core.Require`; the table already existed for `invites.manage`). The seeds reproduce the old behaviour: every role reads (`agents.read`, `deployments.read`, `promotions.read`); owners, maintainers and developers author (`agents.create`, `agents.update`, `versions.publish`, `agents.deploy`, `evaluations.record`, `promotions.request`); owners and maintainers review and administer (`promotions.review`, `deployments.manage`, `environments.manage`). `promotions.review` covers approving and rejecting, and is not called `approvals.review` because the earlier version uses that name for approving a tool call in a running conversation. A refusal names the role and the permission. Changing the table changes the answer at once (tested). A requester still cannot approve their own promotion. `ListPermissions` (REST `GET /api/v1/accounts/{id}/permissions`) and `robotelos can-i [PERMISSION]` let a person ask before trying.
   - **The environment policy is built.** `environments` carries `promotion_requires_evaluation`, `promotion_requires_approval`, `promotion_approver_roles` and `promotion_min_approvals`; production is gated by default (an evaluation, one approval from an owner or maintainer) and the others are not. `SetPromotionPolicy` (REST `PUT .../environments/{env}/promotion-policy`, `robotelos apply` of an `Environment` with `spec.promotion`) needs `environments.manage` and is audited; saving the stored policy again creates no version and no audit entry. A role must hold `promotions.review` **and** be named by the environment to approve or reject; several approvals must come from different people and one rejection ends a waiting promotion. A promotion that waits is decided under the policy as it stands when it is decided.
   - **Not built.** Account owners granting permissions to roles in their own account (`account_role_permissions`, row-level security by account, audited), and an API to edit `role_permissions`. Today the table is changed by whoever operates the database.
   - **OPA.** Not now. The question is one decision per call (may this user approve this promotion in this account), the data it needs is already in the database, account owners must change it themselves, and each added service is something to run, secure and test. If a customer later needs central, attribute-based policy across products, the service calls one `Authorizer` interface (user, account, permission, resource attributes), whose default is the Postgres check and whose alternative implementation could ask OPA.

## Comparison with Kargo (revisited after decision 3)

| | Kargo | This ADR |
|---|---|---|
| **State and event** | `Stage` holds the current freight and history; `Promotion` is the event | `AgentRollout` holds the state and revisions; `Promotion` is the event |
| **Who writes a promotion** | A user (`kargo promote`) or the system: auto-promotion creates `Promotion` resources when a policy allows | The system, when a rollout apply meets a gated environment. Kargo's auto-promotion is the precedent for a derived promotion |
| **Where the policy lives** | Project-level (`ProjectConfig`), not on the `Stage`, so that someone who can edit a stage cannot enable auto-promotion for themselves | On the `Environment`, editable only by maintainers and owners, never in the rollout file. Same reason |
| **Who may promote** | Kubernetes RBAC: the permission to create a `Promotion` | Roles: a developer requests, an approver decides |
| **Human approval of a promotion** | Not in the open-source edition. A `wait-for-approval` step (minimum approvals, approvers by claim or role) exists only on the Akuity Platform. Kargo's `approve` means "skip verification" | Built in: awaiting approval, approve, reject, with the decision audited. Kargo's `minApprovals` and claim- or role-based approvers are the natural next fields |
| **Verification** | `AnalysisRun` after a promotion; verified freight may go downstream; soak time | Evaluation evidence from the upstream environment; soak time reserved (decision 11) |
| **What moves** | Freight, a bundle of artifacts | One agent version; a bundle is an open question |
| **Promotion mechanics** | A configurable pipeline of steps (git, helm, Argo CD, ...) | None: the promotion only moves the desired version and the fleet pulls it |
| **Rollout across clusters** | Targets with `maxConcurrent` and `maxFailures` | Reserved (decision 13) |

What we take: derived promotions, policy outside the authored resource, per-environment gates, soak time. What we leave: the step pipeline, which exists because Kargo has to write to Git and call other systems, and Robotelos does not.

## Alternatives considered

- **Keep commands and add flags.** Cheapest now; each new need adds a flag, and nothing is declarative. Rejected for the reasons in the context.
- **Only a file format for the command's arguments** (a `deploy.yaml` read by `robotelos deploy`). It fixes the flag count but gives the server no object, no status and no history to watch. Rejected.
- **Two authored kinds, `AgentRollout` and `Promotion`.** What the first version of this ADR proposed. It is correct but makes users author two things for one intent ("production should run version 3"). Replaced by decision 3: one authored kind, with the promotion derived.
- **One resource with a pending slot in its spec** (`spec.version` plus a proposed version awaiting approval). It puts workflow state in the spec and makes approval a write to a spec by a second person, which breaks "spec is the owner's intent, status is the system's report". The derived record keeps both clean.
- **Keep `deploy` and `promote` as shortcuts next to `apply`.** Cheaper for users who know the old commands, but it is the second way to do one thing, and each shortcut needs its own flags and tests. Rejected by the owner.
- **Use Argo Rollouts itself.** It manages pods and traffic inside one cluster. Robotelos's unit is an agent version that points at a shared runtime pool (ADR 0014); a new version changes no Kubernetes object. A pool could still become a Rollout when its image changes, which is independent of this decision.

## Consequences

- One object answers "what should run where" and can be reviewed, stored in Git, applied twice and watched. The console's Management view reads the same objects.
- The API grows one authored kind, a read-only record and an environment policy. The old RPCs stay, so there are two ways to do the same thing for a while.
- Revision history needs a limit and a retention rule, because every rollout revision keeps a record.
- The distinction between `generation` (desired) and `observedGeneration` (reported) becomes visible to users, which is what the synced or out-of-date view of ADR 0015 needs anyway.
- Policy on `prod` moves from a code path to data, so it must be tested as data: who may edit, who may approve, what happens when the policy changes while a promotion is awaiting approval.

## Tests (first, against real PostgreSQL)

(Decision 16 will add its own: the split is stable per conversation and close to the percentage over many conversations; a match that no client input can satisfy; the candidate and stable pointer never disagree; a rollback leaves running conversations on their release.)

1. Applying the same `AgentRollout` twice produces one generation, not two.
2. A stale `generation` is refused with `Aborted`, and the stored spec is unchanged.
3. Applying a `prod` rollout under the default policy changes nothing and returns a pending promotion; approving it creates exactly one generation; rejecting or cancelling it creates none. Applying the same version again returns the same promotion; applying another version supersedes it.
3a. With a policy that has no gate, a `prod` apply takes effect at once. A developer cannot edit the policy; a maintainer can. A change of policy while a promotion awaits approval has a defined result.
3b. The evidence rule: a version without a passing `Evaluation` in the policy's upstream environment produces no promotion and a precondition failure that says what is missing.
4. A rollback by editing `spec.version` to a history version produces the same fleet snapshot as `RollbackDeployment` does today.
5. Each existing RPC still returns what it returned before (contract tests), now served from the resources.
6. `status` never reports Ready before a fleet's observation says so (extends the existing convergence tests); a partitioned fleet shows `Progressing` or `OutOfSync` per ADR 0015 and recovers.
7. A policy change while a promotion is awaiting approval has a defined, tested outcome.
8. Every resource kind has exactly the CLI verbs `apply`, `get` and `delete` (plus the decision verbs below), and no other command edits a spec.
9. A release not verified in `dev` cannot be promoted to `stg`; a soak time that has not elapsed blocks it; a manual approval lifts the verification and soak requirement and is recorded with its reason.
10. Two promotions to one environment run one after the other, in order, and neither is lost.

11. For every selector form, the rows PostgreSQL returns are exactly the rows `labels.Selector.Matches` accepts, for arbitrary label sets (a differential test against the library, with a fuzz test that no accepted selector produces SQL with a wrong number of parameters).
12. Hostile selectors and columns (quotes, comments, `OR`, semicolons, placeholders, oversized input) are refused or stay data; the SQL contains only known tokens for any accepted selector (fuzzed); and against a table with row-level security, no selector returns another account's row and the table survives. Every list that takes a selector repeats the cross-account test against its real table.
13. A label or annotation change leaves `generation`, the revision list, the outbox and the fleet revision unchanged, and is audited.

## Open questions

- Whether the console and the docs keep the word *deployment* anywhere once the CLI no longer has it (decision 8 retires it as a noun).
- Whether a promotion may carry a *set* of agents that must move together (Kargo's freight is a bundle of artifacts). The compiled release of one agent is already a content-addressed unit; bundles are not needed until an agent and its sub-agents must be promoted atomically.
- Whether `Environment` becomes a resource per account (needed for the promotion policy) or the policy lives in account settings.
- Whether approval comments and the evidence list belong in the promotion's spec or in its status.
- How long revisions are kept, and whether an old version that a revision references can ever be deleted.
- The shape of a canary for conversations (decision 7), which needs its own ADR.

## Amendments (2026-11-25)

Status changed from Proposed to Accepted by the project owner (consolidation decision O7). Checked against the code on 2026-11-25 (read, not run):

- **Implemented.** Services `AgentRollouts` (`ApplyAgentRollout`, `GetAgentRollout`, `AdvanceAgentRollout`, `ListAgentRolloutRevisions`) and `Promotions` (`RequestPromotion`, `GetPromotion`, `ListPromotions`, `ApprovePromotion`, `RejectPromotion`, `CancelPromotion`) in `api/proto/robotelos/controlplane/v1/platform.proto`. Migrations of the control chain: `20261118190000_rollout_strategy.sql`, `20261118200000_rollout_progress.sql`, `20261118210000_rollout_table_names.sql`, `20261118170000_promotion_policy.sql`, `20261118290000_promotion_states.sql`, `20261118160000_preview_versions.sql`, `20261118150001_permissions.sql`. On the data plane the stable and candidate pointers and the per-conversation pin are in `releasestore` and `runtime/dataplane/internal/split/router.go` (`db/data/migrations/20261118190000_release_candidate.sql`, `20261118200000_conversation_releases.sql`).
- **Not implemented.** Decision 13 (auto-promotion, promotion windows, fan-out across fleets), as the decision itself says. Of decision 18: per-account customisation of the role table and an API to edit `role_permissions`. The status sentence of each decision in the body (dated 2026-11-18) remains the detailed record; it was not re-verified line by line.
- **Added by later decisions, recorded elsewhere.** A release pins its execution strategy (`goal_task` or `react`, ADR 0020); a release whose strategy the data plane cannot run is `Blocked`, not served. A rollout, a changed canary share, a promotion and a rollback take effect for new conversations without a restart of the gateway or the engine (requirement R-DYN, ADR 0023). Whether a pinned sub-agent must itself be deployed in the environment is open (ADR 0023, open point).
- **Open details that stay open:** every item under "Open questions" above.

### 2026-11-26: declarative files for every authored resource

Agreed by the owner. TARGET, not built. It widens decisions 14 and 9; the design, its points (DO1 to DO24, mostly decided) and the slices are in [the authoring contract, section 5.5](../architecture/robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md) and the MA-DECL stories of [the task list](../architecture/robotelos-agent/ROBOTELOS-AGENT-TASKS.md).

- **Added kinds.** `Model`, `Prompt`, `Skill`, `McpServer`, `McpServerBinding`; later `Persona`, `MockUser`, `Channel`.
- **Added verbs.** `diff` and `init KIND`, next to `apply`, `get` (with `-o yaml` that re-applies unchanged) and `delete`.
- **References.** `spec` holds the author's intent as written; the server resolves each dependency reference and records the result in `status`. Applying again a reference without a version moves it to the newest version; with a version it stays. "Re-applies unchanged" therefore means no change when the newest versions equal the resolved ones. This does not change `spec.version` of an `AgentRollout`, which is always required and always a number (amended 2026-12-04: omitting it no longer stops serving; see "Revoke is explicit").
- **Removed commands.** The per-type `create` and `update` commands, each only once its apply kind exists. `set-credential`, `sync-tools`, tool call, test run, `approve`, `reject` and the rollout commands stay verbs.
- **Unchanged.** The API stays typed per-resource services; the existing create and update RPCs stay. For CLI parity an apply kind counts as the way for Create and Update.
- **Decided later on 2026-11-26.** Names are immutable and `agent update` goes; a reference to an archived resource fails on every agent write (running rollouts unaffected); where someone changed a resource in the UI, the applied file wins (decision 5), `diff` shows it and apply reports what it overwrote. Changed bindings roll out on the connection instead (ADR 0032, design open).
- **Also decided on 2026-11-26.** `AgentVersion` is renamed to `AgentRelease` on every visible surface before the new kinds (tables may stay); `AgentVersion` and `Evaluation` are read-only in round-trip; apply reports who wrote the overwritten state, when and through which surface; the existing `metadata.generation` input precondition stays and `get` writes `generation` only into `status`; a pending approval shows the requested `spec.version` plus `status`, and applying again creates no second request.
- **The rename, decided on 2026-11-26.** One message `AgentRelease` merges today's `AgentVersion` and the `AgentRelease` wrapper (DO22). The rename is a clean break with no old names in API, MCP, CLI or UI (DO23); this is an exception to "existing RPCs stay" above and to decision 9.

### 2026-12-04: Revoke is explicit (issue #62)

Decided by the owner; the design is [design-delete-rollout.md](../architecture/design-delete-rollout.md), section 4. It replaces "revoke is `spec.version: null`" (decision 4) and the removal of the revoke command (decision 1) as follows. Earlier text above is left as written.

- `AgentRolloutSpec` has `revoked` (bool, default false), like Argo Rollouts' `spec.paused` (its `pause` command patches `spec.paused`; abort is status). `spec.version` is required in every apply; without it the apply is `INVALID_ARGUMENT` ("spec.version is required").
- `revoked: true` stops serving: state `REVOKED`, generation +1. The rollout keeps its stable version in the spec, so `get -o yaml | apply` is round trip safe, and `status.state` shows `REVOKED`. `revoked: false`, or applying a new version, serves again.
- A revoke takes no strategy, steps or pause. The version must be the stored stable one. In production a revoke is never a promotion. It does not cancel a pending promotion: if that promotion is approved later it applies a version and serves again (known gap, not solved here).
- The verb over the field is `RevokeAgentRollout` (`POST .../rollout:revoke`), the CLI command `robotelos revoke rollout AGENT ENVIRONMENT [--generation N]`, the MCP tool `revoke_agent_rollout` and a Stop button in the UI. The old `RevokeDeployment` RPC and its route are removed (greenfield, no compatibility).
- Status: the backend (field, apply rules, RPC) is built; the CLI verb, the MCP tool and the UI button are part of the same change.

### 2026-12-13: a binding change rolls out on the same release (issue #448, step one; owner decision 2026-12-12)

Amends decisions 2, 3 and 16. Built for dev and staging only.

- **Decision 2.** `AgentRollout.spec.connections` names, per MCP server of the release, the binding version an environment uses (`server`, `bindingVersion`, `scope` = `environment` or `default`; the scope must be the binding that applies to the environment). Applying the same connections, or none, writes nothing. Naming another binding version for the release that serves writes exactly one new generation of the same release, a revision of kind `rebind`: the release tag and digest do not change. An older binding version may be named; that is how a binding is rolled back. A server not named keeps what its generation pins. A read-back (`GetAgentRollout`) holds what the generation pins for `spec.version`. Migration `20261213165949` counts `agent_rollouts.connections_revision` in the generation guard so that a rebind is a generation.
- **Decision 3.** Not changed yet. A gated environment refuses connections that differ from what it runs (`FailedPrecondition`); approving a binding change in production is step two of issue #448.
- **Decision 16.** A binding-only change runs at once: with a canary or blue/green strategy it is refused, and while a candidate runs a binding change of either release is refused. A new candidate may only name the binding versions it would be pinned with now. A canary between two bindings of one release is not built (the data plane keys by release id).
- Rollback is unchanged: it picks another release, and a `rebind` revision restores its connections as the stable slot.
- No data-plane runtime effect is claimed: the fleet snapshot carries the new connections, but the fleet's `Activate` drops them and the data plane reads none (see `docs/architecture/plan-binding-rollout.md`).
- Surfaces: Platform API, CLI (`apply -f`, `get rollout` prints the pins) and a read-only row in the console. The MCP server has no rollout apply tool today; that gap is not closed here.

### 2026-12-15: a revoked rollout can be deleted with its history (issue #63; TARGET, gated)

Decided by the owner on 2026-12-15. The design is [design-delete-rollout.md](../architecture/design-delete-rollout.md), sections 2, 3 and 7. Not built. It is not built before a live kind check (below). Earlier text above is left as written: decision 14 ("no rollout deletion exists yet", "`robotelos delete rollout` ... is not part of this ADR") and the open question on how long revisions are kept were true when written.

- **Decision.** A `REVOKED` rollout may be deleted, with all its rows: the rollout, its revisions (also those a promotion names), its observations and its connections. A rollout that serves is refused with `FAILED_PRECONDITION`. A second delete answers `NOT_FOUND`. The delete is audited and writes an outbox event; these are the lasting trace. Their names are fixed in the build design, not here: the reconciler tells fleets only about `deployment.changed` (`runtime/controlplane/internal/reconcile/reconcile.go:317`), and any other event type reaches no fleet (`reconcile.go:348`), so a new event type would reach no fleet.
- **Verbs.** `DeleteAgentRollout` (`DELETE .../rollout`), `robotelos delete rollout AGENT ENVIRONMENT`, an MCP tool and a UI action (design, section 4).
- **Why.** Without it, `DeleteAgent` is refused for ever once an agent was rolled out, and so are the prompt and the model its release uses. The install test needs the whole chain: revoke, delete the rollout, delete the agent, the prompt and the model (issue #64 depends on #63).
- **Gate.** What the fleet does when a rollout row disappears is UNKNOWN. So are applying the same rollout again after a delete, a promotion pending or `applying` at delete time, and how the fleet is told that a rollout is gone (event routing). A live kind check answers them first. The check ran on 2026-12-15 with raw SQL deletes and gave partial answers; the results are in the design, section 3 ("Result of the live kind check (2026-12-15)"). The delete is still not built: it waits for the decisions that section leaves to the build design.
- **Data rule.** This is a named exception to the no-delete rule of `db/AGENTS.md`. It needs a new `DELETE` privilege for `robotelos_app`; see [ADR 0031](0031-version-retention-and-purge.md), note of 2026-12-15.
