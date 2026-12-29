# Index

Content catalog, one line per page, grouped by type. The agent updates this on
every capture (`_system/workflows/capture.md`, step 7).

## Domain terms

- [[DT-001-run]] Run (alias AgentExecution)
- [[DT-002-effect]] Effect
- [[DT-003-task]] Task
- [[DT-004-goal]] Goal
- [[DT-005-conversation]] Conversation
- [[DT-006-agentoperation]] AgentOperation
- [[DT-007-taskresult]] TaskResult
- [[DT-008-strategy]] Strategy
- [[DT-009-capability]] Capability
- [[DT-010-skill]] Skill
- [[DT-011-tool]] Tool
- [[DT-012-release]] Release
- [[DT-013-rollout]] Rollout
- [[DT-014-engine]] Engine
- [[DT-015-harness]] Harness
- [[DT-016-harness-message-set]] Harness message set
- [[DT-017-execution-provider]] Execution Provider
- [[DT-018-sandbox-provider]] Sandbox Provider
- [[DT-019-control-plane-and-data-plane]] Control plane and data plane
- [[DT-020-mcp-and-mcop]] MCP and MCoP
- [[DT-021-operation-ledger]] Operation ledger
- [[DT-022-fencing]] Fencing
- [[DT-023-lease]] Lease
- [[DT-024-fleet-and-fleet-agent]] Fleet and fleet agent
- [[DT-025-runtime-pool]] Runtime pool
- [[DT-026-desired-state]] Desired state
- [[DT-027-grant]] Grant
- [[DT-028-r-dyn]] R-DYN
- [[DT-029-broker]] Broker
- [[DT-030-unknown-outcome]] UNKNOWN outcome
- [[DT-031-stopped-work]] Stopped work
- [[DT-032-plan-revision]] Plan revision
- [[DT-033-concern]] Concern

## Goals

- [[GOAL-001-durable-recoverable-agents-that-people-talk-to]] Vision: An open-source platform for purposeful AI agents
- [[GOAL-002-no-accepted-work-lost-no-effect-duplicated]] Reliable recovery without lost work or duplicate effects
- [[GOAL-003-continue-any-conversation-on-any-client]] Consistent interaction state across devices and clients
- [[GOAL-004-tenants-never-see-each-other]] Secure isolation between tenants
- [[GOAL-005-install-and-run-fully-self-hosted]] Self-hosting on infrastructure the organization controls
- [[GOAL-006-voice-conversations-as-reliable-as-text]] Reliable, low-latency voice interaction
- [[GOAL-007-planner-quality-proven-with-small-models]] Reliable planning with resource-efficient AI models
- [[GOAL-008-organizations-own-the-entire-agent-lifecycle]] Productive development and operation across the agent lifecycle
- [[GOAL-009-agents-reliably-achieve-desired-outcomes]] Reliable achievement of desired outcomes
- [[GOAL-010-agents-proactively-fulfill-ongoing-responsibilities]] Proactive fulfillment of ongoing responsibilities
- [[GOAL-011-reliable-and-cost-efficient-agent-intelligence]] High-quality agent outcomes with efficient model reasoning
- [[GOAL-012-seamless-native-multimodal-agent-experiences]] Seamless multimodal interaction across channels
- [[GOAL-013-infrastructure-and-provider-independence]] Portable agents across infrastructure and AI providers
- [[GOAL-014-autonomy-remains-under-human-and-organizational-control]] Human and organizational control over autonomous actions
- [[GOAL-015-economical-operation-at-scale]] Resource-efficient operation at scale
- [[GOAL-016-an-open-ecosystem-of-reusable-agent-capabilities]] Reusable capabilities and open integrations
- [[GOAL-017-continuous-evidence-based-agent-improvement]] Continuous evaluation and improvement of customer-defined agents
- [[undefined]] Persistent agent identity, memory and context
- [[undefined]] Accountable collaboration between specialized agents
- [[undefined]] Operational transparency and safe intervention
- [[GOAL-021-continuous-and-proactive-personal-assistant-experience]] Continuous and proactive personal assistant experience
- [[GOAL-022-personalize-shared-agent-definitions-at-scale]] Personalize shared agent definitions at scale
- [[GOAL-023-programmable-carrier-multimedia-access]] programmable carrier multimedia access
- [[GOAL-024-reliable-external-human-handover]] reliable external human handover
- [[GOAL-025-make-informed-everyday-decisions-with-trustworthy-research]] Make informed everyday decisions with trustworthy research

## Stakeholders

- [[STK-001-core-maintainer]] Core maintainer
- [[STK-002-customer-or-represented-party]] Customer or represented party
- [[STK-003-agent-builder]] Agent builder
- [[STK-004-tenant-administrator]] Tenant administrator
- [[STK-005-operator]] Operator
- [[STK-006-integrator]] Integrator

## Context

- [[CTX-001-robotelos-platform-scope]] Robotelos platform scope

## External interfaces
- [[EIF-001-model-provider]] Model provider
- [[EIF-002-mcp-servers]] MCP servers
- [[EIF-003-ai-assistant-mcp-client]] AI assistant (MCP client)
- [[EIF-004-identity-provider]] Identity provider
- [[EIF-005-secret-and-key-backend]] Secret and key backend
- [[EIF-006-capability-provider]] Capability provider
- [[EIF-007-livekit]] LiveKit
- [[EIF-008-speech-provider]] Speech provider
- [[EIF-009-agent-substrate]] Agent Substrate
- [[EIF-010-telemetry-backend]] Telemetry backend
- [[EIF-011-kubernetes-api]] Kubernetes API
- [[EIF-012-container-registry]] Container registry

## Diagrams

## Functional requirements

