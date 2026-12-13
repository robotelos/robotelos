# ADR 0048: IMS assistant participation and call control

- **Status:** Proposed
- **Implemented:** no (2026-12-12). An Asterisk External Media proof and a native transport are in review. Neither establishes the IMS profile or operator trust model.
- **Drivers:** [Epic #449](https://github.com/robotelos/robotelos/issues/449), [implementation plan](https://github.com/robotelos/robotelos/pull/451), [ARC SOL-014](https://github.com/robotelos/robotelos-arc/blob/8910f488c2f743a206bcb024bcbc789192bf3210/wiki/solution-strategy/SOL-014-standards-based-ims-assistant-with-external-media.md).

## Context

An optional personal assistant joins one established two-person call and can be removed while both people keep talking. The media path can fail or be revoked independently of the human call. [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md) continues to govern durable effects and authorization. The decision here concerns the network control boundary, who admits the assistant and what authority the mixed voice session receives.

## Proposed decision

Use an external mixing bridge or conference focus with established human media paths for the first supported topology. The controller adds or removes only the assistant leg. The isolated native-media lab uses Asterisk ARI with fixed PCMU over UDP/RTP and synthetic participants and permissions. Qualify an actual IMS profile only after its iFC/ISC and conference control are observed on a pinned core. An in-path signaling B2BUA requires a separate topology decision supported by service-chain and rollback traces.

| Option | Effect on call control and failure |
| --- | --- |
| External focus for pre-anchored human media | Minimal assistant authority over human legs. Depends on an actual focus that the operator can control. The shared mixer remains an infrastructure dependency. |
| In-path signaling B2BUA at setup | Can own both signaling legs and negotiate topologies. Introduces responsibility for established dialogs and partial offer/answer recovery. Decide only when the supported focus cannot meet the requirement. |
| Record routing or a trunk dialing an assistant | Provides an observation point or participant leg. An external controller must separately prove it can change an established call. |

## Participation authority

1. The trusted network integration attests tenant, subscriber membership and an opaque call reference. The data plane matches a separately authenticated account principal, selected agent and entitlement. A versioned participation grant binds those facts to an activation ID, call generation, allowed audience and expiry. The gateway consumes that scoped result from a trusted controller.
2. Keep the synthetic lab permissions explicit for both parties. The production profile must state which participant events authorize, refuse and revoke processing, how they are correlated to a live call, and how the announcement is delivered ahead of any AI media. Require a capable profile before attaching or opening the media gate.
3. Treat the mixed transcript as an untrusted source in a dedicated shared conversation. Limit its tools, context and spoken output to the allowed shared scope. Private owner actions use an authenticated channel to authorize the exact action through the ordinary data-plane policy path. Authorization to run an effect and permission to disclose its result are checked independently.
4. Reserve the stable assistant participation and provider resource identifier before requesting allocation. The state transition owner deduplicates equivalent requests and fences stale owners. On an uncertain result query the reserved resource, reconcile before retry, and leave the participation inactive until media and authorization are known.
5. On consent loss, dismissal or hang-up, close ingestion and playout, fence late transcripts and expire media authorization if renewal is lost. Delete only the assistant resource. A dispatched operation retains its identity and resolves uncertainty through the Engine. Recheck authority before any new effect dispatch or effectful retry.

## Current code and the first authority fixture

- [Gateway Start](../../voice/gateway/gateway.go) currently opens a conversation using the request's user token. [Room dispatch grants](../../voice/agent/grant/grant.go) carry account, conversation and participant, with a replay seam. They do not bind an IMS call generation, selected agent or grants for the audio audience. Keep the two admission paths separate until a shared claim contract is verified.
- [Voice bridge](../../voice/bridge/bridge.go) carries already-authorized connections and ends the subscription on disconnect. Keep native call teardown at that boundary. The [Engine dispatch path](../../runtime/dataplane/engine/engine.go) records intent and fences the operation before invoking the provider. Insert a call-derived authority check at the final relevant dispatch boundary if the chosen authority model requires one. Exercise the ReAct dispatch path if the selected personal-agent release uses it.
- Reuse the deterministic reservation fixture in [scenario fakes](../../runtime/internal/scenarios/fakes.go) and [booking lineage tests](../../runtime/dataplane/engine/lineage_integration_test.go). For the first durable acceptance case the authenticated owner confirms the exact reservation and explicitly grants continuation beyond the call. A second fixture grants only call-scoped authority and ends the call before dispatch to prove denial. Use the same operation identity for any uncertain result and verify resume via an authenticated client.

## Go signaling alternatives

[The pinned signaling reuse study](../architecture/ims-signaling-reuse-study.md) compares sipgo, Sippy, Diago/Diagox, LiveKit, VectorCore and external references. The first ISC/focus spike should use sipgo as the low-level baseline. If the network requires Robotelos to own both human dialogs, compare Sippy as the candidate that can reuse a UA and transaction state machine per leg. Preserve one SIP stack as the only protocol-state owner for each dialog. Operator profile, fork/cancel and partial replacement evidence decides the deployed choice. sipgo passed its transaction and dialog suites with CGo disabled. Sippy passed its two-leg SIPp smoke with Linux CGo enabled and embedded RTPProxy disabled. The common decoded-audio and failure proof and library acceptance remain open.

## IMS qualification

Record the following in a versioned operator profile, with one result per direction.

- Originating and terminating iFC selection, ordering and service-chain return. Verify downstream service continuation and initial AS outage behavior under the selected timer and default-handling policy.
- Network-derived identity and call correlation needed for safe activation. Record the dialog authority for the focus, normal call bypass, emergency fixture routing, and the behavior of disablement and drain with in-flight dialogs.
- Conference control and media offer/answer profile, codecs, encryption and peer trust. Test decoded audio at each receiver and separate the local media gate acknowledgement from audio already transmitted.
- Failure and recovery boundaries for AI-only failure, unreachable controller, in-path signaling owner and shared mixer or IMS outages. Keep established signaling ownership during drain unless a handover has been tested.

The [pinned Asterisk lab](https://github.com/robotelos/robotelos/actions/runs/48990611310/job/150684033368) verified mixer behavior with synthetic RTP endpoints and with two actual loopback SIP dialogs. It exercised audio before assistant attachment, mix-minus and assistant removal with human audio preserved. [Asterisk SIP lab PR #455](https://github.com/robotelos/robotelos/pull/455) and the [gateway composition PR #456](https://github.com/robotelos/robotelos/pull/456) are in review. The evidence still needed includes real ISC invocation and return, a qualified second IMS core, operator policy and production failure/capacity thresholds. Track those pending checks in [the epic](https://github.com/robotelos/robotelos/issues/449).
