# ADR 0048: IMS assistant participation and call control

- **Status:** Proposed
- **Implemented:** no (2026-12-15). The Asterisk External Media proof, the native transport and the participation primitive exist as lab code, and no production path uses them. Neither establishes the IMS profile or operator trust model.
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

## Library and component boundaries

| Component | Scope and reason |
| --- | --- |
| sipgo at `2b7047b9adb8`, with `github.com/gobwas/ws v1.5.0` in the patched spike | Go-first baseline for parsing, transport, SIP transactions, timers and UAC/UAS dialogs. Robotelos's test controller correlates the legs and delegates each leg's request handling to sipgo. The dependency override addresses the advisory observed in the original graph. Production adoption remains subject to regression and profile evidence. |
| Sippy Go B2BUA at `602578ae8e41` | Alternative when the supported IMS topology requires two owned human dialogs. Its existing UA state machines and transaction manager can reduce per-leg implementation. The spike uses Linux CGo for its clock and runs without the embedded RTPProxy. Adoption depends on how its public call-controller and SDP interfaces behave in the required failure cases. |
| Robotelos `voice/rtp` and Pion RTP `v1.10.6` | Pion parses and constructs RTP packets. Robotelos owns fixed PCMU encoding/decoding, pacing, source filtering and lease-bound media admission. Both candidates use the same Robotelos RTP probe. |
| Asterisk ARI, existing Voice Gateway and Robotelos Test SDK | Asterisk is the pinned lab mixer and external media control target. The gateway runs the assistant session using its existing abstractions. The Test SDK grades evidence for consent, the announcement, attachment and removal. Asterisk supplies evidence for the declared lab profile. |
| SIPp 3.7.2 | Drives identical loopback UAC/UAS scenarios against each candidate. The endpoint scripts assert SIP messages independently of the stack under test. |

Choose a single protocol stack per deployment topology. Its dialog and transaction state stays inside the adapter. Robotelos owns the logical call ID, owns authorization and participant consent, and coordinates the assistant leg. The external mixer owns its media resources. The [pinned signaling study](../architecture/ims-signaling-reuse-study.md) records dependency and license evidence and the reasons for keeping Diago/Diagox, LiveKit SIP and the other implementations as references in this slice.

## Protocol verification and evidence boundaries

| Layer | Observation and completion criteria |
| --- | --- |
| SIP transactions and dialogs | The shared SIPp corpus checks INVITE/200/ACK/BYE on both sides, a `486 Busy Here` and ACK on both legs, and a fresh accepted call in the same process. sipgo also asserts a fresh outbound Call-ID in the fixture. The pinned upstream suites supply separate transaction coverage. Extend the common corpus to check per-leg tags, route sets and CSeq, fork/CANCEL and late 2xx, re-INVITE glare and rollback, REFER/Replaces and negotiated session refresh against the selected profile. [SIP specification](https://www.rfc-editor.org/rfc/rfc3261) · [Busy and accepted fixtures](https://github.com/robotelos/robotelos/actions/runs/49135235576) |
| RTP and offer/answer | SIPp verifies the expected SDP on both sides. The same RTP adapter sends distinct PCMU tones and each endpoint must decode three consecutive frames matching its peer's tone. Successful SIP or arriving UDP packets alone cannot satisfy this check. [Decoded PCMU matrix](https://github.com/robotelos/robotelos/actions/runs/49135469381) |
| Assistant participation | Run the existing Voice Gateway, ARI and Test SDK through each audited candidate and keep the evidence report. Require denied activation before media allocation, a decoded announcement at both endpoints before assistant media, idempotent activation, assistant audio at both endpoints, and continued human audio after revocation. This is a pre-anchored Asterisk SIP lab. [Candidate/Asterisk matrix](https://github.com/robotelos/robotelos/actions/runs/49141652138) |
| IMS, external MRF and carrier profile | Observe originating and terminating ISC on configured cores with matching iFCs, assert service-chain continuation and trusted identities, then verify the actual focus/MRF control operations, rollback and decoded media. Keep SIP lab, IMS, MRF and carrier results separate. [3GPP TS 24.229](https://www.3gpp.org/dynareport/24229.htm) · [Qualification plan](../architecture/ims-assistant-implementation-plan.md) |

### CANCEL and ACK ordering evidence

The common fixture waits for ringing before sending CANCEL and verifies the CANCEL response, the INVITE's 487, ACK and viability of the next call. Both candidates passed that case. The late-answer case lets the outbound INVITE return 200 after cancellation of the inbound call. The peer must observe ACK and BYE before it passes. Patched sipgo needed an explicit cleanup branch in the test adapter: when the canceled `WaitAnswer` leaves a successful response, acknowledge and end that outbound dialog using a bounded cleanup context. [Ring cancellation and late-answer results](https://github.com/robotelos/robotelos/actions/runs/49143815543)

A separate fixture withholds the inbound INVITE ACK until the candidate answers BYE. It reproduces sipgo's `No ACK received` result while both SIP legs still terminate and the next call succeeds. At this revision `ReadBye` ends the dialog, and `WriteResponse` returns the error if it sees the terminal state while waiting for confirmation. This establishes one cause of the upstream assertion. Keep upstream results visible alongside the wire result. Sippy retransmits its INVITE 200 in the reordered case. The downstream endpoint received BYE and answered it. The upstream endpoint timed out waiting for its BYE response. In the late-answer test, the downstream endpoint received ACK but no BYE even with a fixture that accepts either ACK and BYE arrival order. [sipgo dialog server](https://github.com/emiago/sipgo/blob/2b7047b9adb800cb5c5dd554144df9adde38f91c/dialog_server.go) · [Sippy wire observations](https://github.com/robotelos/robotelos/actions/runs/49144282605/job/151176162605)

The 200 response to CANCEL and the INVITE's 487 can be delivered in either order. The revised SIPp caller requires both responses and ACKs the 487 immediately. [Order-independent cancellation matrix](https://github.com/robotelos/robotelos/actions/runs/49144710718)

## IMS qualification

The [provider independence review](../architecture/ims-provider-independence-review.md) records the current boundaries and the separate core, signaling, conference-control and transport acceptance gates.

Record the following in a versioned operator profile, with one result per direction.

- Originating and terminating iFC selection, ordering and service-chain return. Verify downstream service continuation and initial AS outage behavior under the selected timer and default-handling policy.
- Network-derived identity and call correlation needed for safe activation. Record the dialog authority for the focus, normal call bypass, emergency fixture routing, and the behavior of disablement and drain with in-flight dialogs.
- Conference control and media offer/answer profile, codecs, encryption and peer trust. Test decoded audio at each receiver and separate the local media gate acknowledgement from audio already transmitted.
- Failure and recovery boundaries for AI-only failure, unreachable controller, in-path signaling owner and shared mixer or IMS outages. Keep established signaling ownership during drain unless a handover has been tested.

The [pinned Asterisk lab](https://github.com/robotelos/robotelos/actions/runs/48990611310/job/150684033368) verified mixer behavior with synthetic RTP endpoints and with two actual loopback SIP dialogs. It exercised audio before assistant attachment, mix-minus and assistant removal with human audio preserved. [Asterisk SIP lab PR #455](https://github.com/robotelos/robotelos/pull/455) and the [gateway composition PR #456](https://github.com/robotelos/robotelos/pull/456) are in review. The evidence still needed includes real ISC invocation and return, a qualified second IMS core, operator policy and production failure/capacity thresholds. Track those pending checks in [the epic](https://github.com/robotelos/robotelos/issues/449).