- [[FR-001-manage-agents-and-releases-declaratively]] Manage agents and releases declaratively
- [[FR-002-converse-with-agents-from-any-client]] Converse with agents from any client
- [[FR-003-have-goals-pursued-through-planned-tasks]] Have goals pursued through planned tasks
- [[FR-004-execute-work-durably-with-safe-effects]] Execute work durably with safe effects
- [[FR-005-isolate-tenants-and-authorize-every-access]] Isolate tenants and authorize every access
- [[FR-006-run-robotelos-self-hosted]] Run Robotelos self-hosted
- [[FR-007-talk-to-agents-by-voice]] Talk to agents by voice
- [[FR-008-manage-secrets-and-credentials-safely]] Manage secrets and credentials safely
- [[FR-009-work-and-inspect-in-the-web-console]] Work and inspect in the web console
- [[FR-010-script-the-platform-from-the-cli]] Script the platform from the CLI
- [[FR-011-keep-the-platform-verifiably-correct]] Keep the platform verifiably correct
- [[FR-012-publish-an-immutable-release-and-pin-it-to-new-work]] Publish an immutable release and pin it to new work
- [[FR-013-roll-out-promote-pause-and-roll-back-a-release-by-cohort]] Roll out, promote, pause and roll back a release by cohort
- [[FR-014-attach-a-client-to-a-running-conversation-with-snapshot-and]] Attach a client to a running conversation with snapshot and replay
- [[FR-015-send-idempotent-version-checked-commands-from-several-client]] Send idempotent, version-checked commands from several clients
- [[FR-016-see-progress-and-approvals-without-private-model-data]] See progress and approvals without private model data
- [[FR-017-activate-a-goal-only-by-an-authorized-decision]] Activate a goal only by an authorized decision
- [[FR-018-decompose-a-goal-into-tasks-and-delegate-within-an-attenuate]] Decompose a goal into tasks and delegate within an attenuated grant
- [[FR-019-approve-the-exact-effect-before-it-happens]] Approve the exact effect before it happens
- [[FR-020-resume-accepted-work-after-a-process-restart]] Resume accepted work after a process restart
- [[FR-021-reconcile-an-ambiguous-effect-instead-of-retrying-it]] Reconcile an ambiguous effect instead of retrying it
- [[FR-022-deny-cross-tenant-reads-writes-replay-and-subscriptions]] Deny cross-tenant reads, writes, replay and subscriptions
- [[FR-023-install-on-own-postgresql-identity-provider-secret-store-and]] Install on own PostgreSQL, identity provider, secret store and cluster
- [[FR-024-an-open-question-is-told-even-when-its-report-cannot-be-writ]] An open question is told even when its report cannot be written
- [[FR-025-a-reply-that-asks-for-a-value-names-the-values-already-kept]] A reply that asks for a value names the values already kept
- [[FR-026-an-answer-s-time-is-taken-only-when-the-answer-s-words-show]] An answer's time is taken only when the answer's words show it
- [[FR-027-a-day-given-in-one-message-and-a-time-in-another-make-one-re]] A day given in one message and a time in another make one reminder
- [[FR-028-a-person-s-correction-of-a-value-already-given-is-taken-not]] A person's correction of a value already given is taken, not dropped
- [[FR-029-failed-fallback-runs-are-reported-by-class]] Failed fallback runs are reported by class
- [[FR-030-the-next-fallback-choice-runs-only-after-a-refusal-with-evid]] The next fallback choice runs only after a refusal with evidence
- [[FR-031-the-first-choice-of-a-fallback-is-the-one-the-person-named-f]] The first choice of a fallback is the one the person named first
- [[FR-032-four-step-and-longer-plans-are-measured-before-the-step-limi]] Four-step and longer plans are measured before the step limit is raised
- [[FR-033-a-refused-step-stops-only-the-steps-that-depend-on-it]] A refused step stops only the steps that depend on it
- [[FR-034-next-improvements-task-list]] Next improvements (task list)
- [[FR-035-coverage-and-security-scores-show-on-the-readme-and-in-secur]] Coverage and security scores show on the README and in Security
- [[FR-036-a-repeated-request-in-one-conversation-does-not-create-a-sec]] A repeated request in one conversation does not create a second booking
- [[FR-037-a-revoked-rollout-can-be-deleted-with-its-history-so-the-age]] A revoked rollout can be deleted with its history, so the agent can be deleted
- [[FR-038-the-install-test-removes-the-agent-prompt-and-model-it-creat]] The install test removes the agent, prompt and model it creates
- [[FR-039-codecov-ignores-generated-protobuf-code-so-its-figure-matche]] Codecov ignores generated protobuf code, so its figure matches the gate
- [[FR-040-local-stack-state-env-file-readiness-and-secret-writes-are-t]] Local stack state, env file, readiness and secret writes are tested without Docker
- [[FR-041-the-livekit-tone-and-captions-test-runs-in-ci-instead-of-ski]] The LiveKit tone and captions test runs in CI instead of skipping
- [[FR-042-mock-user-spec-files-keep-every-field-they-carry-and-refuse]] Mock-user spec files keep every field they carry and refuse unknown keys
- [[FR-043-expected-version-and-force-are-refused-together-before-any-r]] --expected-version and --force are refused together before any request is sent
- [[FR-044-a-version-conflict-shows-its-reason-and-the-stored-version]] A version conflict shows its reason and the stored version
- [[FR-045-the-pause-cause-of-a-failed-stop-check-is-named-in-the-repor]] The pause cause of a failed stop check is named in the report
- [[FR-046-prompt-skill-and-model-forms-show-their-help-text-not-a-raw]] Prompt, skill and model forms show their help text, not a raw key
- [[FR-047-the-prompt-content-editor-fits-its-card-in-the-create-wizard]] The prompt content editor fits its card in the create wizard
- [[FR-048-the-playground-offers-the-agents-that-have-a-rollout-in-the]] The playground offers the agents that have a rollout in the chosen environment
- [[FR-049-the-agent-review-step-shows-the-ai-model-the-agent-will-use]] The agent review step shows the AI model the agent will use
- [[FR-050-a-placeholder-in-a-prompt-is-filled-in-before-the-model-read]] A placeholder in a prompt is filled in before the model reads it
- [[FR-051-an-environment-with-no-rollout-lets-a-person-deploy-a-publis]] An environment with no rollout lets a person deploy a published release
- [[FR-052-a-person-can-store-a-credential-in-a-fleet-through-a-signed]] A person can store a credential in a fleet through a signed single-use grant
- [[FR-053-a-turn-s-span-carries-the-load-run-id-so-the-run-link-finds]] A turn's span carries the load run id, so the run link finds its store spans
- [[FR-054-a-number-that-is-not-a-time-must-not-prove-a-time]] A number that is not a time must not prove a time
- [[FR-055-the-time-check-understands-more-than-english-markers]] The time check understands more than English markers
- [[FR-056-the-release-robotelos-links-no-server-code-and-dev-up-runs-t]] The release robotelos links no server code, and dev up runs the released servers as child processes
- [[FR-057-robotelos-load-ships-as-its-own-archive-in-every-release]] Robotelos-load ships as its own archive in every release
- [[FR-058-harden-robocop-realtime-delivery-recovery-and-backpressure-c]] Harden RoboCoP realtime delivery, recovery and backpressure (Centrifuge-inspired)
- [[FR-059-add-an-execution-explorer-backed-by-authoritative-execution]] Add an Execution Explorer backed by authoritative execution state
- [[FR-060-visualize-goal-plans-and-behavior-tree-execution-with-react]] Visualize goal plans and behavior-tree execution with React Flow
- [[FR-061-build-a-reusable-agent-activity-transcript-and-execution-tim]] Build a reusable agent activity transcript and execution timeline
- [[FR-062-record-logical-llm-invocations-and-physical-attempts-for-aut]] Record logical LLM invocations and physical attempts for authorized diagnostics
- [[FR-063-harden-provider-resilience-health-reporting-and-policy-based]] Harden provider resilience, health reporting and policy-based fallback
- [[FR-064-ship-a-contract-compatible-standalone-interactive-demo]] Ship a contract-compatible standalone interactive demo
- [[FR-065-expose-execution-artifacts-and-evidence-in-a-secure-workspac]] Expose execution artifacts and evidence in a secure workspace browser
- [[FR-066-add-operational-dashboards-using-existing-telemetry-and-exec]] Add operational dashboards using existing telemetry and execution projections
- [[FR-067-compose-a-resizable-conversation-and-execution-workspace]] Compose a resizable conversation and execution workspace
- [[FR-068-evaluate-node-free-web-console-distribution-and-embedded-go]] Evaluate Node-free web console distribution and embedded Go assets
- [[FR-069-audit-postgresql-locking-migration-coordination-and-graceful]] Audit PostgreSQL locking, migration coordination and graceful shutdown
- [[FR-070-evaluate-frontend-compiler-and-tooling-and-strengthen-isolat]] Evaluate frontend compiler and tooling, and strengthen isolated test fixtures
- [[FR-071-a-fleet-s-own-intake-stores-a-credential-once-for-a-valid-gr]] A fleet's own intake stores a credential once for a valid grant and refuses every replay
- [[FR-072-a-revoked-fleet-secret-version-stops-resolving-and-its-state]] A revoked fleet secret version stops resolving and its state is visible
- [[FR-073-a-voice-client-can-record-how-much-of-an-agent-message-was-h]] A voice client can record how much of an agent message was heard
- [[FR-074-a-message-shows-whether-it-was-interrupted]] A message shows whether it was interrupted
- [[FR-075-the-gateway-tells-the-journal-what-the-person-heard-when-spe]] The gateway tells the journal what the person heard when speech is cut off
- [[FR-076-a-spoken-answer-does-not-bind-to-a-choice-the-person-did-not]] A spoken answer does not bind to a choice the person did not hear
- [[FR-077-an-unheard-choice-is-asked-again-and-the-old-question-is-sup]] An unheard choice is asked again, and the old question is superseded
- [[FR-078-the-model-is-told-which-replies-were-cut-off]] The model is told which replies were cut off
- [[FR-079-the-chat-shows-that-a-reply-was-interrupted]] The chat shows that a reply was interrupted
- [[FR-080-conversation-messages-say-whether-they-were-interrupted]] Conversation messages say whether they were interrupted
- [[FR-081-the-console-and-the-web-ui-show-an-interrupted-reply]] The console and the web UI show an interrupted reply
- [[FR-082-a-barge-in-spec-fails-when-the-journal-does-not-say-what-was]] A barge-in spec fails when the journal does not say what was heard
- [[FR-083-a-spoken-answer-given-before-the-question-was-played-is-not]] A spoken answer given before the question was played is not taken
- [[FR-084-a-call-is-recorded-only-when-the-caller-process-and-the-star]] A call is recorded only when the caller process and the start request both allow it
- [[FR-085-a-voice-run-keeps-its-audio-with-one-flag]] A voice run keeps its audio with one flag
- [[FR-086-a-failed-voice-chain-keeps-its-recordings-for-seven-days]] A failed voice chain keeps its recordings for seven days
- [[FR-087-gate-q6-passes-on-three-consecutive-main-runs-of-the-voice-c]] Gate Q6 passes on three consecutive main runs of the voice chain
- [[FR-088-a-postgresql-lock-wait-ends-at-a-set-bound-with-a-lock-timeo]] A PostgreSQL lock wait ends at a set bound with a lock-timeout error
- [[FR-089-the-accounts-engine-and-gateway-roles-stop-within-a-bound-an]] The accounts, engine and gateway roles stop within a bound and report not ready first
- [[FR-090-the-owner-decides-what-a-shutdown-does-with-a-cancelled-disp]] The owner decides what a shutdown does with a cancelled dispatch claim
- [[FR-091-robotelos-delete-removes-a-prompt-model-skill-or-mcp-server]] Robotelos delete removes a prompt, model, skill or MCP server by name
- [[FR-092-an-agent-file-names-its-model-prompt-personality-skills-and]] An Agent file names its model, prompt, personality, skills and sub-agents
- [[FR-093-get-agent-writes-an-agent-file-that-apply-reads-unchanged]] Get agent writes an Agent file that apply reads unchanged
- [[FR-094-a-prompt-or-skill-name-identifies-one-resource-in-its-accoun]] A prompt or skill name identifies one resource in its account
- [[FR-095-no-named-resource-takes-a-uuid-shaped-name]] No named resource takes a UUID-shaped name
- [[FR-096-the-two-rounds-scenario-tests-pass-in-the-coverage-check-on]] The two Rounds scenario tests pass in the coverage check on every open PR
- [[FR-097-a-cancelled-table-can-be-booked-again-with-the-same-request]] A cancelled table can be booked again with the same request
- [[FR-098-a-real-livekit-test-call-keeps-what-the-agent-said]] A real LiveKit test call keeps what the agent said
- [[FR-099-reliable-goal-outcomes]] Reliable goal outcomes
- [[FR-100-cancel-work-that-stopped]] Cancel work that stopped
- [[FR-101-keep-every-promised-outcome-when-a-changed-fact-revises-the]] Keep every promised outcome when a changed fact revises the plan
- [[FR-102-revise-stopped-work-instead-of-starting-a-second-goal]] Revise stopped work instead of starting a second goal
- [[FR-103-decide-how-goals-react-to-the-world-without-a-message]] Decide how goals react to the world without a message
- [[FR-104-rebook-a-confirmed-booking-that-the-provider-cancels]] Rebook a confirmed booking that the provider cancels
- [[FR-105-offer-a-rebooking-through-a-standing-concern-without-write-a]] Offer a rebooking through a standing concern without write authority
- [[FR-106-book-on-a-schedule-through-a-standing-concern]] Book on a schedule through a standing concern
- [[FR-107-run-trusted-agent-work-in-shared-pools-without-per-user-workloads]] Run trusted agent work in shared pools without per-user workloads
- [[FR-108-execute-untrusted-code-in-an-on-demand-isolated-environment]] Execute untrusted code in an on-demand isolated environment
- [[FR-109-authorize-privileged-actions-at-the-trusted-dispatch-boundary]] Authorize privileged actions at the trusted dispatch boundary
- [[FR-110-use-third-party-credentials-only-through-trusted-call-adapters]] Use third-party credentials only through trusted call adapters
- [[FR-111-enforce-disclosure-rules-on-data-from-untrusted-sources]] Enforce disclosure rules on data from untrusted sources
- [[FR-112-invite-a-personal-agent-into-an-ongoing-call]] Invite a personal agent into an ongoing call
- [[FR-113-authorize-and-bind-a-personal-agent]] Authorize and bind a personal agent
- [[FR-114-join-and-leave-with-native-telephony-media]] Join and leave with native telephony media
- [[FR-115-continue-authorized-work-after-the-call]] Continue authorized work after the call
- [[FR-116-integrate-the-ai-service-into-an-ims-network]] Integrate the AI service into an IMS network
- [[FR-117-version-and-lock-agent-dependencies]] Publish a fixed agent configuration with exact dependency versions
- [[FR-118-identify-agents-affected-by-dependency-changes]] Automatically identify affected agents and environments
- [[FR-119-generate-candidates-after-dependency-changes]] Automatically prepare agent candidates when dependencies change
- [[FR-120-roll-out-effective-agent-revisions]] Test, deploy and roll back complete agent configurations
- [[FR-121-check-dependency-readiness-in-target-fleets]] Verify a candidate can operate in its target fleets
- [[FR-122-evaluate-candidates-and-remediate-regressions]] Evaluate agent candidates and stop unsafe rollouts
- [[FR-123-revoke-credentials-without-a-rollout]] Stop use of a compromised credential immediately where revocation is applied
- [[FR-124-retire-dependencies-with-reference-awareness]] Prevent deletion of dependency versions still needed by agents
- [[FR-125-inspect-and-control-dependency-updates]] Understand dependency updates and control how they are released
- [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]] Provide a persistent personal assistant interaction profile
- [[FR-127-discover-and-resume-the-primary-assistant-conversation]] Discover the same assistant and resume its primary conversation
- [[FR-128-manage-independent-activities-while-conversing]] Manage independent activities while continuing the conversation
- [[FR-129-receive-durable-agent-initiated-messages]] Receive durable agent-initiated messages
- [[FR-130-receive-and-manage-authorized-offline-notifications]] Receive and manage authorized offline notifications
- [[FR-131-manage-ongoing-responsibilities-and-scheduled-work]] Manage ongoing responsibilities and scheduled work
- [[FR-132-inspect-and-control-persistent-assistant-memory]] Inspect and control persistent assistant memory
- [[FR-133-control-assistant-autonomy-and-lifecycle]] Control assistant autonomy and lifecycle
- [[FR-134-upgrade-an-assistant-without-losing-identity-or-work]] Upgrade an assistant without losing its identity or work
- [[FR-135-continue-personal-work-across-modalities-and-channels]] Continue personal work across modalities and channels
- [[FR-136-use-a-reference-personal-assistant-through-public-interfaces]] Use a reference personal assistant through public interfaces
- [[FR-137-serve-personalized-instances-from-shared-agent-definitions]] Serve personalized instances from shared agent definitions
- [[FR-138-resolve-typed-personalization-and-conditional-capabilities]] Resolve typed personalization and conditional capabilities
- [[FR-139-preserve-represented-principal-through-execution]] Preserve represented principal through execution
- [[FR-140-resolve-principal-bound-resources-with-current-authority]] Resolve principal-bound resources with current authority
- [[FR-141-manage-personal-assistant-preferences]] Manage personal assistant preferences
- [[FR-142-provide-programmable-multimedia-communication]] provide programmable multimedia communication
- [[FR-143-enable-numberless-web-and-app-access]] enable numberless web and app access
- [[FR-144-invite-participants-and-negotiate-media]] invite participants and negotiate media
- [[FR-145-transfer-to-external-human-services]] transfer to external human services
- [[FR-146-preserve-authorized-context-across-communication-links]] preserve authorized context across communication links
- [[FR-147-expose-communication-capabilities-through-public-apis]] expose communication capabilities through public apis
- [[FR-148-research-current-information-with-verifiable-sources]] Research current information with verifiable sources
- [[FR-149-compare-eligible-offers-and-their-total-costs]] Compare eligible offers and their total costs
- [[FR-150-prepare-owner-controlled-handoffs-for-external-tasks]] Prepare owner-controlled handoffs for external tasks
- [[FR-151-explain-the-words-of-an-organization-to-its-agent]] Explain the words of an organization to its agent
- [[FR-152-learn-what-a-cancellation-affects-and-decide-what-to-undo]] Learn what a cancellation affects and decide what to undo

