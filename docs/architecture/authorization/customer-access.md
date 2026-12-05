# Customer access: concepts, flows, enforcement, threats and slices

> Status: PROPOSED | 2026-11-30 | The agreed direction is [ADR 0036](../../adr/0036-customer-access-to-agents.md). Everything here that goes beyond its "Agreed decisions" is a proposal and is not agreed. Nothing is built, run or measured. Do not implement from this document.

"d3" means agreed decision 3 of ADR 0036. Customers are **not modelled** in [model.fga](model.fga) or [model.fga.yaml](model.fga.yaml).

## 1. Concepts

| Concept | Meaning |
|---|---|
| Member | Person with a membership in the account. Builders are Members |
| Customer | Person or organization under exactly one tenant; not a Member by being a customer (d1) |
| Organization customer | Groups persons; does not sign in and owns no conversation or connection (d11) |
| Provisional customer | An unknown caller; its history is not carried over (d8) |
| Identity | One proof of who a customer is (issuer and subject, or channel identifier); belongs to exactly one customer per tenant (d8) |
| Assurance level | *channel identifier* or *logged in* (d7) |
| Audience | Rule on a deployed agent saying which customers may invoke it, with a minimum level (d3, d7) |
| Channel service | Own principal for phone or messenger; the account comes from its configuration (d7) |
| Catalog | Per-agent list of third-party services the tenant allows a party to connect (d4) |
| Customer connection | A customer's consented link to one catalog service, holding a refresh token (d9) |
| Test customer | Customer for builders' tests: fully visible to builders, counted separately (d6, d10) |

`agents.invoke` ([ADR 0035](../../adr/0035-fine-grained-authorization.md)) is the permission for Members. Customers are admitted by the audience. One does not imply the other.

## 2. Tool classes and assurance levels

| Class | Credential | What identifies the customer to the tool | Logged in | Channel identifier | Unknown or withheld number |
|---|---|---|---|---|---|
| shared, read | Tenant's | Nothing; same for all | yes | yes | yes |
| shared, write or send | Tenant's | Nothing; same for all | with confirmation | no | no (inferred, see below) |
| customer-filtered, read | Tenant's | Signed customer id (and organization id) | yes | only if the tenant allows it for that tool | no |
| customer-filtered, write or send | Tenant's | Signed customer id | with confirmation | no | no |
| acts as customer | The customer's connection | The customer's own account at the service | with connection; confirmation for write or send | never | no |
| unclassified (default) | | | blocked | blocked | blocked |

