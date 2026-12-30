# Documentation index

> Status: IMPLEMENTED | 2026-12-06 | Verified: every file under `docs/` is listed below exactly once (compared with a directory listing on 2026-12-06 for the files added by the voice marker and recording documents; the earlier check was 2026-12-01), and each class repeats the banner of the document or the status lines of the ADR.

This is the index of all documents under `docs/`: where to start, which document is the authority for which concept, and the
status of every document. The code is the only proof of what shipped; a plan is never evidence that something exists.

- Words (Goal, Task, Run, Operation, Capability, Skill, Tool, Engine, Harness and the rest): [architecture/README.md](architecture/README.md), section 2.
- Status classes (`IMPLEMENTED`, `TARGET`, `PROPOSED`, `PLAN`, `HISTORICAL`) and the rules for adding or retiring a document: [architecture/README.md](architecture/README.md), sections 3 to 5.

## 1. Reading order for a coding agent

1. [`AGENTS.md`](../AGENTS.md) at the repository root, and the nearest nested `AGENTS.md` (`db/`, `harness/`).
2. [PRD.md](PRD.md), section 3: the product invariants.
3. [architecture/README.md](architecture/README.md): glossary, status convention, and **current work** (its section 1).
4. The authority for the concept you are about to change (section 2 below), and the ADRs it names. Read an ADR's `Status` and `Implemented` lines first.
5. For the agent platform (strategies `goal_task` and `react`, capabilities, planning): [architecture/robotelos-agent/README.md](architecture/robotelos-agent/README.md). It names the plans, the task lists and how to pick the next task.
6. [architecture/project-structure.md](architecture/project-structure.md) when you need to know where a package lives.

Implement from `IMPLEMENTED` and `TARGET` documents and Accepted ADRs. Take tasks from `PLAN` documents. Do not implement from `PROPOSED` or `HISTORICAL` documents.

## 2. Where each concept is decided

One authority per concept. Other documents link to the authority and do not restate it.