## Quality requirements

- [[QR-001-accepted-work-survives-restarts-and-lost-clients]] Accepted work survives restarts and lost clients
- [[QR-002-no-duplicated-or-guessed-external-effects]] No duplicated or guessed external effects
- [[QR-003-tenant-isolation]] Tenant isolation
- [[QR-004-the-model-cannot-grant-authority]] The model cannot grant authority
- [[QR-005-executions-are-pinned-to-an-immutable-release]] Executions are pinned to an immutable release
- [[QR-006-control-api-stays-responsive-under-load]] Control API stays responsive under load
- [[QR-007-control-api-recovers-from-database-and-restart-faults]] Control API recovers from database and restart faults
- [[QR-008-a-command-is-applied-at-most-once]] A command is applied at most once
- [[QR-009-exactly-one-reply-per-turn]] Exactly one reply per turn
- [[QR-010-voice-turns-answer-quickly]] Voice turns answer quickly
- [[QR-011-barge-in-stops-the-agent-at-once]] Barge-in stops the agent at once
- [[QR-012-speech-is-understood-correctly]] Speech is understood correctly
- [[QR-013-one-noisy-principal-does-not-starve-others]] One noisy principal does not starve others
- [[QR-014-no-secrets-or-payloads-in-telemetry]] No secrets or payloads in telemetry
- [[QR-015-an-approval-request-expires]] An approval request expires
- [[QR-016-fleet-sync-survives-network-and-pod-faults]] Fleet sync survives network and pod faults
- [[QR-017-delivery-performance-does-not-regress]] Delivery performance does not regress
- [[QR-018-clarify-at-most-twice-then-hand-off]] Clarify at most twice, then hand off
- [[QR-019-a-rollout-needs-no-redeployment]] A rollout needs no redeployment
- [[QR-020-completion-only-on-evidence-of-the-full-objective]] Completion only on evidence of the full objective
- [[QR-021-bounded-unattended-work]] Bounded unattended work
- [[QR-022-no-progress-detection-for-plan-revisions]] No-progress detection for plan revisions
- [[QR-023-effective-revision-reproducibility]] Reproducible agent configurations
- [[QR-024-dependency-reconciliation-converges-after-faults]] Reliable propagation of dependency changes
- [[QR-025-hostile-workloads-cannot-cross-isolation-boundaries]] Hostile workloads cannot cross isolation boundaries
- [[QR-026-idle-logical-agents-consume-no-dedicated-execution-compute]] Idle logical agents consume no dedicated execution compute
- [[QR-027-revoked-or-stale-authority-cannot-authorize-new-effects]] Revoked or stale authority cannot authorize new effects
- [[QR-028-security-enforcement-preserves-native-interaction-latency]] Security enforcement preserves native interaction latency
- [[QR-029-restored-environments-cannot-resurrect-expired-authority-or-duplicate-effects]] Restored environments cannot resurrect expired authority or duplicate effects
- [[QR-030-ai-failure-does-not-end-the-human-call]] AI failure does not end the human call
- [[QR-031-ims-integration-adds-bounded-latency]] IMS integration adds bounded latency
- [[QR-032-call-audio-and-private-agent-data-remain-authorized]] Call audio and private agent data remain authorized
- [[QR-033-the-same-ai-as-interoperates-with-two-ims-cores]] The same AI AS interoperates with two IMS cores
- [[QR-034-telephony-remains-available-under-ai-overload-and-drain]] Telephony remains available under AI overload and drain
- [[QR-035-credential-revocation-overrides-pinned-revisions]] Compromised credentials cannot remain in use
- [[QR-036-rollout-evidence-is-current-and-sufficient]] Safe promotion based on trustworthy evidence
- [[QR-037-dependency-updates-do-not-slow-execution-admission]] Uninterrupted agent operation during deployments
- [[QR-038-dependency-provenance-is-auditable-without-secret-values]] Transparent deployment decisions and history
- [[QR-039-scalable-dependency-updates]] Scalable dependency updates
- [[QR-040-confidential-deployment-metadata]] Confidential deployment metadata
- [[QR-041-responsive-conversations-during-background-work]] Responsive conversations during concurrent background work
- [[QR-042-reliable-offline-updates-and-activity-attribution]] Reliable offline updates and correct activity attribution
- [[QR-043-long-lived-assistants-remain-efficient-and-portable]] Long-lived assistants remain efficient and portable
- [[QR-044-personal-context-and-notifications-respect-user-control]] Personal context and notifications respect user control
- [[QR-045-assistant-upgrades-preserve-accepted-work]] Assistant upgrades preserve accepted work
- [[QR-046-personalization-is-isolated-and-reproducible]] Personalization is isolated and reproducible
- [[QR-047-personalization-does-not-multiply-deployments]] Personalization does not multiply deployments
- [[QR-048-numberless-access-and-identity-reuse-remain-isolated]] numberless access and identity reuse remain isolated
- [[QR-049-handover-is-confirmed-and-recoverable]] handover is confirmed and recoverable
- [[QR-050-communication-failure-domains-remain-isolated]] communication failure domains remain isolated
- [[QR-051-multimedia-meets-profile-quality-and-capacity-budgets]] multimedia meets profile quality and capacity budgets
- [[QR-052-communication-profiles-are-portable-and-independently-qualified]] communication profiles are portable and independently qualified
- [[QR-053-research-results-support-accurate-and-reproducible-comparisons]] Research results support accurate and reproducible comparisons
- [[QR-054-what-rests-on-a-changed-thing-is-found-completely-and-never]] What rests on a changed thing is found completely and never undone unasked

