# ADR 0048: IMS assistant participation and call control

- **Status:** Accepted, 2026-12-15; amended 2026-12-16 (owner, robotelos/robotelos#618; durable participation, robotelos/robotelos#533). Decision owner: Robert Winkler. Two points are the owner's own decisions, and two more were accepted as recommended on 2026-12-16. The rest was accepted with the document and was not reviewed one by one (see "What the owner decided").
- **Implemented:** no (2026-12-15). The Asterisk External Media proof, the native transport and the participation primitive exist as lab code, and no production path uses them. Neither establishes the IMS profile or operator trust model.
- **Drivers:** [Epic #449](https://github.com/robotelos/robotelos/issues/449), [implementation plan](https://github.com/robotelos/robotelos/pull/451), [ARC SOL-014](https://github.com/robotelos/robotelos-arc/blob/main/wiki/solution-strategy/SOL-014-standards-based-ims-assistant-with-external-media.md). Decision: robotelos/robotelos#531.

## In short

**Problem.** A personal assistant should join an ongoing call between two people on an operator's phone network and leave it again, while the two keep talking. It was open who connects the audio and who may admit the assistant.

**Decision.** The operator runs the media server that carries the call, and Robotelos only asks it to add or remove the assistant. A controller admits the assistant only with a grant from the data plane, a trusted statement of who is in the call, and the current consent of both people. Each call has an id of Robotelos; the ids of the phone protocol SIP stay inside its adapter.

## Durable participation ownership — approved 2026-12-16

Keep the initial ISC proxy stateless and off established-dialog signalling; it has no per-call database, participation or model dependencies. The separate controller has one logical owner per tenant, trusted call identity and generation. Extend existing participation state and data-plane PostgreSQL persistence with atomic ownership, increasing epoch, time-limited owner lease, durable activation receipt, stable assistant resource ID, desired/observed/unknown state and pending effects. A distinct permission lease binds trusted call membership, grant and consent revision; both leases must be valid to open media. No per-packet durable writes or additional lock service. Local media gates fail closed on authority loss/expiry; external cleanup requires qualified provider-side fencing or scoped resources and safe settlement/quarantine. A database epoch alone cannot fence a delayed provider command. Never delete human media or admit overlapping AI access. Initially reconcile and detach after failure; reattach only with fresh verified authority after prior effects settle, not seamless live speech migration. Preserve authorized durable agent work. See robotelos/robotelos#532, robotelos/robotelos#533, robotelos/robotelos#534, robotelos/robotelos#601, robotelos/robotelos#614 and robotelos/robotelos#622 and the implementation plan.

## Native RTP component clarification — 2026-12-16

Pion and RTPengine are complementary: retain the existing Pion-based native RTP/PCM transport behind voice.Transport; qualify RTPengine as external anchor, forwarding and media processing, controlled through a separate scoped Go NG adapter. No new in-process media server or mandatory WebRTC stack. Reuse standalone Pion protocol packages only where needed; robotelos/robotelos#613 owns secure-media qualification. The external provider retains human-media ownership and trusted lifecycle remains a separate responsibility. See robotelos/robotelos#618, robotelos/robotelos#619, robotelos/robotelos#600 and robotelos/robotelos#622.

## RTPengine qualification refinement — 2026-12-16

Separate human media anchoring/ownership, assistant-only participation and authoritative call lifecycle as logical responsibilities, not necessarily separate services. RTPengine is the preferred candidate for future reference and production media anchoring/participation, subject to executable robotelos/robotelos#619 qualification and maintained adapter passing robotelos/robotelos#622. Asterisk remains the current reference; no mandatory RTPengine, conference or LiveKit. Trusted network/call controller may provide lifecycle separately from media provider; RTP inactivity cannot prove hang-up. The stateless AS does not own human media or observe established-dialog BYE. No human media deletion on AI detach; no change to initial topology without separate evidence-based ADR. See the [compatibility kit](../architecture/design-ims-as-compatibility-kit.md).

## What the owner decided

- **Decided by the owner** (Robert Winkler, 2026-12-15, in conversation, after seeing both choices and their effects): an external mixer is the first topology, and sipgo is the SIP library ([ADR 0051](0051-sipgo-as-the-sip-library.md)).
- **Accepted by the owner as recommended** (2026-12-16, together with three other recommendations of the [Application Server design](../architecture/design-ims-application-server.md#3-decisions-of-the-owner)): the participation controller does not run in the Application Server process, and the Application Server leaves the signaling path after the answer (the server is built with robotelos/robotelos#617; no answered call has been tested on a core).
- **Approved by the owner** (2026-12-16, robotelos/robotelos#618): the mixer is one kind of *media participation provider*, an external media element that Robotelos may ask to add and remove the assistant. An IMS conference service, a B2BUA, LiveKit, WebRTC and a named media product are optional. Asterisk stays the reference in the lab. The [compatibility kit](../architecture/design-ims-as-compatibility-kit.md#the-provider-contract-robotelosrobotelos618) describes the contract.
- **Accepted with the document, not reviewed one by one:** who runs the mixer, and the participation and call identity points, in "The decision in short", points 1 to 5 of "Participation authority", the table in "State names", and "When we reconsider".

## Context

An optional personal assistant joins one established two-person call and can be removed while both people keep talking. The media path can fail or be revoked independently of the human call. [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md) continues to govern durable effects and authorization. The decision here concerns the network control boundary, who admits the assistant and what authority the mixed voice session receives.

## Decision

### The decision in short

- **Topology:** The two people are connected through an external media participation provider: a server that carries the audio of the call and can connect the assistant to it. In the lab it is an Asterisk mixer; an IMS conference focus is another option. The operator runs it and it owns its media resources. Robotelos only asks it to add or remove the assistant's leg, which is the assistant's own connection to the call.
- **Participation:** The participation controller owns the assistant's participation. It admits the assistant only with a grant from the data plane, call membership attested by the trusted network integration, and current consent of both people.
- **Call identity:** Robotelos gives each human call its own stable ID. SIP is the protocol that sets up and ends calls. SIP Call-IDs, tags and dialog IDs stay inside the SIP adapter.

The participation point is a target and is not built. Today [voice/participation](../../voice/participation/session.go) enforces the consent of both people and the scope of the call. It trusts its caller, and no participation grant exists (robotelos/robotelos#532).

The IMS core and the mixer are two different parts of the same topology. The IMS core is the operator's call network. It routes the call and can invoke the Robotelos Application Server. In task 0.3 of the [implementation plan](../architecture/ims-assistant-implementation-plan.md) this is Kamailio in the S-CSCF role (the IMS server that applies the service rules). The mixer joins the audio. The plan and this ADR therefore do not conflict.

The participation controller does not run inside the Application Server process, and the Application Server leaves the signaling path once a call is answered. The controller must therefore learn about a hang-up from an authoritative source in the network or the media element; in the lab this is the mixer. When that source is silent or uncertain, the assistant's audio is closed and the people keep talking. Access to the Application Server does not give access to a running call: robotelos/robotelos#619 has to show which real setups allow it. The controller is a process of its own, not the voice gateway (decided by the owner on 2026-12-21, [design](../architecture/design-participation-controller.md), E1; not built yet).

### Topology and options

Use an external mixing bridge or conference focus with established human media paths for the first supported topology. The controller adds or removes only the assistant leg. The isolated native-media lab uses Asterisk ARI with fixed PCMU over UDP/RTP and synthetic participants and permissions. Qualify an actual IMS profile only after its iFC/ISC and the provider's attach, detach and hang-up signals are observed on a pinned core. An in-path signaling B2BUA requires a separate topology decision supported by service-chain and rollback traces.

| Option | Effect on call control and failure |
| --- | --- |
| External focus for pre-anchored human media | Minimal assistant authority over human legs. Depends on an actual focus that the operator can control. The shared mixer remains an infrastructure dependency. |
| In-path signaling B2BUA at setup | Can own both signaling legs and negotiate topologies. Introduces responsibility for established dialogs and partial offer/answer recovery. Decide only when the supported focus cannot meet the requirement. |
| Record routing or a trunk dialing an assistant | Provides an observation point or participant leg. An external controller must separately prove it can change an established call. |

### When we reconsider

The first topology does not fit an operator in these two cases:

- The operator's call audio does not run through a media participation provider.
- The operator does not let Robotelos ask that provider to add or remove the assistant.

Then we need a separate decision about an in-path B2BUA, a program in the middle of the call that owns both call legs. sipgo and Sippy are compared again for that decision.

It is not proven that an operator has such a provider and lets Robotelos use it. The calls in our lab go through the mixer from the start, so the lab does not answer this question.

## Participation authority

1. The trusted network integration attests tenant, subscriber membership and an opaque call reference. The data plane matches a separately authenticated account principal, selected agent and entitlement. A versioned participation grant binds those facts to an activation ID, call generation, allowed audience and expiry. The gateway consumes that scoped result from a trusted controller.
2. Keep the synthetic lab permissions explicit for both parties. The production profile must state which participant events authorize, refuse and revoke processing, how they are correlated to a live call, and how the announcement is delivered ahead of any AI media. Require a capable profile before attaching or opening the media gate.
3. Treat the mixed transcript as an untrusted source in a dedicated shared conversation. Limit its tools, context and spoken output to the allowed shared scope. Private owner actions use an authenticated channel to authorize the exact action through the ordinary data-plane policy path. Authorization to run an effect and permission to disclose its result are checked independently.
4. Reserve the stable assistant participation and provider resource identifier before requesting allocation. The state transition owner deduplicates equivalent requests and fences stale owners. On an uncertain result query the reserved resource, reconcile before retry, and leave the participation inactive until media and authorization are known.
5. On consent loss, dismissal or hang-up, close ingestion and playout, fence late transcripts and expire media authorization if renewal is lost. Delete only the assistant resource. A dispatched operation retains its identity and resolves uncertainty through the Engine. Recheck authority before any new effect dispatch or effectful retry.

### State names

The plan, the epic and the architecture pages (ARC) use other names than the code. This table connects them. Code and text about code in this repository use the code names.

| Meaning | Name in the plan, the epic or ARC | Name in `voice/participation` |
| --- | --- | --- |
| Asked, not yet checked | requested | No state. `Reserve` answers at once. |
| Allowed and place reserved. The assistant is being added, no audio yet. | authorized, joining | `reserved` |
| The assistant can hear and speak | active | `active` |
| Audio is closed, but the resource is not yet confirmed as gone. Causes: hang-up, dismissal, or lost consent or lease. | leaving, "cleanup pending" | `closing`. `State()` reports it, and the removal writes it to the record. Cleanup returns `ErrCleanupUnconfirmed` when it cannot confirm the removal. |
| The resource is confirmed as gone, or was never created | ended | `ended` |
| It did not work | failed | **Decided 2026-12-16:** no state "failed", also not in the [stored model](../architecture/design-durable-participation.md#3-what-is-stored). In the code today: a refused `Reserve` returns only an error. After a failed create or attach, the caller gets an error and the state becomes `closing` or `ended` through cleanup. |
| The provider's result is unknown | "uncertain", `UNKNOWN` (robotelos/robotelos#533) | **Decided 2026-12-16:** no state of its own. The [stored model](../architecture/design-durable-participation.md#3-what-is-stored) has `observed = unknown` beside the state. In the code today: the record keeps `Unclear`, and the place in the call stays taken until the settle time has passed and the provider does not show the resource. |

The names come from [session.go](../../voice/participation/session.go) and [cleanup.go](../../voice/participation/cleanup.go). The last two rows follow the stored model of robotelos/robotelos#533. Its tables exist; this code does not know them. `runtime/participation` connects the two; `robotelos-participation` uses it for the sweep and the search, nothing deploys that process yet, and no process lets an assistant in. This ADR changes no code.

In point 4 above, "inactive" means "not active". It is not a state.

## Current code and the first authority fixture

- [Gateway Start](../../voice/gateway/gateway.go) currently opens a conversation using the request's user token. [Room dispatch grants](../../voice/agent/grant/grant.go) carry account, conversation and participant, with a replay seam. They do not bind an IMS call generation, selected agent or grants for the audio audience. Keep the two admission paths separate until a shared claim contract is verified.
- [Voice bridge](../../voice/bridge/bridge.go) carries already-authorized connections and ends the subscription on disconnect. Keep native call teardown at that boundary. The [Engine dispatch path](../../runtime/dataplane/engine/engine.go) records intent and fences the operation before invoking the provider. Insert a call-derived authority check at the final relevant dispatch boundary if the chosen authority model requires one. Exercise the ReAct dispatch path if the selected personal-agent release uses it.
- Reuse the deterministic reservation fixture in [scenario fakes](../../runtime/internal/suites/scenarios/fakes.go) and [booking lineage tests](../../runtime/dataplane/engine/lineage_integration_test.go). For the first durable acceptance case the authenticated owner confirms the exact reservation and explicitly grants continuation beyond the call. A second fixture grants only call-scoped authority and ends the call before dispatch to prove denial. Use the same operation identity for any uncertain result and verify resume via an authenticated client.

## Library and component boundaries

| Component | Scope and reason |
| --- | --- |
| sipgo at `2b7047b9adb8`, with `github.com/gobwas/ws v1.5.0` in the patched spike | **Chosen** for the first topology, as release v1.7.5, which is the same code ([ADR 0051](0051-sipgo-as-the-sip-library.md)). Go-first baseline for parsing, transport, SIP transactions, timers and UAC/UAS dialogs. Robotelos's test controller correlates the legs and delegates each leg's request handling to sipgo. The dependency override addresses the advisory observed in the original graph. The Application Server uses only its message package (robotelos/robotelos#617). ADR 0051 lists the conditions for the first product import and what is not proven. |
| Sippy Go B2BUA at `602578ae8e41` | **Not chosen** for the first topology ([ADR 0051](0051-sipgo-as-the-sip-library.md)). Alternative when the supported IMS topology requires two owned human dialogs. Its existing UA state machines and transaction manager can reduce per-leg implementation. The spike uses Linux CGo for its clock and runs without the embedded RTPProxy. Adoption depends on how its public call-controller and SDP interfaces behave in the required failure cases. |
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

The [pinned Asterisk lab](https://github.com/robotelos/robotelos/actions/runs/48990611310/job/150684033368) verified mixer behavior with synthetic RTP endpoints and with two actual loopback SIP dialogs. It exercised audio before assistant attachment, mix-minus and assistant removal with human audio preserved. The [Asterisk SIP lab PR #455](https://github.com/robotelos/robotelos/pull/455) is merged. The work of the [gateway composition PR #456](https://github.com/robotelos/robotelos/pull/456) is on `main` through [PR #486](https://github.com/robotelos/robotelos/pull/486). The evidence still needed includes real ISC invocation and return, a qualified second IMS core, operator policy and production failure/capacity thresholds. Track those pending checks in [the epic](https://github.com/robotelos/robotelos/issues/449).
