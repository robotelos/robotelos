---
id: QR-034
type: quality-requirement
title: "Telephony remains available under AI overload and drain"
status: draft
created: 2026-12-12
updated: 2026-12-16
sources: ["[[raw/sources/SRC-010-vendor-neutral-ims-assistant-issue-449]]"]
related: ["[[QR-013-one-noisy-principal-does-not-starve-others]]"]
tags: [quality-requirement]
dimensions: [reliable, efficient, operable]
priority: should
testable: true
---

# Telephony remains available under AI overload and drain

**Why this matters.** A burst of assistant requests, a slow speech provider or a rolling upgrade should not consume the resources needed to handle ordinary telephone calls.

**Q42 dimensions.** Reliable, Efficient, Operable.

## Scenario A — capacity exhaustion

- **Source.** Multiple subscribers and a slow or unavailable AI provider.
- **Stimulus.** Reach the configured concurrent assistant/media limit and continue sending activation requests while ordinary calls and existing AI sessions are active.
- **Environment.** A declared, reproducible supported lab topology with separate signaling and media/resource limits, hardware and offered load recorded.
- **Response.** Bound admission, queues and timeouts; reject or defer new AI joins with an explicit reason, preserve ordinary call routing, and isolate tenants and active calls. Protect the capacity needed for existing SIP dialog messages, session refreshes, transaction responses and teardown independently from new assistant admission.
- **Measure.** At the configured limit and above it, zero unintended human call releases attributable to AI saturation; active AI resource count never exceeds the configured admission limit; queues do not exceed configured bounds; refusals terminate within the configured timeout; in-dialog refresh, termination and cleanup complete within the declared protocol/profile deadlines while AI admission is saturated; ordinary call setup is checked against [[QR-031-ims-integration-adds-bounded-latency]] under matched load. Report achieved concurrency, p95/p99, errors, resource use and recovery; no universal calls-per-second target is assumed.

## Scenario B — planned maintenance

- **Source.** Operator.
- **Stimulus.** Mark an instance draining or disable AI admission while calls and agent media sessions are active.
- **Response.** Stop new AI admission, maintain ownership/route affinity for supported existing sessions, and finish or detach assistant legs according to policy; do not terminate human calls just to deploy an AI update.
- **Measure.** Zero new assistant admissions on the drained instance after admission closure; zero human call releases attributable to normal planned drain; resource inventory returns to baseline after existing sessions finish or approved cleanup completes. At the declared deployment deadline, defer retirement of an instance that still owns established dialogs unless a tested handover has completed. Report drain duration, timeouts and any topology where safe drain is unsupported. Crash recovery is a separate scenario in [[QR-030-ai-failure-does-not-end-the-human-call]].

**Verification evidence.** Load and drain traces, per-tenant counters, SIP and bidirectional human audio assertions, queue high-water marks and resource inventory. Provide health/readiness and privacy-safe counters for operators to diagnose saturation or stuck cleanup. Select actual production capacity, limits and drain deadlines with the operator; the lab checks enforce configured bounds, not an invented carrier SLA.

## Scenario C — replica scaling and independent recovery

- **Source.** Operator or failed AS/participation worker.
- **Stimulus.** Add/remove AS replicas; add/remove controller/voice replicas under active calls, concurrent invitations and renewal load. Crash one AS before/during/after setup; separately crash/partition one participation owner.
- **Response.** AS replicas process ordinary calls without shared per-call state in the declared profile, subject to valid SIP routing/default handling. Active media retains affinity to its owner; new owners claim safely, close unauthorized media and reconcile before reattachment. Ordinary calls do not wait for controller recovery. Drain releases assistant resources or waits for supported sessions without dropping human calls.
- **Measure.** Zero unintended human releases attributable to AI-only failure or planned drain on healthy human infrastructure; at most one live assistant per call generation; no duplicate provider allocations or premature cleanup confirmation. Report setup failures/retransmissions, routing behavior, active session capacity, CPU/memory, ownership renewal overhead, takeover and cleanup timing, and scaling efficiency; capacity targets remain profile-specific. AS failover and AI controller recovery are separate evidence and shared-media outages have a separate envelope.

**Applies to.** [[FR-116-integrate-the-ai-service-into-an-ims-network]], [[FR-112-invite-a-personal-agent-into-an-ongoing-call]], [[FR-114-join-and-leave-with-native-telephony-media]].

Source: [Robotelos epic #449](https://github.com/robotelos/robotelos/issues/449).