## Constraints

- [[CON-001-project-language-is-english]] Project language is English
- [[CON-002-open-source-under-apache-2-0]] Open source under Apache-2.0
- [[CON-003-self-hostable-with-no-vendor-operated-service-in-the-path]] Self-hostable with no vendor-operated service in the path
- [[CON-004-projections-never-become-command-authority]] Projections never become command authority
- [[CON-005-adapters-never-redefine-domain-state]] Adapters never redefine domain state
- [[CON-006-go-control-plane-and-data-plane-on-postgresql]] Go control plane and data plane with separate PostgreSQL databases
- [[CON-007-native-ims-does-not-require-a-vendor-ai-platform]] Native IMS does not require a vendor AI platform
- [[CON-008-native-telephony-does-not-require-webrtc]] Native telephony does not require WebRTC
- [[CON-009-credential-values-stay-in-the-fleet-trust-zone]] Credential values stay in the fleet trust zone
- [[CON-010-one-logical-agent-rollout-mechanism]] One logical agent rollout mechanism
- [[CON-011-logical-agent-delivery-is-kubernetes-independent]] Logical agent delivery is Kubernetes independent
- [[CON-012-no-internal-contact-center-or-general-media-platform]] no internal contact center or general media platform
- [[CON-013-personal-assistant-communicates-only-with-its-owner]] Personal assistant communicates only with its owner in this release scope
- [[CON-014-first-personal-assistant-journeys-use-goal-task]] First personal assistant journeys use goal task