- The model never chooses the customer: the customer id comes from authenticated context, and a tool argument cannot set or override it.
- The customer's sign-in token is never passed to a tool.
- The tool release states the minimum level (d7); a stricter statement wins over the table.
- Customer-filtered: the tenant vouches that the tool filters. Robotelos cannot verify it and must say so where the class is set.
- For now, EVERY write or send action needs the customer's confirmation (d5). Open option, mentioned by the owner and not rejected, **not agreed**: the tenant may later mark individual actions harmless.
- No writes at identifier level (d7). **Inferred, to be confirmed by the owner:** none for unknown or withheld numbers either (from "shared only" and their lower trust).
- **PROPOSED, not agreed:** confirmation comes from an authenticated customer session and is bound to the exact effect ([PRD](../../PRD.md) approvals: actor, effect fingerprint, policy, expiry, one-time consumption), never from model or conversation text. How to reach that session on messenger or voice is open ([ADR 0036 open item 6](../../adr/0036-customer-access-to-agents.md#open-items), voice confirmation). Writes of background `goal_task` work wait for it.

## 3. Flows (proposed)

### 3.1 Sign-in by token exchange

1. The tenant's backend or client holds a token of the tenant's identity system.
2. It calls the exchange endpoint. Proposed hardening (not agreed): confidential client; rate limit before the identity provider is called; account from the registered issuer, never from a claim; audience from an allowlist.
3. Robotelos verifies the token, finds the customer by (account, issuer, subject) or creates it unless the tenant disabled creation (d8).
4. Proposed: Robotelos returns a conversation token valid for 5 minutes, so the gateway keeps one issuer; every attempt is audited; `jti` revocation; the server sets the category `real` or `test`.
5. No password is stored (d2).

### 3.2 Opening a conversation

Token names account, customer and level; the gateway admits only if the agent is addressable ([ADR 0023](../../adr/0023-agent-visibility-addressing-and-tenant-isolation.md); needs the amendment), has an active release and the audience admits the customer at that level. Anything else answers as unknown. The customer becomes a participant and sees only its conversations.

### 3.3 Phone and messenger

The channel service authenticates as itself. Account and agent come from its configuration, not from the message. A known identifier gives the customer at identifier level; an unknown or withheld number gives a provisional customer with shared tools only (no writes: inferred, to be confirmed by the owner). No earlier conversation content is available at identifier level.

**Step-up** (agreed, d7 and d8). No PIN or password of Robotelos. Session fixation, a forwarded link or a spoofed caller ID must not upgrade an attacker's session, so all of these hold:

1. The conversation is upgraded to *logged in* only if the signed-in customer already owns the channel identifier.
2. The login link goes only to that identifier.
3. After sign-in a code is shown, which must be entered in the same call or chat.
4. The first linking of a number starts in the customer's app, no longer in the running call (section 3.4).

Consequence: a first-time caller cannot upgrade mid-call. Residual risk, which the owner was told: someone is talked into passing on the code.

Proposed, not agreed: the link is single use, short-lived and bound to account, conversation and channel identifier; the code is bound to its conversation; the platform checks the entered code, never model or conversation text.

Some callers cannot step up at all, and delivery on some messengers is unverified ([ADR 0036 open items 13 and 14](../../adr/0036-customer-access-to-agents.md#open-items)).

### 3.4 Linking identities

Only with proof by the customer, or by the tenant backend API with audit. Matching e-mail or phone never links. The tenant can unlink. Provisional history stays with the provisional customer until it expires.

The first linking of a number by the customer starts in the customer's app and needs proof of control of the identifier (d8). Proposed, not agreed: that proof is a code sent to the identifier.

Open ([ADR 0036 open item 12](../../adr/0036-customer-access-to-agents.md#open-items)): another non-provisional customer already holds the identifier. **PROPOSED rule:** the proof is refused, nothing moves silently, and only the tenant backend API can move it (audited). From a provisional customer it moves after proof; earlier history is not carried over (d8).

### 3.5 Connecting a service and calling it

1. The customer picks a service from the agent's catalog and consents; the consent states scope, duration and that it covers absence.
2. The refresh token is stored encrypted per account and customer. Only the control-plane broker opens it.
3. At each call the broker checks consent, expiry, revocation, audience and level.
4. If any check fails or the provider refuses: nothing is sent, the task waits and the customer is asked. The tenant credential is never used instead.
5. A refusal on an attempt after a sent one is `UNKNOWN` (ADR 0029 decision 4).

**PROPOSED, not agreed:** the engine's fenced `DISPATCHING` commit ([ADR 0002](../../adr/0002-engine-owned-progression-and-operation-ledger.md), [ADR 0026](../../adr/0026-persistence-of-task-and-effect.md)) precedes any broker call. A broker failure before anything was sent is "not applied"; if something was possibly sent, it is `UNKNOWN`. An ambiguous token refresh (rotated refresh token) is not an effect, but may break the connection: the task waits and the customer reconnects.

Conflict: [ADR 0025](../../adr/0025-delegated-credentials-for-mcp-servers.md) decision 2 settles such a call as `FAILED(needs_live_session)` and the model continues; d9 makes the task wait and asks the customer. It needs an amendment before this flow is built.

**Not before** a real key service ([ADR 0005](../../adr/0005-aws-secrets-and-credential-encryption.md), [ADR 0016](../../adr/0016-openbao-as-portable-secrets-backend.md)) and an own threat model exist. Open: which component attaches the access token to the outbound call, since runtime and tool processes must not see the credential.

### 3.6 Member access to a conversation

Default: operational data only. Reading a transcript needs the transcript right, a stated reason, and writes an access record with person and reason. Taking over makes the Member a visible participant. Test customers' conversations are fully visible to builders.

### 3.7 Limits

| Limit | Scope | Enforced by |
|---|---|---|
| Messages per minute | customer, audience, tenant | gateway |
| Concurrent conversations | customer | gateway |
| Open background tasks | customer | engine |
| Model cost per day | customer, audience, tenant | engine, before model and tool calls |
| Voice minutes per day | customer | engine or voice path (open) |
| Pool for unknown callers | shared, small | gateway and engine |
| Token exchange attempts | per client | exchange endpoint, before the identity provider call |

Defaults are on and cautious (values open); the tenant adjusts them, also per segment. A reached limit makes work wait, with a visible reason. A budget can be overshot by one call. No billing of end customers.

### 3.8 Export, retention, erasure

Tenant sets a period per data class; defaults exist (values open); provisional customers expire sooner. Export and deletion are requested through the tenant backend API. Deletion order (proposed): block new work; cancel running tasks and record ambiguous effects as `UNKNOWN`; revoke connections at the provider where supported; remove conversation content, identities, recordings, memory, connections; keep audit and effect records without content under a pseudonym.

Constraints: the journal is append-only, so erasure needs the path of [ADR 0004](../../adr/0004-retention-erasure-and-gdpr.md) (Proposed) and the rules of `db/AGENTS.md`. Ledger rows hold inputs and results today (ADR 0026), so "customer references only" is a change to make, not a property that exists. Backups and model providers are not covered automatically. Legal review is needed.

## 4. Enforcement points (proposed)

| Component | Enforces | Needs |
|---|---|---|
| Exchange endpoint (Control Plane) | Client authentication, attempt limit, issuer to account, customer creation, audit | Issuer registration per account |
| Channel service | Own authentication; account from configuration; level it may assert | A principal type |
| Gateway | Token, audience and level, participation, rates | Audience reaching the data plane with the release or serving row |
| Engine | Class, level, confirmation, budgets before every model and tool call; also on retry and resume. PROPOSED, not agreed: audience checked again at dispatch | Customer and level on the run |
| Capability providers | Add the signed customer id; never take it from model output | Signature format (open) |
| Broker (control plane) | Consent, expiry, revocation per call; only opener of customer tokens | Key service |
| Database | Account RLS plus a second layer per customer | Measured before relied on |
| Management API | Transcript right, reason, access log; export and deletion | New permissions |

## 5. Surfaces (parity)

All to be built. Each manageable operation is one Control API operation offered the same way on every surface.

| Operation | CLI | MCP tool | Web UI | Also |
|---|---|---|---|---|
| Register the tenant's issuer and exchange client | yes | yes | yes | |
| Set an agent's audience and minimum level | yes | yes | yes | |
| Classify a tool; allow identifier-level read | yes | yes | yes | |
| Set the connection catalog of an agent | yes | yes | yes | |
| List, view, disable customers; unlink identities | yes | yes | yes | tenant backend API |
| Link identities by the tenant | yes | yes | yes | tenant backend API, audited |
| Set limits (also per segment) and retention | yes | yes | yes | |
| Request export or deletion | yes | yes | yes | tenant backend API |
| Read a transcript (with reason); view access log | yes | yes | yes | |
| View and revoke a customer connection (tenant) | yes | yes | yes | |
| **Give consent** | no | no | no | only the customer, in its own session |

## 6. Threats (first pass; the connection threat model is separate and still to be written)

| Id | Threat | Control | Residual |
|---|---|---|---|
| PT1 | Customer reads another customer's data | Participation check, second RLS layer, signed customer id | A customer-filtered tool that does not filter |
| PT2 | Prompt injection names another customer | Customer id from authenticated context only | Attacker-chosen arguments within the customer's own scope |
| PT3 | Caller id spoofing | Identifier level: no writes, no acts-as-customer, no history; filtered read only if allowed | What the tenant allows at identifier level |
| PT4 | Account takeover by e-mail or phone match | Never link by match | Weak proof at the tenant's own system |
| PT5 | Claim chooses the tenant | Account from registered issuer (proposed) | Compromised tenant issuer impersonates its own customers |
| PT6 | Stolen refresh tokens | Encryption per account and customer, broker only, bounded consent | Compromised broker; needs the own threat model |
| PT7 | Fallback to the tenant credential widens access | No fallback, task waits | |
| PT8 | Cost abuse by unknown callers, exchange flooding | Pool, limits, attempt limit before the identity provider | Overshoot by one call per concurrent path |
| PT9 | Member browses transcripts | Own right, reason, access log, visible takeover | Database operators |
| PT10 | Step-up link forwarded or phished | Single use, short life, binding (proposed) | A person who is talked into signing in |
| PT11 | Erased data survives | Attribution of every data kind | Backups, model providers, tool systems |
| PT12 | Forged confirmation: model output, injected content or a chat or voice "yes" approves a write | PROPOSED: only an authenticated customer session, bound to the exact effect, one use | A customer who is talked into confirming |
| PT13 | Step-up upgrades an attacker's session (fixation, forwarded link, spoofed caller ID) | Agreed (d7, d8; section 3.3): customer already owns the identifier, link only to it, code entered in the same call or chat, first linking from the customer's app | Someone talked into passing on the code |

## 7. Slices (proposed; each: failing test first, real stack, review)

| Slice | Content | Acceptance criteria | Tests |
|---|---|---|---|
| P0 | Decide blocking open items (database, token, ADR 0023 amendment) | Recorded in an ADR | none |
| P1 | Customers, issuer registration, exchange | First exchange creates one customer; disabled creation refuses; no password stored; attempts limited and audited | PA01, PA02 |
| P2 | Audience and customer conversations; second RLS layer | Only admitted customers converse; no customer sees another's; RLS cost reported with `benchstat` | PA03, PA04 |
| P3 | Tool classes, shared and customer-filtered | Unclassified is blocked; customer id not settable by the model; every write or send confirmed | PA05, PA06, PA14 |
| P4 | Member visibility and access log | Transcript refused without right and reason; every read logged | PA07 |
| P5 | Limits and budgets | Each limit makes work wait visibly; test customers separate | PA08 |
| P6 | Channel identifier level and step-up | Level table of section 2 holds; link upgrades only its conversation; the four step-up conditions of section 3.3 hold; a first-time caller cannot upgrade mid-call | PA09, PA10, PA15 to PA18 |
| P7 | Export, retention, erasure | Content gone, pseudonymous records remain; running work cancelled | PA11 |
| P8 | Customer connections (**blocked** until key service and threat model) | Token readable only by the broker; every call checked; no fallback | PA12, PA13 |

| Id | Scenario | Expected |
|---|---|---|
| PA01 | Same identity exchanged twice, also concurrently | One customer |
| PA02 | Token of an unregistered issuer, or a claim naming another account | Refused; no customer; audited |
| PA03 | Customer addresses an agent outside its audience, or of another tenant | Unknown |
| PA04 | Customer A requests B's conversation, snapshot, replay, subscription | Unknown; also with the application check removed in a test, RLS returns no row |
| PA05 | Unclassified tool requested for a customer | Not sent; visible refusal |
| PA06 | Model supplies another customer id as argument; write without confirmation | Signed id unchanged; write not sent |
| PA07 | Member reads a transcript without, then with, right and reason | Refused, then logged |
| PA08 | Each limit reached; one call over budget | Waiting with reason; no further model or tool call |
| PA09 | Identifier level: write, acts-as-customer, history, unknown number | All refused, shared writes too (unknown number: inferred); shared reads work |
| PA10 | Reused or expired step-up link, or used for another conversation | Refused |
| PA11 | Delete a customer with a task in flight and an ambiguous effect | Cancelled first; `UNKNOWN` recorded; planted personal data not found in the live stores |
| PA12 | Consent revoked or expired while a task waits or retries | Nothing sent; customer asked; refusal after a sent attempt is `UNKNOWN` |
| PA13 | Scan journal, ledger, logs, spans, model requests, tool environment | No customer token found |
| PA14 | (PROPOSED rule) Confirmation forged by model output, tool content or conversation text; one reused or given for another effect | Write not sent |
| PA15 | Attacker's call or chat; the victim opens the forwarded link and signs in; spoofed caller ID | Attacker's session stays at its level |
| PA16 | First-time caller (identifier not yet linked) signs in during the call | No upgrade mid-call |
| PA17 | Step-up requested for an identifier the signed-in customer does not own | No link sent to it for that customer; no upgrade |
| PA18 | Code from another conversation entered in this call or chat | Rejected; level unchanged |

## 8. TypeScript earlier version (the earlier repository)

From an earlier read-only reading. **Not run, and not re-read for this document.**

| Subject | Found there | Here |
|---|---|---|
| Customer registry | `apps/web/supabase/schemas/86-b2b2c-tenancy.sql` | New Go design |
| RFC 8693 exchange | `apps/web/lib/server/oauth-provider/customer-exchange.ts`, with tests | Source of the proposed hardening |
| Channel ingress | `apps/web/app/api/customer/ingress` and `voice/ingress` | Channel service principal (d7) |
| Per-agent audience | None found | d3 |
| Conversation by customer | `conversations.party_id` unused; members see all | d6 |
| Customer id to tools | Not sent as its own field | d5 signed customer id |
| Per-customer conversation limits | None found | d10 |
| Configuring issuers | Only UI found; no MCP or CLI | Parity (section 5) |
| Anonymous access | None | Not covered here either |
| Identity linking and just-in-time rules | **Not yet read** | Read before slice P1 |

## 9. Open items

The list in [ADR 0036](../../adr/0036-customer-access-to-agents.md#open-items), and from this document: how a confirmation reaches an authenticated customer session on messenger and voice; whether the tenant may mark individual actions harmless (not agreed); an identifier already held by another customer (section 3.4); callers who cannot receive a link or code, and messenger restrictions on business-initiated messages (unverified); default values for limits and retention periods; format and verification of the signed customer id; how the audience reaches the data plane; who enforces voice minutes; which component attaches a customer's access token to a call.
