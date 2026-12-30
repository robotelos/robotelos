---
id: QR-030
type: quality-requirement
title: "AI failure does not end the human call"
status: draft
created: 2026-12-12
updated: 2026-12-16
sources: ["[[raw/sources/SRC-010-vendor-neutral-ims-assistant-issue-449]]"]
related: []
tags: [quality-requirement]
dimensions: [reliable]
priority: should
testable: true
---

# AI failure does not end the human call

**Why this matters.** A personal assistant is optional to the phone call. An AI outage must not become a telephony outage. Distinguish an AI-side failure from a failure of a shared media server, IMS core or in-path signaling owner.

**Q42 dimensions.** Reliable.

## Scenario A — failure isolated to the assistant (required)

- **Source.** Caller, voice worker, STT/TTS provider or agent runtime.
- **Stimulus.** During an established A–B call, dismiss the assistant; alternatively kill the voice worker, fail the speech provider, or lose only the assistant's RTP leg.
- **Environment.** Each supported call topology with healthy IMS, human media and conference resources; test both before activation and while the agent is participating. Use synthetic continuous bidirectional human audio with sequence markers.
- **Response.** Stop assistant audio, detach only the AI leg, keep A and B connected and exchanging audio, and clean up its resources without cancelling authorized durable work.
- **Measure.** Zero unintended terminations of the logical A–B telephone call (no user redial required); an intentional dialog replacement is allowed only if authorized, correlated and successfully preserves the call within the audio-gap budget. Record unexpected human-leg termination and failed replacement separately; zero new unintended agent legs; no loss of human audio in healthy steady state attributable to the assistant failure. For activation/removal transitions, report maximum continuous human-audio gap relative to baseline; proposed lab budget <= 200 ms. For reachable assistant resources, proposed cleanup deadline <= 5 s from fault detection to confirmed removal in provider inventory. Report injection-to-detection separately and include all failed cleanup attempts. Run each injected fault at least 30 times and report failures, not just averages.

## Scenario B — infrastructure or signaling failure (separate recovery envelope)

- **Stimulus.** Kill the in-path AS, lose a shared conference resource or interrupt the network during re-INVITE. Include a lost reply after provider allocation and a partial two-leg media change if the selected profile can produce one.
- **Response.** Preserve/restore the original call when the chosen topology supports it; otherwise record the actual loss of service, reconcile uncertain resources without blind retries, and release resources when reachable.
- **Measure.** Report logical call survival, dialog replacements/correlation, audio outage duration, recovery time and leaks separately for every fault and topology. No blanket fail-open claim for unsupported recovery. The selected topology must state the supported failure envelope and operator acceptance criteria before production.

## Scenario C — controller crash and uncertain resource effects

- **Source.** Participation worker, replacement worker, durable store or media-control connection.
- **Stimulus.** Kill the owner before allocation, after provider success but before recording the response, or during removal; delay a create reply across takeover; partition an old controller while a replacement claims ownership.
- **Environment.** Two controller replicas, durable store, qualified media provider and healthy human call; independent audio and resource-inventory probes. Repeat with a DB outage and restore.
- **Response.** Stop AI media on authority loss, recover the recorded reservation and unknown effect, prevent overlapping participation, reconcile assistant-only resources and report pending until removal is confirmed. Fresh authorized reattachment may follow safe settlement; seamless speech migration is not required.
- **Measure.** Zero unintended human-call releases, zero duplicate live assistant resources, zero unauthorized frames admitted after local gate closure, zero terminal cleanup claims without confirmed absence. Report fault-to-detection, gate closure, provider cleanup and reattachment time separately; use existing proposed budgets for reachable resources, not for unreachable infrastructure. Record unresolved cleanup explicitly and retry within the declared policy.

**Applies to.** [[FR-112-invite-a-personal-agent-into-an-ongoing-call]], [[FR-114-join-and-leave-with-native-telephony-media]].

**Verification evidence.** SIP traces for both human legs, synthetic audio continuity traces and media resource inventory before/after. An unchanged SIP dialog is not evidence that speech continued; conversely a valid replacement of a dialog is not necessarily a call drop. For any supported replacement or re-INVITE path, test both successful migration and a failed/partial migration, including human audio before, during and after; assert no stale leg can resurrect the assistant. The numerical gap/cleanup limits and repetition counts are proposed lab targets, not validated carrier SLAs.

Source and implementation: [Robotelos epic #449](https://github.com/robotelos/robotelos/issues/449).