## Resources

## Roadmap

- [[RDM-001-abandon-of-paused-goal-work]] Abandon of paused goal work
- [[RDM-002-outcome-coverage-in-fact-change-revisions]] Outcome coverage in fact-change revisions
- [[RDM-003-refusal-with-evidence-told-apart-from-other-failures]] Refusal with evidence told apart from other failures
- [[RDM-004-revision-of-stopped-work-with-the-no-progress-check]] Revision of stopped work with the no-progress check
- [[RDM-005-token-and-model-call-counting-in-the-ledger]] Token and model call counting in the ledger
- [[RDM-006-decision-on-reacting-to-external-state-changes]] Decision on reacting to external state changes

## Solution strategy

- [[SOL-001-durable-engine-with-separate-planes-on-postgresql]] Durable engine with separate planes on PostgreSQL
- [[SOL-002-technology-stack-go-postgresql-and-protobuf-first-apis]] Technology stack: Go, PostgreSQL and protobuf-first APIs
- [[SOL-003-decomposition-two-servers-with-roles-connected-through-the-d]] Decomposition: two servers with roles, connected through the database
- [[SOL-004-durable-execution-without-an-external-workflow-engine]] Durable execution without an external workflow engine
- [[SOL-005-trusted-code-decides-the-model-only-proposes]] Trusted code decides, the model only proposes
- [[SOL-006-defense-in-depth-for-tenants-identity-and-credentials]] Defense in depth for tenants, identity and credentials
- [[SOL-007-immutable-releases-delivered-as-desired-state]] Immutable releases delivered as desired state
- [[SOL-008-scale-out-on-postgresql-colocated-by-conversation]] Scale out on PostgreSQL, colocated by conversation
- [[SOL-009-privacy-by-design]] Privacy by design
- [[SOL-010-conversations-as-a-durable-journal-with-live-delivery]] Conversations as a durable journal with live delivery
- [[SOL-011-architecture-rules-enforced-by-tests-and-gates]] Architecture rules enforced by tests and gates
- [[SOL-012-the-goal-manager-reconciles-supervises-and-verifies-goals-in]] The Goal Manager reconciles, supervises and verifies goals in code
- [[SOL-013-workload-specific-isolation-and-trusted-capability-enforcement]] Workload-specific isolation and trusted capability enforcement
- [[SOL-014-standards-based-ims-assistant-with-external-media]] Standards-based IMS assistant with external media
- [[SOL-015-dependency-aware-agent-progressive-delivery]] Dependency-aware agent progressive delivery
- [[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]] Persistent agent-centric interaction and proactive communication
- [[SOL-017-principal-aware-agent-instance-resolution]] Principal-aware agent instance resolution
- [[SOL-018-carrier-multimedia-communication-and-external-handover]] carrier multimedia communication and external handover

