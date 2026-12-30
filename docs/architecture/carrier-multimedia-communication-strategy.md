# Carrier multimedia communication strategy

> Status: PROPOSED | 2026-12-17 | Owner direction: carrier-grade omnichannel agent communication, no mandatory telephone number for web users, no internal contact center. No new accepted ADR, deployment mandate, implementation or carrier qualification claim. Related [IMS epic #449](https://github.com/robotelos/robotelos/issues/449), [principal-aware concierge #640](https://github.com/robotelos/robotelos/issues/640), [persistent assistant #592](https://github.com/robotelos/robotelos/issues/592).

## 1. Mission and scope

Give operators a viable open, developer-friendly alternative to mandatory external real-time communications platforms for AI services, by exposing operator connectivity and qualified media capabilities through common APIs. Customers use a personal concierge or customer-service assistant by native phone, website or app; they can invite authorized humans/agents, share media and transfer to existing human services. Agents retain authorized context and accepted work independently of communication links. Support non-telco deployments as well. This is not a mandate to build a carrier core, MRF, SFU, CCaaS, CRM or new media protocol.

| Required outcome | Proposed acceptance |
|---|---|
| Numberless web access | Authenticated web principal with no number/SIM can start an audio session; restricted guest access optional; no shared private context on reassignment. |
| Native phone and web/app parity | Same eligible principal resolves same logical assistant and authorized conversation; channel permissions remain independent. |
| Programmable communication | Documented SDK/API for session admission, invite/join/leave, negotiated media publication/subscription and transfer; no exposure of proprietary room IDs as domain identity. |
| Multimedia | Audio first; qualified multiparty audio/video, selective tracks, screensharing/data, and mixed legacy endpoint interoperability as declared profiles. |
| Human handover | Route to configured external hotline/CCaaS, correlate and confirm outcome, authorized context only, recover unknown outcomes without duplicate transfer. |
| Independence | Native IMS does not require LiveKit/WebRTC; demonstrate an alternative operator-native or self-hosted path for the claimed profiles; existing LiveKit remains supported. |

## 2. Access profiles, not a single mandatory topology

| Profile | Identity / signaling | Media and control |
|---|---|---|
| Native IMS | Existing operator registration, trusted subscriber/call binding, ISC proxy for in-call assistant | Existing operator media/participation controller, native RTP/SRTP; see ADR 0048/0051. |
| Direct application WebRTC | OIDC/web session, scoped admission and application signaling; no IMS registration required | Existing LiveKit adapter or qualified direct Pion transport; TURN, ICE, DTLS-SRTP, codec and network recovery. |
| WebRTC access to IMS | Operator-qualified WIC access, individual IMS identity or allocated IMPU/IMPI association; web authorization and network trust | Operator eP-CSCF/eIMS-AGW; no assumption of support in current network. |
| Application gateway to IMS | Web principal remains app identity, gateway uses authorized SIP identity/leg; no individual IMS subscription required for browser | SBC/media interworking, negotiated bridging, authorized transfer/PSTN identity. |

A pure web conversation need not traverse IMS. An operator may choose IMS conferencing for browser participants as well. No browser-facing API requires a personal E.164 number; PSTN origination still requires an authorized operator identity and policy. A pooled identity is leased, bound to verified principal or restricted guest, scoped by tenant/session/generation, revoked, deregistered and quarantined until old registrations/dialogs/credentials/effects settle; do not map caller ID, number or allocated SIP URI directly to personal data. Use existing principal resolver and #647 for verified IMS bindings. A guest has no access to a private concierge unless separately authorized.

Candidate standards: [TS 23.228 Annex U](https://www.etsi.org/deliver/etsi_ts/123200_123299/123228/16.05.00_60/ts_123228v160500p.pdf), TS 24.371, [TS 33.203 Annex X](https://www.etsi.org/deliver/etsi_ts/133200_133299/133203/18.00.00_60/ts_133203v180000p.pdf), RFC 7118 (SIP over WebSocket), RFC 8445 (ICE), RFC 5764 (DTLS-SRTP), RFC 8831 (WebRTC Data Channels). Exact releases, optional access profiles and security procedures must be pinned in a qualification plan; do not claim a generic SIP/WSS gateway conforms to Annex U.

## 3. Logical responsibility and state ownership

| Responsibility | Owner |
|---|---|
| Agent definition/revision, represented principal, durable conversation, work and external effect ledger | Existing Robotelos data plane and control plane |
| Communication admission, participant/leg correlation, policy, authorized media and handover intent | Proposed extension of existing voice/participation contracts; determine minimal API and placement from code first |
| Network call, registration, dialog, conference and media allocations | Actual SIP endpoint, IMS/operator controller, gateway or qualified media provider, according to profile |
| Media frames, jitter buffers, DTLS/ICE, codec and speech stream state | Affine live transport/media worker or external provider; no per-frame DB |
| Routing staff, queues, workforce, agent desktop, CRM and contact center reports | External CCaaS/human service |
| Authorized context projection and handover correlation | Robotelos; external provider owns its interaction and queue state |

Conversation, communication session, participant, call leg, media track and connection are distinct lifetimes. Prefer existing typed identity and transport contracts; no mandated new microservices/tables. Persist only necessary nonsecret intent, resource references, generation/owner/permission revisions, external effect and observed lifecycle. Reuse PostgreSQL, existing event/reconciliation semantics and principal isolation. Do not equate transport recovery with recovery of accepted work. Current stateless ISC AS remains without Record-Route, media, model or DB dependencies; stateful call control only in a distinct qualified role when a new topology requires it. No arbitrary mid-call RTP access via ISC.

### Multimedia control

Expose capabilities for audio, video, data, screen, participant admission/removal, conference control, selective subscription/publication, transfer and codec/security constraints; negotiate, reject unsupported combinations or disclose an authorized downgrade. Never pretend a mixed audio stream provides attributable individual tracks. External conference focus/MRFC/MRFP, SFU or mixer owns actual media resources. Reuse the current voice gateway/PCM contract; add media-specific interfaces only for observed requirements. Standards candidates TS 24.147, TS 24.605, TS 23.333, [TS 26.114 Annex S](https://www.etsi.org/deliver/etsi_ts/126100_126199/126114/17.08.00_60/ts_126114v170800p.pdf) (multi-stream/selective forwarding), RFC 4353/4575. Native IMS Data Channel and browser Data Channel have different application procedures; qualify bootstrap, authorization and delivery separately.

### External service handover

A trusted capability requests a policy-approved destination/queue or human service; it does not invent arbitrary PSTN destinations or grant authority. Separate cold transfer (confirmed network handoff) and warm transfer (consult, bridge, confirm, release only owned leg). SIP REFER/NOTIFY and Replaces or provider call-control APIs are profile options, not universally supported. RFC 3515, 3891, 3725 and 7433 are candidates. Transfer acceptance is not proof of human answer or media. Persist request/idempotency and correlation before an external call; observe queued/accepted/connected/confirmed/failed/unknown as applicable. Retry same identity, reconcile ambiguous effects, bound waiting, offer authorized callback/alternative on failure. Protect human media from AI failures, and distinguish provider/media failures. Send minimal permitted context via scoped reference and authorized fetch (not raw sensitive SIP headers), require reauthentication for higher assurance actions, independently revoke AI access. Asynchronous delegation to external human concierge is optional, not contact-center implementation.

[Sprinklr VoiceConnect](https://www.sprinklr.com/help/articles/introduction-to-sprinklr-voiceconnect/sprinklr-voiceconnect-overview/6895d17ee57667741d6c6587) and [call transfer](https://www.sprinklr.com/help/articles/transfer-call/transfer-call/645a207de66f2e36b451613e) are reference capabilities; [Thread Control](https://developer.sprinklr.com/guides/developer-guides-v3/thread-control-api-v3) is messaging, not voice control. Verify externally initiated transfer, queue lifecycle, correlation, context authorization, tenant configuration and contractual access in a test tenant. No Sprinklr dependency, availability or API parity promised. Generic SIP hotline fallback can be a first integration; do not implement queues/workforce/CRM.

## 4. Carrier-grade quality and evidence

Specify failure domains and measurable SLOs separately for access/routing, media, AI, durable work and external handover. Operator agrees denominators, load, geography, time window, percentiles and recovery envelope before claiming qualification. Candidate access 99.999% and AI service 99.99% monthly are discussion values, not commitments or standard requirements. Preserve existing QR-030–034 and their proposed budgets. Measure setup/turn/handover latency, audio gap, loss/jitter/RTCP, video startup/freeze, session concurrency and resource cost, transfer success and recovery. No added p95 IMS setup regression beyond existing proposed 50ms budget. Zero unauthorized disclosures/duplicate external effects/unintended human release in qualified fault matrix; do not claim zero dropped calls during shared media/network outages.

Separate ordinary IMS routing from AI availability: SBC/IMS operator route to alternate hotline/announcement independently of failed Robotelos; fail closed for personal data/media; do not route emergency calls through AI. Independently scale stateless access, affine media, durable control and runtime pools. Redundant deployment/health/drain, bounded retries/backpressure/admission, tenant quotas, recovery and reconciliation; test AZ/region partitions, failed media workers, model/CCaaS timeout, expired grants, control store outage, duplicate events, rollback and load. A dead media anchor may require reconnect or new call; no promise of transparent RTP/DTLS state migration. Require operator security, lawful intercept/recording policy, charging, privacy, emergency/bypass and 24/7 operational runbooks appropriate to the profile; responsibilities remain with operator.

## 5. Incremental qualification plan

1. Preserve #449 delivery gates and current native audio profile. Kamailio/PyHSS Compose lab, SIPp and independent wire/media evidence; #687 is optional test endpoint spike, #688 independent parser review. No second stack required.
2. Inventory existing WebRTC/LiveKit/voice gateway and shared session APIs; use a direct Pion PoC only for missing features and compare real browser/mobile connectivity, media/turn latency and operations. Keep working LiveKit adapter. Validate numberless logged-in and restricted guest cases, denied cross-principal access, reconnect and same authorized assistant across channels.
3. Qualify actual operator web access or gateway interworking, including no personal number, scoped temporary identity cleanup and PSTN policy. Add targeted Compose override profiles if useful; no full mobile packet core requirement.
4. Generic authorized hotline handover and external CCaaS adapter spike, with independent endpoint and provider event evidence; failed/ambiguous transfer, accepted versus answered, context isolation, no lost durable work. Out-of-band operator fallback.
5. External conferencing / multimedia capability matrix: audio then video/screen/data where supported; Pion direct versus optional SFU versus operator MRF. Test real browser/phone and independent media markers, no fabricated per-track visibility; provider-specific capability gaps explicit.
6. Extend existing E2E SDK, telephony evidence catalog and release gates, not a new runner. Independent two-core/second media implementation and actual operator profile qualification remain separate from local tests. Agree performance baselines, capacity and regional failure envelope; publish honest pass/fail/blocked/unsupported profile verdicts.

## 6. Open decisions

Which operator Annex U, conference/MRF and media APIs are actually exposed? Which use cases require an individual IMS identity, pooled identity or gateway leg? Where should session control live given existing code? Which CCaaS tenant and transfer API can be exercised? Which video/data profiles and codecs are first? What SLOs, load/cost and availability boundaries will the operator accept? Do not settle these as accepted ADRs without evidence and owner review. Keep the general-purpose agent mission intact; carrier communications is a strategic deployment/product profile.