| Concept | Authority | Also needed |
|---|---|---|
| Product invariants | [PRD.md](PRD.md) section 3 | The built-in agent as a platform customer: [ADR 0030](adr/0030-built-in-agent-as-platform-customer-and-one-goal-authority.md) |
| The built-in Robotelos Assistant; agents offered to every account | [ADR 0033](adr/0033-robotelos-assistant-starts-as-a-react-agent.md); [ADR 0034](adr/0034-provided-agents.md) (deferred, design open) | Stories MA-ASSIST-01 to 06 in [ROBOTELOS-AGENT-TASKS.md](architecture/robotelos-agent/ROBOTELOS-AGENT-TASKS.md) |
| Words and identities (Goal, Task, AgentExecution, Run, Operation, Effect, Conversation) | [architecture/README.md](architecture/README.md) section 2 | Persistence of Task and Effect: [ADR 0026](adr/0026-persistence-of-task-and-effect.md) |
| Engine and Operation ledger | [ADR 0002](adr/0002-engine-owned-progression-and-operation-ledger.md) | As built: [architecture/engine-and-harness.md](architecture/engine-and-harness.md) section 6 |
| Target architecture of the agent platform | [architecture/robotelos-agent/ROBOTELOS-AGENT-ARCHITECTURE.md](architecture/robotelos-agent/ROBOTELOS-AGENT-ARCHITECTURE.md) | Requirements: [ROBOTELOS-AGENT-PRD.md](architecture/robotelos-agent/ROBOTELOS-AGENT-PRD.md) |
| What is implemented of the agent platform | [architecture/robotelos-agent/ROBOTELOS-AGENT-CURRENT-STATE.md](architecture/robotelos-agent/ROBOTELOS-AGENT-CURRENT-STATE.md) | Proofs: the ledger [ROBOTELOS-AGENT-PROGRESS.md](architecture/robotelos-agent/ROBOTELOS-AGENT-PROGRESS.md) |
| The two execution strategies, `goal_task` and `react` | [ADR 0020](adr/0020-two-execution-strategies-goal-task-and-react.md) | Target architecture, section 3 |
| Planning in `goal_task`: Goal Manager, Task Planner, Behavior Tree, typed ports | [architecture/robotelos-agent/DESIGN-DETERMINISTIC-PLANNING.md](architecture/robotelos-agent/DESIGN-DETERMINISTIC-PLANNING.md), [ADR 0027](adr/0027-typed-ports-derivation-and-progressive-disclosure.md) | Roadmap and tasks: [PLANNING-IMPROVEMENTS-ROADMAP.md](architecture/robotelos-agent/PLANNING-IMPROVEMENTS-ROADMAP.md), [PLANNING-IMPROVEMENTS-TASKS.md](architecture/robotelos-agent/PLANNING-IMPROVEMENTS-TASKS.md). Parts: [DESIGN-TASK-CONTRACT.md](architecture/robotelos-agent/DESIGN-TASK-CONTRACT.md), [DESIGN-MULTI-GOAL.md](architecture/robotelos-agent/DESIGN-MULTI-GOAL.md) |
| The `react` strategy | [ADR 0024](adr/0024-react-on-the-operation-ledger.md), [ADR 0021](adr/0021-in-process-step-executor-and-the-harness-message-set.md) | Plan and tasks: [REACT-STRATEGY-PLAN.md](architecture/robotelos-agent/REACT-STRATEGY-PLAN.md), [REACT-STRATEGY-TASKS.md](architecture/robotelos-agent/REACT-STRATEGY-TASKS.md) |
| Capabilities and the capability catalog | [ADR 0019](adr/0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md) | Target architecture, section 8 |
| Harness, execution providers, sandboxes, WebAssembly | [ADR 0022](adr/0022-execution-providers-sandboxes-and-webassembly.md) | Boundary of Runtime, Harness and host: [ADR 0001](adr/0001-runtime-harness-host-and-durability.md). Study behind it: [EXECUTION-INFRASTRUCTURE-STUDY.md](architecture/robotelos-agent/EXECUTION-INFRASTRUCTURE-STUDY.md) |
| Agent authoring contract (AgentSpec, manifest, Control API, CLI) | [architecture/robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md](architecture/robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md) | |
| Protocol SDKs (client, server, test, conformance) | [architecture/sdk-strategy.md](architecture/sdk-strategy.md) | |
| GitHub-authoritative operational plans, evidence references, offline reconciliation and agent recovery | [architecture/issue-plan-state.md](architecture/issue-plan-state.md) | Implementation slices and progress: Issues #794, #797 and #798 |
| Repository-local coding-agent skills, profile installation and recovery | [architecture/agent-skill-installation.md](architecture/agent-skill-installation.md) | Issue #798, parent epic #794 |
| Two servers and their roles | [ADR 0011](adr/0011-two-servers-control-and-data-plane.md) | |
| Databases and the compiled release | [ADR 0013](adr/0013-separate-control-plane-and-data-plane-databases.md) | Requirements: [architecture/hybrid-control-plane-prd.md](architecture/hybrid-control-plane-prd.md) |
| Fleet sync; runtime pools; rollouts and promotions; control plane background work | [ADR 0015](adr/0015-fleet-sync-watch-manifest-and-observation-streams.md); [ADR 0014](adr/0014-shared-runtime-pools-no-workload-per-agent.md); [ADR 0018](adr/0018-agent-rollouts-and-promotions-as-desired-state-resources.md); [ADR 0017](adr/0017-control-plane-background-work-on-postgres-rows.md) | Canary: [architecture/canary-and-blue-green-plan.md](architecture/canary-and-blue-green-plan.md) |
| Control API and its surfaces (web, CLI, MCP server) | [ADR 0012](adr/0012-react-web-and-go-backend.md), [architecture/multi-surface-operations.md](architecture/multi-surface-operations.md) | The contract is the protos under `api/proto/robotelos/controlplane/v1`. Per resource: the slice documents in section 3.5 |
| Agent visibility, addressing, tenant isolation | [ADR 0023](adr/0023-agent-visibility-addressing-and-tenant-isolation.md) | Row level security as built: [architecture/rls-multitenancy.md](architecture/rls-multitenancy.md), `db/AGENTS.md` |
| Fine-grained authorization, delegation, task grants (accepted, not built) | [architecture/authorization/README.md](architecture/authorization/README.md), [ADR 0035](adr/0035-fine-grained-authorization.md) (Accepted) | What is built today: section 1 of that document |
| Party access to agents (people and organizations that are not members) | [ADR 0036](adr/0036-party-access-to-agents.md) (accepted as direction) | Design (proposed): [architecture/authorization/party-access.md](architecture/authorization/party-access.md) |
| Who may give an agent a task, who may talk to it or see a run's interim state; actions and answers on a run without a starter (owner's decisions as default rules of a proposed decision model; Workplace and Publisher modes proposed; engine choice open; ADR not accepted) | [ADR 0050](adr/0050-who-may-give-an-agent-a-task.md) (Proposed) | Reachability as accepted: [ADR 0023](adr/0023-agent-visibility-addressing-and-tenant-isolation.md) decision 5; run ownership: [ADR 0029](adr/0029-delegated-identity-for-engine-calls-to-the-control-api.md) decision 8 |
| Secrets for cloud and edge (envelope store in the fleet, key providers, intake grants, rollout of credentials) | [architecture/design-secrets.md](architecture/design-secrets.md) (draft for the owner's decision; slice 1 is the envelope store in `runtime/dataplane/fleetsecrets`) | Migration: `db/data/migrations/20261204100000_fleet_secret_versions.sql` |
| Conversation protocol (RoboCoP) | [architecture/protocol-v1-proposal.md](architecture/protocol-v1-proposal.md) (specification), [architecture/protocol-slices.md](architecture/protocol-slices.md) (what is built) | Delivery: [ADR 0010](adr/0010-delivery-layer-for-the-protocol.md), [architecture/realtime-delivery-design.md](architecture/realtime-delivery-design.md) |
| RoboCoP naming migration | [architecture/robocop-naming-migration.md](architecture/robocop-naming-migration.md) | UI route and configuration upgrade steps; wire contract unchanged |
| Conversation model: listener, workers, narrator | [architecture/conversation-model.md](architecture/conversation-model.md) | |
| Observability: instruments, attributes, traces | [architecture/observability.md](architecture/observability.md) | [ADR 0006](adr/0006-opentelemetry-api-in-core-packages.md) |
| Measurement, benchmarks, small-model protocol | [architecture/measurement-design.md](architecture/measurement-design.md) | [ADR 0028](adr/0028-measurement-and-the-small-model-benchmark-protocol.md). How to run the delivery benchmarks: [architecture/benchmarks.md](architecture/benchmarks.md) |
| Test layers and the coverage gate | [architecture/test-pyramid.md](architecture/test-pyramid.md); `AGENTS.md`, section "Coverage" | Faults: [architecture/fault-injection-strategy.md](architecture/fault-injection-strategy.md). Acceptance scenarios: [ROBOTELOS-AGENT-E2E-SCENARIOS.md](architecture/robotelos-agent/ROBOTELOS-AGENT-E2E-SCENARIOS.md) |
| Secrets and credentials | No single document. Agent platform: target architecture, section 9. Decisions: [ADR 0005](adr/0005-aws-secrets-and-credential-encryption.md) and [ADR 0016](adr/0016-openbao-as-portable-secrets-backend.md) (both Proposed), [ADR 0025](adr/0025-delegated-credentials-for-mcp-servers.md) (Proposed), [ADR 0029](adr/0029-delegated-identity-for-engine-calls-to-the-control-api.md) | |
| Retention and erasure; scale-out; license | [ADR 0004](adr/0004-retention-erasure-and-gdpr.md); [ADR 0003](adr/0003-scale-out-with-partitioning-replicas-and-citus.md); [ADR 0008](adr/0008-license-strategy.md) | |
| Web application | [ADR 0012](adr/0012-react-web-and-go-backend.md) | Where it stands: [architecture/web-ui-status.md](architecture/web-ui-status.md). Node-free distribution study (proposed): [ADR 0039](adr/0039-web-console-distribution.md) |
| Voice | [architecture/voice-e2e-plan.md](architecture/voice-e2e-plan.md), [architecture/voice-quality-test-plan.md](architecture/voice-quality-test-plan.md) | |
| Repository layout and package ownership | [architecture/project-structure.md](architecture/project-structure.md), [ADR 0033](adr/0033-monorepo-application-boundaries.md) | [Migration plan](architecture/monorepo-migration.md), dependency checks in `internal/architecture` |
| Release versioning, artifacts, publishing and snapshots (accepted 2026-12-03: owner decisions 1 to 10 and decisions 11 to 23 agreed; the manual release job amends decision 2; R1 to R3 built; amended 2026-12-27: decisions 15 and 22, `dev up` runs published images, decided, not built) | [ADR 0037](adr/0037-release-versioning-and-publishing.md) (Accepted) | Plan and tasks: [architecture/release-and-publishing-plan.md](architecture/release-and-publishing-plan.md) |
| Documents and packages marked for deletion | [architecture/robotelos-agent/CLEANUP-MARKED-FOR-DELETION.md](architecture/robotelos-agent/CLEANUP-MARKED-FOR-DELETION.md) | |
| IMS personal assistant: how it joins a phone call, who owns its participation | [ADR 0048](adr/0048-ims-assistant-participation-and-call-control.md) | SIP library: [ADR 0051](adr/0051-sipgo-as-the-sip-library.md) |

## 3. All documents

Every file under `docs/` appears once. The class repeats the document's banner; if they differ, the banner is right.

### 3.1 Top level

| Document | Class | Role |
|---|---|---|
| [PRD.md](PRD.md) | TARGET | Product requirements; section 3 holds the invariants |
| [architecture/README.md](architecture/README.md) | IMPLEMENTED | Glossary, status convention, rules, current work |
| [architecture/project-structure.md](architecture/project-structure.md) | IMPLEMENTED | Repository layout and package ownership |
| [robotelos-main-site-refactor-task-list.md](robotelos-main-site-refactor-task-list.md) | PLAN | Checklist for the full Robotelos rename and visual identity migration |

### 3.2 Decisions (`adr/`)

`Status` says whether the decision holds; `Implemented` says whether the code follows it. Both are copied from the ADR.

| ADR | Decision | Status | Implemented |
|---|---|---|---|
| [0001](adr/0001-runtime-harness-host-and-durability.md) | Runtime, Harness, execution hosts; the durability part is superseded by 0002 | Accepted | partly |
| [0002](adr/0002-engine-owned-progression-and-operation-ledger.md) | Engine-owned progression, one Operation ledger, fencing | Accepted | partly |
| [0003](adr/0003-scale-out-with-partitioning-replicas-and-citus.md) | Scale out with partitioning, read replicas and Citus | Proposed | partly |
| [0004](adr/0004-retention-erasure-and-gdpr.md) | Retention, erasure and GDPR | Proposed | partly |
| [0005](adr/0005-aws-secrets-and-credential-encryption.md) | Secrets and credential encryption on AWS | Proposed | no |
| [0006](adr/0006-opentelemetry-api-in-core-packages.md) | The OpenTelemetry API is allowed in the core packages | Accepted | yes |
| [0007](adr/0007-web-architecture-and-identity.md) | Web architecture and identity; the web hosting part is superseded by 0012 | Proposed | partly |
| [0008](adr/0008-license-strategy.md) | Apache-2.0 for the whole repository | Accepted | yes |
| [0009](adr/0009-genkit-for-model-access-tools-and-skills.md) | Genkit Go for model access; tools, MCP and skills through it are not built (see 0020, 0024) | Accepted for model access | partly |
| [0010](adr/0010-delivery-layer-for-the-protocol.md) | Keep the in-house delivery layer for the conversation protocol | Accepted | yes |
| [0011](adr/0011-two-servers-control-and-data-plane.md) | Two servers: control plane and data plane, each with roles | Accepted | yes |
| [0012](adr/0012-react-web-and-go-backend.md) | Next.js web application with a protobuf-first Go Control API | Accepted | partly |
| [0013](adr/0013-separate-control-plane-and-data-plane-databases.md) | Separate control and data databases; compiled flat release; distribution by pull | Accepted | partly |
| [0014](adr/0014-shared-runtime-pools-no-workload-per-agent.md) | Shared runtime pools, no workload per agent | Accepted | partly |
| [0015](adr/0015-fleet-sync-watch-manifest-and-observation-streams.md) | Fleet sync by watch, manifest and observation | Accepted | partly |
| [0016](adr/0016-openbao-as-portable-secrets-backend.md) | OpenBao as a portable secrets and key backend | Proposed | partly |
| [0017](adr/0017-control-plane-background-work-on-postgres-rows.md) | Control plane background work stays on PostgreSQL rows | Accepted | partly |
| [0018](adr/0018-agent-rollouts-and-promotions-as-desired-state-resources.md) | Agent rollouts and promotions as desired-state resources | Accepted | partly |
| [0019](adr/0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md) | Capabilities as control-plane resources and the release capability list (`goal_task` only) | Accepted | no |
| [0019](adr/0019-personal-profile-avatars.md) | Personal profile avatars | Accepted | yes |
| [0020](adr/0020-two-execution-strategies-goal-task-and-react.md) | Two execution strategies, `goal_task` and `react`, separate and comparable | Accepted | partly |
| [0020](adr/0020-delete-personal-account.md) | Self-service deletion of a personal account | Accepted | yes |
| [0021](adr/0021-in-process-step-executor-and-the-harness-message-set.md) | The in-process step executor and the harness message set | Accepted | no |
| [0022](adr/0022-execution-providers-sandboxes-and-webassembly.md) | Execution providers, sandboxes and WebAssembly | Accepted | partly |
| [0023](adr/0023-agent-visibility-addressing-and-tenant-isolation.md) | Agent visibility, addressing and tenant isolation on the data plane | Accepted | partly |
| [0024](adr/0024-react-on-the-operation-ledger.md) | ReAct on the Operation ledger: mapping, serving connections, secret resolver, lease handling, trace shape (decisions 5 and 9 accepted and 10 added in the fix round) | Accepted | no |
| [0025](adr/0025-delegated-credentials-for-mcp-servers.md) | Delegated credentials for MCP servers (broker) | Proposed | no |
| [0026](adr/0026-persistence-of-task-and-effect.md) | Persistence of Task and Effect: derived from the plan and the ledger, no tables of their own | Accepted | yes |
| [0027](adr/0027-typed-ports-derivation-and-progressive-disclosure.md) | Typed ports, derivation and progressive disclosure | Accepted | yes |
| [0028](adr/0028-measurement-and-the-small-model-benchmark-protocol.md) | Measurement and the small-model benchmark protocol | Accepted | partly |
| [0029](adr/0029-delegated-identity-for-engine-calls-to-the-control-api.md) | Delegated identity for engine calls to the Control API; claim-based Control API tokens | Accepted | partly |
| [0030](adr/0030-built-in-agent-as-platform-customer-and-one-goal-authority.md) | The built-in agent is a platform customer; the engine is the only Goal authority; a revision preserves effects | Accepted | yes |
| [0031](adr/0031-version-retention-and-purge.md) | Version retention: unused old versions are purged by a housekeeping job (one open detail) | Accepted as direction | no |
| [0032](adr/0032-connection-rollout-and-versioned-credentials.md) | MCP connection changes roll out on the connection, with versioned credentials (design open) | Accepted as direction | no |
| [0033](adr/0033-monorepo-application-boundaries.md) | Monorepo application and module boundaries | Accepted | partly |
| [0034](adr/0034-fleet-agent-and-operator-ownership.md) | Fleet agent and Kubernetes operator ownership | Accepted | partly |
| [0033](adr/0033-robotelos-assistant-starts-as-a-react-agent.md) | The Robotelos Assistant starts as a `react` agent; a `goal_task` version later | Accepted | no |
| [0034](adr/0034-provided-agents.md) | Provided agents: one account's agent offered to every account (deferred, design open) | Accepted as direction | no |
| [0035](adr/0035-fine-grained-authorization.md) | Fine-grained authorization: extend the native model, task grants, no relationship store now | Accepted | no |
| [0036](adr/0036-party-access-to-agents.md) | Party access to agents: token exchange, audiences, tool classes, party connections (amends 0029 for them), limits, erasure | Accepted as direction | no |
| [0037](adr/0037-release-versioning-and-publishing.md) | Release versioning and publishing: version from the git tag, GoReleaser, GHCR images and OCI charts, snapshots, signing (all decisions agreed by the owner on 2026-12-03) | Accepted | partly (R1 to R3 built; R4 to R8 not; amendment 2026-12-27 of decisions 15 and 22 not built) |
| [0038](adr/0038-voice-heard-state-and-turn-detection.md) | Voice barge-in: marker of what was heard (V3b: event `robotelos.heard`, command `mark_heard`, bind rule; accepted by the owner 2026-12-06 and 2026-12-07) and turn detection (V3c, Proposed) | V3b Accepted, V3c Proposed | no |
| [0039](adr/0039-web-console-distribution.md) | Web console distribution: keep the Next.js server, no static export, Go-served SPA only on stated triggers (issue #174) | Proposed | no |
| [0040](adr/0040-test-call-audio-recorded-only-at-the-simulated-caller.md) | Test-call audio is recorded only at the simulated caller and never stored in the product (limits, `--environment local` until a DPIA exists) | Accepted | no |
| [0041](adr/0041-metering-and-billing-on-the-openmeter-data-model.md) | Metering, allowances and billing use OpenMeter's data model; OpenMeter runs beside the control plane | Proposed | partly |
| [0042](adr/0042-allowance-exhaustion-and-turn-admission-against-a-lease.md) | An allowance is per feature, exhaustion is a behaviour of the plan, and a turn is admitted against a lease with a buffer | Proposed | no |
| [0043](adr/0043-a2a-go-as-the-a2a-protocol-library.md) | a2a-go as the A2A protocol library, behind one package | Proposed | no |
| [0044](adr/0044-a2a-task-calls-use-a-direct-conversation.md) | An A2A task call runs in a direct conversation with the addressed agent | Proposed | no |
| [0045](adr/0045-cobra-for-command-lines-no-viper-for-now.md) | Cobra for every command line through `internal/clikit`, no Viper for now (issue #337) | Accepted | partly |
| [0046](adr/0046-workload-specific-isolation-profiles.md) | Workload-specific isolation profiles: a ladder of minimum levels, one placement per workload class, refusal instead of downgrade (issue #409) | Proposed | no |
| [0047](adr/0047-booleans-and-prefixes-from-the-environment.md) | Booleans from the environment are parsed with `ParseBool` and junk stops the start; our settings start with `ROBOTELOS_`; the `ROBOCOP_` and voice gateway names are renamed without alias (issue #416) | Accepted | partly |
| [0048](adr/0048-ims-assistant-participation-and-call-control.md) | IMS assistant call topology, participation and profile qualification: an external mixer connects the two people, and Robotelos adds or removes only the assistant (issue #531) | Accepted | no |
| [0049](adr/0049-effective-revision-of-a-release-and-its-connections.md) | One identity for a release and the MCP connections it reaches in an environment; the fleet recomputes it and refuses a mismatch, keeping what serves (issue #480) | Proposed | partly |
| [0050](adr/0050-who-may-give-an-agent-a-task.md) | Who may give an agent a task: a personal agent only its owner, a team agent only the account's members; others may talk but not task; interim state for account members in the conversation (team agent) or the owner (personal agent); actions and answers on a run without a starter are refused; these owner-decided rules are defaults of a proposed per-action decision model; proposed Workplace and Publisher modes; engine choice left open (issue #389) | Proposed | no |
| [0051](adr/0051-sipgo-as-the-sip-library.md) | sipgo as the SIP library for the first IMS topology, behind one package (issue #531) | Accepted | partly |
| [0052](adr/0052-unattended-work-observations-standing-goals-and-successors.md) | Unattended work: the engine stays the only authority; an observation only wakes; signed HMAC ingress per source and account; an undone achieved goal gets a successor, never a reopen; code-derived horizon; a standing goal may use only an allowance that names it; event-triggered standing goals with a firing limit (default 4 per day); reliable schedules after DBOS and Temporal (issue #294) | Accepted | partly |
| [0058](adr/0058-a-capability-carried-out-by-an-mcp-tool.md) | A capability of the product catalog is carried out by an MCP tool pinned in the release: provider-neutral data model per domain, confirmed per-provider mapping, an unreadable result is `UNKNOWN`, a tool reads, and is retried, only if the release owner and the server's hint both say so (issue #954) | Accepted | no |
| [0059](adr/0059-a-graph-of-the-things-capabilities-return.md) | What capabilities return is kept as things with an identity, an owner and a small set of declared relations, in PostgreSQL; a change to one is traced to what rests on it, across goals, and leads to a question; what can be done with a thing follows from its type; the source stays the authority for its content; the capability graph stays derived | Accepted | partly (slice 1 of 4) |
| [0060](adr/0060-personal-connections-and-the-credential-broker.md) | Personal connections and the credential broker: a person's own provider token (calendar, mail) is kept in the fleet store and used only by a broker, for one person and one paired server, when the person is alone with the agent; agents, harnesses and models never see a credential (nothing built) | Accepted | no |
| [0061](adr/0061-a-booking-that-the-provider-confirms-later.md) | A booking that the provider confirms later: "requested" is a result of the step, a cancel is itself a request the provider may refuse, its terms are part of the yes, and a reading, not the event, answers the request (issue #1008) | Accepted | partly (not declared in the product catalog) |
| [0062](adr/0062-terms-in-okf-and-apache-ossie-files.md) | What the types of things mean, the words people use for them and how they relate is kept in files that a person has reviewed (Open Knowledge Format and an Apache Ossie ontology), read into memory; code picks the terms a question needs; a prompt uses them only after a measurement | Proposed | partly (behind a switch that is off) |
| [0063](adr/0063-one-assistant-address-and-the-release-it-follows.md) | One assistant per account, environment, agent and verified principal, with one primary conversation every client finds; its work moves to the eligible release at the next safe point, a canary takes whole assistants, and a yes is asked again only when what it covers changed (issue #774) | Accepted | no |
| [0064](adr/0064-every-client-sees-the-persons-goals.md) | Every goal and standing goal reaches every client and channel of the person as a `robotelos.goal` state event under an opaque handle, a projection of the engine's goal view with a timeline of codes; goals are steered in words, the assistant asks a choice when it is not clear which, and stopping keeps what was booked (issue #594) | Accepted | no |
| [0065](adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) | Every goal, run, standing goal and Operation belongs to an owner (the instance of ADR 0063) for every agent, never to a conversation; only the owner steers and sees them, they are found and reported across every conversation of the owner, and the limit of five open goals goes (issue #594) | Accepted | no |
| [0066](adr/0066-retention-and-erasure-of-things.md) | A kept thing is deleted a period after it is over, with its links and facts, by the retention command; erasure per owner; only then are things kept outside `local` and `dev` | Accepted | yes |
| [0068](adr/0068-specification-templates-ship-with-the-cli.md) | The CLI carries the Systems42 templates and metamodel under CC BY-SA 4.0, with licence text and attribution in the release archive and in every copy | Accepted | no |
| [0069](adr/0069-several-providers-carry-out-one-capability.md) | Several providers carry out one capability: one pin per provider, reads ask all, what follows goes back to the origin, a write goes to one provider named before the yes, none else after an unclear outcome (issue #1149) | Proposed | no |
| [0070](adr/0070-adapters-never-hold-a-provider-credential.md) | An adapter never holds a provider credential: a ticket per operation, a gateway attaches the token and is the only way out; would amend ADR 0060 (issues #1149, #947) | Proposed | no |

### 3.3 Engine, data plane, structure (`architecture/`)

| Document | Class | Role |
|---|---|---|
| [architecture/issue-plan-state.md](architecture/issue-plan-state.md) | TARGET | Canonical issue-comment state, revisions, evidence and recovery rules |
| [architecture/github-backlog-traceability.md](architecture/github-backlog-traceability.md) | TARGET | One typed issue-to-spec trace block, backlog templates and offline snapshot contract |
| [monorepo-migration.md](architecture/monorepo-migration.md) | PLAN | Application entry points, module consolidation, and dependency enforcement |
| [repository-structure-plan.md](architecture/repository-structure-plan.md) | PLAN | Component layout by deployment unit and architecture rules in one place |
| [arc-import-provenance.md](architecture/arc-import-provenance.md) | IMPLEMENTED | Pinned source revision, exact imported tree, historical ID index, ownership and license scopes, and unresolved review rows |
| [monorepo-handover.md](architecture/monorepo-handover.md) | IMPLEMENTED | Coding-agent handover and outstanding verification |
| [engine-and-harness.md](architecture/engine-and-harness.md) | TARGET | The line between engine and harness; how the goal path runs in the processes (section 6 is built) |
| [planner-design.md](architecture/planner-design.md) | TARGET | Planner prompt, proposal contract, repair loop (work items 1 to 5 built; section 3 superseded) |
| [design-date-fields-prompt.md](architecture/design-date-fields-prompt.md) | TARGET | New date instructions of the message interpreter (built in a branch, not merged; speed mark failed and accepted; live check done 2026-12-01) |
| [design-partial-answers.md](architecture/design-partial-answers.md) | TARGET | The engine keeps the valid part of an answer to a question with several fields; both orders book live with qwen3:8b (3 of 3 and 2 of 2 runs) |
| [design-delete-rollout.md](architecture/design-delete-rollout.md) | TARGET; revoke built (#62, PR #89); delete decided 2026-12-15 (#63); live kind check ran 2026-12-15 with partial answers; delete not built, waits for the build-design decisions | Stop and delete the rollout of an agent in one environment: `spec.revoked`, `revoke rollout`, then delete |
| [design-released-agents-answer-chat.md](architecture/design-released-agents-answer-chat.md) | BUILT on `feat/released-agents-chat`; verified once on a local kind install | A released agent answers chat: the gateway admits the conversation to the serving release and a single model call answers with its instructions |
| [conversation-model.md](architecture/conversation-model.md) | TARGET | Listener, workers and narrator; model-written replies, progress, interrupt and cancel |
| [conversation-model-plan.md](architecture/conversation-model-plan.md) | PLAN | Slices and test architecture of the conversation model; slice 0 built |
| [principal-aware-concierge-plan.md](architecture/principal-aware-concierge-plan.md) | PROPOSED | Principal-scoped shared definitions, dynamic personalization, resource resolution, qualification (robotelos/robotelos#640) |
| [interaction-reliability.md](architecture/interaction-reliability.md) | PROPOSED | Research on reliable turn interpretation |
| [queues-and-schedulers.md](architecture/queues-and-schedulers.md) | PROPOSED | The turn queue (built) and a proposal for delayed jobs and schedules |
| [rls-multitenancy.md](architecture/rls-multitenancy.md) | IMPLEMENTED | Row level security with PostgreSQL and Go |
| [work-and-evidence-development-plan.md](architecture/work-and-evidence-development-plan.md) | PLAN | Verified external effects, provider observations, shared text and voice acceptance |
| [work-and-evidence-implementation-tasks.md](architecture/work-and-evidence-implementation-tasks.md) | PLAN | Task list of the plan above |
| [goal-planner-behavior-plan.md](architecture/goal-planner-behavior-plan.md) | HISTORICAL | Superseded by the target architecture; still the definition of the scenario ids S1 to S50 (section 7) |
| [e1-real-composition-plan.md](architecture/e1-real-composition-plan.md) | HISTORICAL (record) | Executed plan of the first real end-to-end slice |
| [deployment-units.md](architecture/deployment-units.md) | HISTORICAL | Superseded by ADR 0011 |

### 3.4 Conversation protocol (`architecture/`)

| Document | Class | Role |
|---|---|---|
| [protocol-v1-proposal.md](architecture/protocol-v1-proposal.md) | TARGET | Specification of the Robotelos Conversation Protocol v1 |
| [protocol-slices.md](architecture/protocol-slices.md) | IMPLEMENTED | Which protocol slices are built, and the backlog |
| [robocop-naming-migration.md](architecture/robocop-naming-migration.md) | IMPLEMENTED | RoboCoP name migration, renamed configuration and upgrade steps |
| [a2a-migration-plan.md](architecture/a2a-migration-plan.md) | TARGET | Plan to bring A2A from the earlier SaaS product into Robotelos (slice 10) |
| [protocol-slice-multimodal.md](architecture/protocol-slice-multimodal.md) | TARGET | Ephemeral progress, presence and option obligations (P1 to P4 built) |
| [realtime-delivery-design.md](architecture/realtime-delivery-design.md) | TARGET | Feed per conversation, sharded wake-ups, guards (F1 to F4 built) |
| [sdk-strategy.md](architecture/sdk-strategy.md) | TARGET | The protocol SDKs and their API rules |
| [design-gateway-end-user-identity.md](architecture/design-gateway-end-user-identity.md) | TARGET; accepted by the owner 2026-12-16; built: slices 1 and 2 (marking and refusal, the end user as principal) | Behind a gateway the verified end user is the principal everywhere; a gateway call without a verified identity token is refused; path checks, client binding, refresh, limits, cut-over (issue #521) |
| [design-gateway-token-exchange.md](architecture/design-gateway-token-exchange.md) | TARGET; accepted by the owner 2026-12-17; built: none | End-user identity tokens issued by the control plane through token exchange (RFC 8693) against identity providers that tenants configure; `private_key_jwt` client authentication; party identities; multi-tenancy hardening (per-account limits, offboarding and erasure, signing key); replaces O8 of the accepted gateway design (issue #521) |
| [slice-3-plan.md](architecture/slice-3-plan.md) | HISTORICAL (record) | Executed plan of the durable conversation service |

### 3.5 Control plane, releases, web (`architecture/`)

| Document | Class | Role |
|---|---|---|
| [hybrid-control-plane-prd.md](architecture/hybrid-control-plane-prd.md) | TARGET | Requirements of the control plane: PostgreSQL authority, fleets, Kubernetes pools |
| [hybrid-control-plane-implementation-plan.md](architecture/hybrid-control-plane-implementation-plan.md) | PLAN | Milestones M1 to M7 |
| [canary-and-blue-green-plan.md](architecture/canary-and-blue-green-plan.md) | PLAN | Canary and blue/green releases; slices 1 to 5b built |
| [plan-binding-rollout.md](architecture/plan-binding-rollout.md) | PLAN | Environment binding changes of MCP servers roll out like releases; draft with open owner questions |
| [release-and-publishing-plan.md](architecture/release-and-publishing-plan.md) | PLAN | Releases, snapshots and local installation: slices R1 to R8 with tasks; R1 to R3 done, R4 to R8 not started |
| [multi-surface-operations.md](architecture/multi-surface-operations.md) | TARGET | One Control API for the web application, the CLI and the MCP server |
| [lock-and-shutdown-audit.md](architecture/lock-and-shutdown-audit.md) | IMPLEMENTED | PostgreSQL locking, migration coordination and graceful shutdown: findings, fixes, shutdown budget, deferred risks (issue #175); bounded shutdown and readiness of the control plane pod (issue #216, slice 1) |
| [typescript-control-api-sdk.md](architecture/typescript-control-api-sdk.md) | PLAN | TypeScript client of the Control API (`sdk/control-api-ts`); steps 2 to 4 built, the web app does not use it yet |
| [stress-test-plan.md](architecture/stress-test-plan.md) | PROPOSED | Fuzz, race, load, soak and data-integrity checks for the Control API and the Conversation API |
| [models-slice.md](architecture/models-slice.md) | IMPLEMENTED | Models resource |
| [prompts-slice.md](architecture/prompts-slice.md) | IMPLEMENTED | Prompts resource |
| [skills-slice.md](architecture/skills-slice.md) | IMPLEMENTED | Skills resource |
| [mcp-servers-slice.md](architecture/mcp-servers-slice.md) | IMPLEMENTED | MCP servers resource and the tools of a skill |
| [mcp-mock-server.md](architecture/mcp-mock-server.md) | IMPLEMENTED | The mock MCP server for tests (`robotelos-mcpmock`): settings, authentication, TLS, fixture file, binding |
| [agents-slice.md](architecture/agents-slice.md) | IMPLEMENTED | Agents resource: authoring (step 6a) |
| [channels-slice.md](architecture/channels-slice.md) | IMPLEMENTED | Workspace channels |
| [personas-mock-users-slice.md](architecture/personas-mock-users-slice.md) | IMPLEMENTED | Personas and mock users (test fixtures) |
| [mcp-clients.md](architecture/mcp-clients.md) | IMPLEMENTED | Using the Robotelos MCP server from Claude or Codex |
| [account-identity.md](architecture/account-identity.md) | IMPLEMENTED | Login, accounts, memberships, invitations |
| [ui-independence.md](architecture/ui-independence.md) | IMPLEMENTED | Record of how the web UI became independent of its starter kit; known visual differences |
| [tenant-usage-and-billing.md](architecture/tenant-usage-and-billing.md) | PLAN | Tenant usage and billing on the OpenMeter data model: usage outbox, report, forwarder, allowances, then plans, subscriptions and invoices (design, slices, tasks) |
| [tenant-usage-and-billing-plan.md](architecture/tenant-usage-and-billing-plan.md) | PLAN | Implementation plan for tenant usage and billing: corrections to the design, slices S1 to S9, the S1 task list, test architecture, tracks, pull requests, risks, open questions, responsibilities and actors |
| [allowance-admission-plan.md](architecture/allowance-admission-plan.md) | PLAN | Implementation plan for slice S9 (ADR 0042): exhaustion behaviour per plan and feature, the allowance state, the bound, leases for turns, engine runs and voice calls, milestones M0 to M9 with tasks, edge cases, rollout, open points; nothing built |
| [allowance-admission-issues.md](architecture/allowance-admission-issues.md) | PLAN | Sixteen issue drafts for slice S9 in implementation order, with a dependency graph; none filed |
| [usage-and-billing-product-review.md](architecture/usage-and-billing-product-review.md) | PLAN | Product review of the usage and billing plans (S1 to S9) and their issue drafts: main gaps, capabilities checked against the pinned OpenMeter, and the edits it caused |
| [tenant-usage-spike-m0.md](architecture/tenant-usage-spike-m0.md) | PLAN | Spike M0 of the tenant usage design: does every model call reach the telemetry seam; findings |
| [tenant-usage-spike-openmeter.md](architecture/tenant-usage-spike-openmeter.md) | PLAN | OpenMeter spike results: dedup, tenant and user balances, latency, drain rate, open questions |
| [web-ui-status.md](architecture/web-ui-status.md) | PLAN | Where the web UI stands, and its open tasks |
| [web-slices-on-control-plane.md](architecture/web-slices-on-control-plane.md) | PLAN | The web slices on the control plane; steps 2 to 6a done |
| [admin-ui-plan.md](architecture/admin-ui-plan.md) | PLAN | Platform administration pages; backlog of the eight routes not yet in `ui/app/admin` |
| [agent-playground-plan.md](architecture/agent-playground-plan.md) | PLAN | Agent Playground (text and voice); P1 built |
| [control-plane-poc.md](architecture/control-plane-poc.md) | HISTORICAL (record) | As-built record of the control plane proof of concept, 2026-11-17 |

### 3.6 Voice (`architecture/`)

| Document | Class | Role |
|---|---|---|
| [voice-e2e-plan.md](architecture/voice-e2e-plan.md) | PLAN | Voice end to end with LiveKit; record of the proof of concept |
| [carrier-multimedia-communication-strategy.md](architecture/carrier-multimedia-communication-strategy.md) | PROPOSED | Carrier multimedia access, numberless WebRTC, external conferencing and human handover strategy |
| [ims-assistant-implementation-plan.md](architecture/ims-assistant-implementation-plan.md) | PROPOSED | Native SIP lab, IMS profile, multi-core evidence and operational verification for the personal assistant |
| [ims-signaling-reuse-study.md](architecture/ims-signaling-reuse-study.md) | PROPOSED | Pinned Go signaling candidates, IMS profile, ownership and interoperability proof |
| [evaluation-xphone-go.md](architecture/evaluation-xphone-go.md) | PROPOSED | Spike #687: xphone-go as headless SIP/IMS test endpoints; coverage matrix, license and security results, recommendation (reject for IMS, not adopted for SIP while g722 licensing and CANCEL are open) |
| [softphone-sdk.md](architecture/softphone-sdk.md) | IMPLEMENTED | The `voice/softphone` SDK for end-to-end tests: one outgoing G.711 (PCMU or PCMA) call at a time, Listener events, DTMF, media timeout, how a call ends; test tooling only |
| [design-durable-participation.md](architecture/design-durable-participation.md) | TARGET (tables, Go store, record, sweep and the command for a new epoch built; `robotelos-participation` runs the sweep and the search, and nothing deploys it yet) | The assistant's part in a call survives a crash: one owner, intent stored first, two leases, and when a resource counts as gone |
| [design-participation-controller.md](architecture/design-participation-controller.md) | TARGET (E1 to E5 agreed on 2026-12-21; the process with the upkeep, C1a, is built, and nothing deploys it yet) | The process that brings the assistant into a phone call and out again: grant, parts, order of the steps, slices C1a to C6 (issue #532) |
| [design-ims-application-server.md](architecture/design-ims-application-server.md) | PROPOSED | The IMS Application Server as a command of the product: pass call setups on, trust to the core, failure behavior and tests (issue #542) |
| [design-ims-test-and-load.md](architecture/design-ims-test-and-load.md) | PROPOSED | End-to-end and load tests for the IMS Application Server: lab cases with a graded result file, SIP scenarios in `robotelos-load`, decisions T1 to T5 |
| [design-ims-as-compatibility-kit.md](architecture/design-ims-as-compatibility-kit.md) | TARGET | The compatibility kit for the IMS Application Server: standards, test profiles, verdicts, gates and the contract for connecting the assistant |
| [ims-provider-independence-review.md](architecture/ims-provider-independence-review.md) | PROPOSED | Source inspection and independent qualification gates for IMS, signaling, conference control and transport |
| [voice-quality-test-plan.md](architecture/voice-quality-test-plan.md) | PLAN | Continuous quality tests over WebRTC; Q0 to Q3 built |
| [voice-livekit-integration.md](architecture/voice-livekit-integration.md) | PROPOSED | LiveKit review and slices L1 to L5 |
| [design-voice-barge-in.md](architecture/design-voice-barge-in.md) | TARGET | Voice barge-in, slice V3 (V3a built, off by default; V3b designed in section 4, Proposed in ADR 0038; V3c not built) |
| [design-e2e-audio-recording.md](architecture/design-e2e-audio-recording.md) | TARGET | Audio recording of test calls at the simulated caller (ADR 0040; not built) |
| [design-one-e2e-runner.md](architecture/design-one-e2e-runner.md) | TARGET | One end-to-end solution for voice and text: the scenario runner (slices 1 to 3 built) |
| [design-keep-after-refusal.md](architecture/design-keep-after-refusal.md) | DRAFT (issues 39 and 41) | A refused answer drops only the refused values; the narrator is told what was kept |
| [design-lost-question.md](architecture/design-lost-question.md) | DRAFT (issues 38 and 40) | Paths on which an open question is lost, and how each is closed |
| [design-vague-and-not-that-part.md](architecture/design-vague-and-not-that-part.md) | DRAFT (issue 44) | A correction of a given value is taken; a change at the confirmation |
| [design-planner-fallback-ordering.md](architecture/design-planner-fallback-ordering.md) | DRAFT (issues 45 to 47); F6 (issue 46) and points 1 to 3 (issue 47) IMPLEMENTED | Order and handover of fallback choices |
| [design-reminder-day-then-time.md](architecture/design-reminder-day-then-time.md) | DRAFT (issue 43); engine slice IMPLEMENTED 2026-12-11 | Day and time of one local-date-time field given in two messages |
| [design-time-nobody-said.md](architecture/design-time-nobody-said.md) | DRAFT (issues 36 and 42); the answer side (issue 42) IMPLEMENTED | A time is taken without asking only if the person's words show it |
| [design-htn-and-behavior-tree.md](architecture/design-htn-and-behavior-tree.md) | DRAFT (issue 49; section 4 step one IMPLEMENTED, step two not built) | What exists of hierarchical planning and the behavior tree, and the smallest next slice |
| [design-long-plans.md](architecture/design-long-plans.md) | DRAFT (issues 37 and 48) | Measurement of plans of four steps and more before the step limit is raised |
| [design-superseding-capabilities.md](architecture/design-superseding-capabilities.md) | DRAFT (issue 56) | A capability that supersedes another releases the idempotency key of an identical later step; nothing built |
| [design-cancel-with-approval.md](architecture/design-cancel-with-approval.md) | DRAFT (issue 300) | Offering a cancel to the agent with the person's yes: approval text, booking check, rollover lineage, open gaps; nothing built |

### 3.7 Testing, measurement, observability, security (`architecture/`)

| Document | Class | Role |
|---|---|---|
| [measurement-design.md](architecture/measurement-design.md) | TARGET | The one authority for measurement: inventory, metric catalog, benchmark protocol, measurement ledger |
| [benchmarks.md](architecture/benchmarks.md) | IMPLEMENTED | How to benchmark the delivery path |
| [observability.md](architecture/observability.md) | IMPLEMENTED | OpenTelemetry: logs, metrics, traces; the metric catalog |
| [test-pyramid.md](architecture/test-pyramid.md) | TARGET | Three test layers and one end-to-end suite |
| [fault-injection-strategy.md](architecture/fault-injection-strategy.md) | TARGET | Fault tiers and phases; phase 0 built |
| [open-source-security.md](architecture/open-source-security.md) | PROPOSED | Security checks in CI; Dependency Review, OSV-Scanner and DCO gate PRs; CodeQL merge protection is a repository ruleset |
| [security-assessment.md](architecture/security-assessment.md) | PROPOSED | Whole-system security assessment and threat model: assets, trust boundaries, ranked threats, gaps |
| [threat-model-personal-connections.md](architecture/threat-model-personal-connections.md) | TARGET | Threat model for personal connections and the credential broker (ADR 0060): threats, controls, tests N1 to N11 |
| [trust-zones-and-principal-scope.md](architecture/trust-zones-and-principal-scope.md) | PROPOSED | Trust zones and cross-zone calls, cross-account database roles and definer functions, principal scope of async, cache, replay and artifact paths (issue 408) |
| [control-plane-test-coverage.md](architecture/control-plane-test-coverage.md) | HISTORICAL (record) | Coverage measurement of 2026-11-19 |
| [feature-candidates.md](architecture/feature-candidates.md) | HISTORICAL (record) | Features considered from Centrifuge, Centrifugo and Watermill |
| [authorization/README.md](architecture/authorization/README.md) | PROPOSED | Authorization: analysis, domain model, enforcement points, threat model, plan and test scenarios |
| [authorization/MODEL.md](architecture/authorization/MODEL.md) | PROPOSED | The initial relationship model, explained |
| [authorization/model.fga](architecture/authorization/model.fga) | PROPOSED | The initial OpenFGA model (no code uses it) |
| [authorization/model.fga.yaml](architecture/authorization/model.fga.yaml) | PROPOSED | Test cases of the model |
| [authorization/party-access.md](architecture/authorization/party-access.md) | PROPOSED | Customer access: concepts, flows, enforcement, parity, threats, slices and test scenarios |

### 3.8 Agent platform (`architecture/robotelos-agent/`)

Start at the `README.md` of the folder (first row); it says what each document is for.

| Document | Class |
|---|---|
| [README.md](architecture/robotelos-agent/README.md) | IMPLEMENTED |
| [ROBOTELOS-AGENT-ARCHITECTURE.md](architecture/robotelos-agent/ROBOTELOS-AGENT-ARCHITECTURE.md) | TARGET |
| [ROBOTELOS-AGENT-PRD.md](architecture/robotelos-agent/ROBOTELOS-AGENT-PRD.md) | TARGET |
| [ROBOTELOS-AGENT-CURRENT-STATE.md](architecture/robotelos-agent/ROBOTELOS-AGENT-CURRENT-STATE.md) | IMPLEMENTED |
| [ROBOTELOS-AGENT-PROGRESS.md](architecture/robotelos-agent/ROBOTELOS-AGENT-PROGRESS.md) | IMPLEMENTED |
| [ROBOTELOS-AGENT-ADRS.md](architecture/robotelos-agent/ROBOTELOS-AGENT-ADRS.md) | HISTORICAL (superseded by ADR 0019 to 0030); kept as the index of the `ADR-MA-*` ids |
| [ROBOTELOS-AGENT-SDK-DESIGN.md](architecture/robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md) | TARGET |
| [MCP-CAPABILITY-INVENTORY.md](architecture/robotelos-agent/MCP-CAPABILITY-INVENTORY.md) | PROPOSED |
| [DESIGN-DETERMINISTIC-PLANNING.md](architecture/robotelos-agent/DESIGN-DETERMINISTIC-PLANNING.md) | TARGET |
| [PLANNING-IMPROVEMENTS-ROADMAP.md](architecture/robotelos-agent/PLANNING-IMPROVEMENTS-ROADMAP.md) | PLAN |
| [PLANNING-IMPROVEMENTS-TASKS.md](architecture/robotelos-agent/PLANNING-IMPROVEMENTS-TASKS.md) | PLAN |
| [REACT-STRATEGY-PLAN.md](architecture/robotelos-agent/REACT-STRATEGY-PLAN.md) | PLAN |
| [REACT-STRATEGY-TASKS.md](architecture/robotelos-agent/REACT-STRATEGY-TASKS.md) | PLAN |
| [DESIGN-PERSONAS-AND-MODEL-USER.md](architecture/robotelos-agent/DESIGN-PERSONAS-AND-MODEL-USER.md) | APPROVED |
| [DESIGN-TYPED-DATE-ANSWERS.md](architecture/robotelos-agent/DESIGN-TYPED-DATE-ANSWERS.md) | TARGET |
| [DIAGNOSIS-OLDER-SPECS-2026-11-26.md](architecture/robotelos-agent/DIAGNOSIS-OLDER-SPECS-2026-11-26.md) | PLAN |
| [NOTE-OPEN-QUESTION-CASES.md](architecture/robotelos-agent/NOTE-OPEN-QUESTION-CASES.md) | MEASUREMENT |
| [NOTE-LONG-PLANS-MEASURED.md](architecture/robotelos-agent/NOTE-LONG-PLANS-MEASURED.md) | MEASUREMENT |
| [ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md](architecture/robotelos-agent/ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md) | PLAN |
| [ROBOTELOS-AGENT-TASKS.md](architecture/robotelos-agent/ROBOTELOS-AGENT-TASKS.md) | PLAN |
| [ROBOTELOS-AGENT-E2E-SCENARIOS.md](architecture/robotelos-agent/ROBOTELOS-AGENT-E2E-SCENARIOS.md) | TARGET |
| [DESIGN-TASK-CONTRACT.md](architecture/robotelos-agent/DESIGN-TASK-CONTRACT.md) | TARGET |
| [DESIGN-MULTI-GOAL.md](architecture/robotelos-agent/DESIGN-MULTI-GOAL.md) | TARGET |
| [DESIGN-ONE-SCENARIO-SUITE.md](architecture/robotelos-agent/DESIGN-ONE-SCENARIO-SUITE.md) | TARGET |
| [DESIGN-REACTIVE-USER.md](architecture/robotelos-agent/DESIGN-REACTIVE-USER.md) | PROPOSED |
| [PROPOSAL-EVAL-PLATFORM.md](architecture/robotelos-agent/PROPOSAL-EVAL-PLATFORM.md) | no banner: owned by another session; read its own status line |
| [DESIGN-LANGUAGE-FREE-DAYS.md](architecture/robotelos-agent/DESIGN-LANGUAGE-FREE-DAYS.md) | TARGET |
| [DESIGN-FACT-CHANGE-ENDPOINT.md](architecture/robotelos-agent/DESIGN-FACT-CHANGE-ENDPOINT.md) | PROPOSED |
| [EXECUTION-INFRASTRUCTURE-STUDY.md](architecture/robotelos-agent/EXECUTION-INFRASTRUCTURE-STUDY.md) | HISTORICAL (record) |
| [STUDY-TOD-ROBUSTNESS-AND-BENCHMARKS.md](architecture/robotelos-agent/STUDY-TOD-ROBUSTNESS-AND-BENCHMARKS.md) | HISTORICAL (record) |
| [DESIGN-HTP-METHODS.md](architecture/robotelos-agent/DESIGN-HTP-METHODS.md) | HISTORICAL |
| [CLEANUP-MARKED-FOR-DELETION.md](architecture/robotelos-agent/CLEANUP-MARKED-FOR-DELETION.md) | PLAN |
| [consolidation-2026-11-25/README.md](architecture/robotelos-agent/consolidation-2026-11-25/README.md) | HISTORICAL (record) |
| [consolidation-2026-11-25/A-doc-audit.md](architecture/robotelos-agent/consolidation-2026-11-25/A-doc-audit.md) | HISTORICAL (record) |
| [consolidation-2026-11-25/B-sdk-and-core-docs.md](architecture/robotelos-agent/consolidation-2026-11-25/B-sdk-and-core-docs.md) | HISTORICAL (record) |
| [consolidation-2026-11-25/C-research-evidence.md](architecture/robotelos-agent/consolidation-2026-11-25/C-research-evidence.md) | HISTORICAL (record) |
| [consolidation-2026-11-25/D-deterministic-planning.md](architecture/robotelos-agent/consolidation-2026-11-25/D-deterministic-planning.md) | HISTORICAL (record) |
| [consolidation-2026-11-25/E-measurement.md](architecture/robotelos-agent/consolidation-2026-11-25/E-measurement.md) | HISTORICAL (record) |
| [consolidation-2026-11-25/FINAL-REVIEW.md](architecture/robotelos-agent/consolidation-2026-11-25/FINAL-REVIEW.md) | HISTORICAL (record) |

### 3.9 Background reading (`architecture/`)

Learnings from other systems. None of them is a decision.

| Document | Class | Role |
|---|---|---|
| [learnings-dbos-postgres.md](architecture/learnings-dbos-postgres.md) | HISTORICAL (record) | What DBOS Transact teaches about PostgreSQL as a durable store |
| [learnings-durable-streams.md](architecture/learnings-durable-streams.md) | HISTORICAL (record) | What was taken from Durable Streams and what was not |
| [learnings-restate-temporal.md](architecture/learnings-restate-temporal.md) | HISTORICAL (record) | Patterns of Restate and Temporal; the reasoning behind ADR 0002 |
| [learnings-gardener.md](architecture/learnings-gardener.md) | HISTORICAL (record) | What Gardener teaches the control plane |
| [learnings-go-libraries.md](architecture/learnings-go-libraries.md) | HISTORICAL (record) | Go libraries for presence, delivery, messaging and actors |
| [learnings-mastra-server.md](architecture/learnings-mastra-server.md) | HISTORICAL (record) | What the Mastra server design suggests |

## 4. Paths that must not move

Applied migrations cite these documents by path, and an applied migration cannot be edited (the migration runner checks its checksum):
`architecture/goal-planner-behavior-plan.md`, `architecture/web-slices-on-control-plane.md`,
`architecture/robotelos-agent/DESIGN-TASK-CONTRACT.md`, `architecture/observability.md`, `architecture/engine-and-harness.md`,
`architecture/planner-design.md`, `architecture/protocol-slice-multimodal.md`, `architecture/hybrid-control-plane-prd.md`,
`architecture/robotelos-agent/DESIGN-MULTI-GOAL.md`.

Build files, tooling and code cite these: `PRD.md`, `architecture/benchmarks.md`, `architecture/control-plane-test-coverage.md`,
`architecture/ui-independence.md`, `architecture/voice-quality-test-plan.md`, `architecture/fault-injection-strategy.md`,
`architecture/measurement-design.md`, `architecture/test-pyramid.md`, `architecture/robotelos-agent/DESIGN-HTP-METHODS.md`,
`architecture/robotelos-agent/MCP-CAPABILITY-INVENTORY.md`, `architecture/robotelos-agent/PROPOSAL-EVAL-PLATFORM.md`.

The ids `ADR-MA-001` to `ADR-MA-009` are cited in code, tests and one applied migration. They are never renumbered.

A document that is replaced keeps its path and gets the banner `HISTORICAL (superseded by <path>)`.

## 5. Legacy scaffolding (do not extend)

These predate ADR 0002 and the protocol work. Read them only to understand history; replace them, do not build on them.

- `db/migrations/20261113120000_durable_dispatch.sql`, the dispatch outbox (`robotelos_dispatch_outbox`, `robotelos_executions`), which the data plane role `dispatch` still runs.
- `agent-sdk/`: not a supported surface until code authoring for the remote harness is defined.
- `features/durable-substrate-slice.md`: background for the Substrate lifecycle only. `features/README.md` still calls it the active feature; that is out of date.

The list of what is marked for deletion, with reasons and inbound references, is
[architecture/robotelos-agent/CLEANUP-MARKED-FOR-DELETION.md](architecture/robotelos-agent/CLEANUP-MARKED-FOR-DELETION.md).

## 6. Also stated elsewhere

- `site/content/docs/` is the public documentation site. It restates parts of the architecture and the protocol specification. Where it differs from `docs/`, `docs/` is right until the site is updated.
- `features/local-development.md` holds the setup of a local cluster for the Substrate integration tests.
- `db/README.md`, `db/AGENTS.md`, `harness/AGENTS.md`: rules next to the code they govern.