## Building blocks

- [[BB-001-control-plane]] Control plane
- [[BB-002-data-plane]] Data plane
- [[BB-003-harness]] Harness
- [[BB-004-fleet-agent]] Fleet agent
- [[BB-005-kubernetes-operator]] Kubernetes operator
- [[BB-006-web-ui]] Web UI
- [[BB-007-cli]] CLI
- [[BB-008-mcp-server]] MCP server
- [[BB-009-voice-gateway]] Voice gateway
- [[BB-010-resource-management]] Resource management
- [[BB-011-release-compiler]] Release compiler
- [[BB-012-rollouts-and-environments]] Rollouts and environments
- [[BB-013-fleet-sync]] Fleet sync
- [[BB-014-release-store]] Release store
- [[BB-015-gateway-role]] Gateway role
- [[BB-016-engine-role]] Engine role
- [[BB-017-execution-providers]] Execution providers
- [[BB-018-goal-manager]] Goal Manager
- [[BB-019-task-planner]] Task Planner
- [[BB-020-behavior-tree]] Behavior Tree
- [[BB-021-semantic-capability-layer]] Semantic Capability Layer
- [[BB-022-react-step-executor]] ReAct step executor

## Runtime scenarios

- [[RS-001-publish-and-roll-out-a-release]] Publish and roll out a release
- [[RS-002-carry-out-a-goal-task-turn]] Carry out a goal_task turn
- [[RS-003-recover-an-operation-after-a-crash]] Recover an Operation after a crash
- [[RS-004-attach-a-second-client-to-a-running-conversation]] Attach a second client to a running conversation
- [[RS-005-keep-the-taxi-when-the-restaurant-cancels-the-table]] Keep the taxi when the restaurant cancels the table
- [[RS-006-revise-the-same-goal-after-a-refusal]] Revise the same goal after a refusal

## Deployment nodes

- [[DN-001-kubernetes-cluster]] Kubernetes cluster
- [[DN-002-identity-provider]] Identity provider
- [[DN-003-secret-store]] Secret store
- [[DN-004-control-database]] Control database
- [[DN-005-data-database]] Data database
- [[DN-006-control-plane-pod]] Control plane pod
- [[DN-007-web-ui-pod]] Web UI pod
- [[DN-008-mcp-server-pod]] MCP server pod
- [[DN-009-fleet-agent-pod]] Fleet agent pod
- [[DN-010-operator-pod]] Operator pod
- [[DN-011-gateway-pod]] Gateway pod
- [[DN-012-engine-pod]] Engine pod

## Crosscutting concepts

- [[CC-001-tenant-isolation-with-row-level-security]] Tenant isolation with row-level security
- [[CC-002-the-engine-is-the-credential-broker]] The engine is the credential broker
- [[CC-003-durable-progress-through-the-operation-ledger]] Durable progress through the Operation ledger
- [[CC-004-observability-without-payloads]] Observability without payloads
- [[CC-005-one-operation-every-surface]] One operation, every surface
- [[CC-006-run-time-configuration-from-the-pinned-release-r-dyn]] Run-time configuration from the pinned release (R-DYN)
- [[CC-007-verification-gates-and-fault-injection]] Verification gates and fault injection

## Decisions

- [[DR-001-runtime-harness-execution-hosts-and-durability]] Runtime, Harness, execution hosts, and durability
- [[DR-002-engine-owned-progression-and-a-single-operation-ledger]] Engine-owned progression and a single Operation ledger
- [[DR-003-scale-out-with-table-partitioning-read-replicas-and-citus]] Scale out with table partitioning, read replicas and Citus
- [[DR-004-retention-erasure-and-gdpr]] Retention, erasure and GDPR
- [[DR-005-secrets-and-credential-encryption-on-aws]] Secrets and credential encryption on AWS
- [[DR-006-the-opentelemetry-api-is-allowed-in-the-core-packages]] The OpenTelemetry API is allowed in the core packages
- [[DR-007-web-architecture-and-identity]] Web architecture and identity
- [[DR-008-license-strategy]] License strategy
- [[DR-009-genkit-go-provides-model-access-tool-calling-mcp-and-skills]] Genkit Go provides model access, tool calling, MCP and skills, under the engine
- [[DR-010-delivery-layer-for-the-robotelos-conversation-protocol]] Delivery layer for the Robotelos Conversation Protocol
- [[DR-011-two-servers-the-control-plane-and-the-data-plane]] Two servers, the control plane and the data plane
- [[DR-012-next-js-web-application-with-go-control-api]] Next.js web application with Go Control API
- [[DR-013-separate-control-plane-and-data-plane-databases-with-a-compi]] Separate control plane and data plane databases, with a compiled flat release
- [[DR-014-shared-runtime-pools-no-workload-per-agent]] Shared runtime pools, no workload per agent
- [[DR-015-fleet-sync-by-watch-manifest-and-observation-and-a-synced-or]] Fleet sync by watch, manifest and observation, and a synced-or-not view
- [[DR-016-openbao-as-a-portable-secrets-and-key-backend]] OpenBao as a portable secrets and key backend
- [[DR-017-control-plane-background-work-stays-on-postgresql-rows-no-ri]] Control plane background work stays on PostgreSQL rows: no River, no DBOS
- [[DR-018-agent-rollouts-and-promotions-as-desired-state-resources]] Agent rollouts and promotions as desired-state resources
- [[DR-019-capabilities-as-control-plane-resources-and-the-release-capa]] Capabilities as control-plane resources and the release capability list (goal_task only)
- [[DR-020-personal-profile-avatars]] Personal profile avatars
- [[DR-021-self-service-delete-personal-account]] Self-service delete personal account
- [[DR-022-two-execution-strategies-goal-task-and-react-separate-and-co]] Two execution strategies, `goal_task` and `react`: separate and comparable
- [[DR-023-the-in-process-step-executor-and-the-harness-message-set-mod]] The in-process step executor and the harness message set (`Model`, `Invoke`, `Emit`, `Yield`)
- [[DR-024-execution-providers-sandboxes-and-webassembly]] Execution providers, sandboxes and WebAssembly
- [[DR-025-agent-visibility-addressing-and-tenant-isolation-on-the-data]] Agent visibility, addressing and tenant isolation on the data plane
- [[DR-026-react-on-the-operation-ledger-mapping-serving-connections-se]] ReAct on the Operation ledger: mapping, serving connections, secret resolver, lease handling
- [[DR-027-delegated-credentials-for-mcp-servers-broker]] Delegated credentials for MCP servers (broker)
- [[DR-028-persistence-of-task-and-effect-derived-from-the-plan-and-the]] Persistence of Task and Effect: derived from the plan and the Operation ledger, no tables of their own
- [[DR-029-typed-ports-derivation-and-progressive-disclosure]] Typed ports, derivation and progressive disclosure
- [[DR-030-measurement-and-the-small-model-benchmark-protocol]] Measurement and the small-model benchmark protocol
- [[DR-031-delegated-identity-for-engine-calls-to-the-control-api-and-c]] Delegated identity for engine calls to the Control API, and claim-based Control API tokens
- [[DR-032-the-built-in-agent-is-a-platform-customer-the-engine-is-the]] The built-in agent is a platform customer; the engine is the only Goal authority; a revision preserves effects
- [[DR-033-version-retention-unused-old-versions-are-purged-by-a-housek]] Version retention: unused old versions are purged by a housekeeping job
- [[DR-034-mcp-connection-changes-roll-out-on-the-connection-with-versi]] MCP connection changes roll out on the connection, with versioned credentials
- [[DR-035-monorepo-application-and-module-boundaries]] Monorepo application and module boundaries
- [[DR-036-the-robotelos-assistant-starts-as-a-react-agent]] The Robotelos Assistant starts as a `react` agent
- [[DR-037-fleet-agent-and-kubernetes-operator-ownership]] Fleet agent and Kubernetes operator ownership
- [[DR-038-provided-agents-one-account-s-agent-offered-to-every-account]] Provided agents: one account's agent offered to every account
- [[DR-039-fine-grained-authorization-extend-the-native-model-no-relati]] Fine-grained authorization: extend the native model, no relationship store now
- [[DR-040-party-access-to-agents]] Party access to agents
- [[DR-041-release-versioning-and-publishing]] Release versioning and publishing
- [[DR-042-voice-barge-in-heard-state-v3b-and-turn-detection-v3c]] Voice barge-in, heard state (V3b) and turn detection (V3c)
- [[DR-043-web-console-distribution-next-js-server-static-export-or-go]] Web console distribution: Next.js server, static export or Go-served SPA
- [[DR-044-test-call-audio-is-recorded-only-at-the-simulated-caller-and]] Test-call audio is recorded only at the simulated caller and never stored in the product
- [[DR-045-unattended-work-observations-wake-standing-goals-repeat-an-u]] Unattended work: observations wake, standing goals repeat, an undone goal gets a successor
- [[DR-046-read-state-per-person-shared-by-their-devices-and-notificati]] Read state per person, shared by their devices, and notifications that are no longer needed
- [[DR-047-widgets-generated-from-capability-results-and-buttons-that-a]] Widgets generated from capability results, and buttons that act through the conversation
- [[DR-048-offers-read-by-a-browser-agent-where-a-source-has-no-interfa]] Offers read by a browser agent where a source has no interface
- [[DR-049-dates-read-from-documents-the-owner-shares]] Dates read from documents the owner shares
- [[DR-050-a-repair-arranged-from-voice-text-and-a-photo]] A repair arranged from voice, text and a photo
- [[DR-051-a-graph-of-the-things-that-capabilities-return]] A graph of the things that capabilities return
- [[DR-052-what-the-types-of-things-mean-is-kept-in-reviewed-term-files]] What the types of things mean is kept in reviewed term files

## Issues
- [[ISS-001-align-agent-delivery-adrs-with-owner-direction]] Align agent delivery ADRs with owner direction
- [[ISS-002-confirm-effective-revision-and-quality-targets]] Confirm effective revision and quality targets
- [[ISS-003-mirror-adrs-0041-to-0051-and-0058]] Mirror ADRs 0041 to 0051 and 0058

## Sources

- [[SRC-001-robotelos-prd-2026-12-02]] Robotelos PRD (2026-12-02)
- [[SRC-002-robotelos-adrs-and-adr-index-2026-12-08]] Robotelos ADRs and ADR index (2026-12-08)
- [[SRC-003-robotelos-open-github-issues-2026-12-08]] Robotelos open GitHub issues (2026-12-08)
- [[SRC-004-robotelos-glossary-docs-architecture-readme-md-2026-12-08]] Robotelos glossary (docs/architecture/README.md, 2026-12-08)
- [[SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]] Robotelos target architecture, deployment charts and binaries (2026-12-08)
- [[SRC-006-robotelos-quality-documents-2026-12-08]] Robotelos quality documents (2026-12-08)
- [[SRC-007-robotelos-external-integrations-2026-12-08]] Robotelos external integrations (2026-12-08)
- [[SRC-008-robotelos-goal-reliability-review-issues-291-to-295]] Robotelos goal reliability review (issues 291 to 295)
- [[SRC-009-workload-isolation-and-capability-security]] Robotelos issue #389 — workload isolation and capability security
- [[SRC-010-vendor-neutral-ims-assistant-issue-449]] Vendor-neutral IMS assistant (issue 449)
- [[SRC-011-purposeful-autonomy-platform-vision]] Robotelos purposeful autonomy platform vision (owner direction)
- [[SRC-012-goal-readability-and-architecture-review]] Goal readability and architecture review
- [[SRC-013-dependency-aware-agent-delivery]] Dependency-aware agent delivery (owner direction and issue 450)
- [[SRC-014-persistent-personal-assistant-experience]] Persistent personal assistant experience research and owner direction
- [[SRC-015-principal-aware-shared-agent-definitions]] Principal-aware shared agent definitions and owner direction
- [[SRC-016-carrier-multimedia-communications]] Carrier multimedia communications and numberless access
- [[SRC-017-personal-assistant-product-epic-and-daily-life-journeys]] Personal assistant product epic and daily life acceptance journeys
- [[SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]] Robotelos personal assistant ADRs and scenario plan (2026-12-26)
- [[SRC-019-terms-things-and-their-relations-design-review-2026-12-29]] Terms, things and their relations: design review 2026-12-29
