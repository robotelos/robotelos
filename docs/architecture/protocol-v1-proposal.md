# Robotelos Conversation Protocol v1: final proposal

> **Terminology update (2026-12-07):** This proposal was written when the
> working name was MCoP. The official protocol name is RoboCoP. References in
> this living design document have been updated; the wire contract is
> unchanged.

> Status: TARGET | 2026-11-25 | The specification the `protocol` module is built from (`protocol/wire.go` cites it); `protocol-slices.md` says which parts are built. The decisions marked [D] (section 19) have no recorded confirmation. Open question: whether this file or `site/content/docs/specification/` prevails; until the owner decides, this file does.

Official name: **RoboCoP** (Robotelos Conversation Protocol; not "MCP", which is the Model Context Protocol).
Status: **proposal for decision**, 2026-11-12. It consolidates earlier review documents (a protocol proposal and overview, longevity principles, research on the domain model, the protocol landscape and a spike on AHP, AG-UI and A2UI, and a sketch of a multi-client conformance suite; none of them is published). **Where they differ from this
document, this document prevails.** Decisions marked **[D]** are my recommendations and need the owner's confirmation (section 19).

Labels: **[I]** my proposal, **[V]** taken from a source named in the review documents, **[U]** not checked. Nothing here was built or
validated against a schema; the JSON examples are illustrations.

## 1. Purpose, scope and non-goals

**Purpose.** The client/server protocol of the Robotelos conversation: several clients, gateways and agents take part in one conversation
and the work done in it, see the same committed facts in the same order, and issue typed commands that are safe to retry.

**v1 scope.** One user with one agent; several users who each may have a personal agent or assistant; participants who belong to
different accounts or are external parties reached through channels (WhatsApp, Teams, telephony, e-mail). In v1 the channels and calls
are **designed** (section 11) and the core is built for the first two.

**Non-goals of v1.** Federation between deployments, signed events, end-to-end encryption, per-participant hiding of events inside one
conversation, redaction, generated UI, threads and edits, delivery receipts, media transport. Each has a reserved extension point
(section 17).

## 2. Design principles

1. A **small frozen core**; everything else is a versioned profile or an extension.
2. **Fact and position are separate**: an event is an immutable fact; its place in a view is the delivery frame.
3. The **server is the authority**: it assigns order, identifiers and the author; client input is untrusted.
4. **State and timeline are separate** (state events and timeline events), after Matrix.
5. **Replay executes nothing; a disconnect cancels nothing.**
6. **Capabilities are hints, never authority**; no silent downgrades.
7. **Adapters project** committed facts into A2A, AG-UI, A2UI and AHP; the core is not shaped like any of them.
8. **Say what is out of scope** and reserve the extension point instead.

## 3. Architecture

```mermaid
flowchart LR
  subgraph Clients
    W[Web or mobile client]
    GW[Gateways: WhatsApp, Teams, telephony]
    AD[Adapters: AG-UI, A2A, A2UI, AHP]
  end
  subgraph Protocol server
    IN[Ingress: authenticate, negotiate]
    CMD[Command handler: authorize, validate, idempotency]
    TL[Timeline: journal, views, cursors]
  end
  subgraph Domain services
    CV[Conversation service]
    IX[Interaction service]
    EN[Engine and Broker]
  end
  W --> IN
  GW --> IN
  AD --> IN
  IN --> CMD
  CMD --> CV
  CMD --> IX
  CMD --> EN
  CV --> TL
  IX --> TL
  EN --> TL
  TL -->|frames| W
  TL -->|frames| GW
  TL -->|frames| AD
```

Clients send **commands** and receive **frames**. The domain services own their state and write facts into the timeline in the same
transaction as their state change. The protocol server owns only the conversation side: participants, the journal and views, command
receipts and the presentation of obligations. `Execution`, `Operation` and `Grant` belong to the Engine, Broker and Authorization
services (review C section 3) and are only referenced.

## 4. Domain model

### 4.1 Aggregates, entities, value objects, services

| Kind | Name | Meaning | Key invariants |
|---|---|---|---|
| **Aggregate** | `Conversation` | root: identity, **home account**, kind (`direct`, `group`), `conversation_version`; contains `Participant` and `Bridge` | exactly one home account; an agent has an owner; unique participants |
| Entity | `Participant` | member, agent, party or system with role, owner, display, verification | the identifier is stable and opaque |
| **Aggregate** | `Journal` | the append-only log of a conversation, with its views | positions assigned only by `timeline.Append` |
| Entity | `Event` | immutable fact, timeline or state | never changed; identity and position fixed |
| Entity | `View` | `projection_id`, `epoch`, next sequence | contiguous sequence; one view per conversation in v1 |
| **Aggregate** | `Obligation` | the presentation of an Interaction: what a person must answer | one canonical answer; version increases; responder, digest and expiry checks |
| **Aggregate** | `CommandReceipt` | key `(sender, conversation, command_id)` | same id and payload returns the same receipt; different payload is a conflict; persisted before success |
| Aggregate (reserved) | `Session` | a call or media session | participants present; start and end |
| Reference | `ExecutionRef` | visible status of an Execution, written by the Engine | never edited here |
| Transient | `Connection`, `Subscription` | authenticated connection, capabilities, the subscription with its cursor | not persisted as domain state |
| Domain service | `Timeline.Append` | the single appender | one transaction with the state change |
| Domain service | `AuthorizationPolicy` | who may send, answer, cancel, invite | evaluated on every command, snapshot and replay |
| Domain service | `IngressRegistry` | which gateway may act for which identities | a gateway acts only inside its namespace |

### 4.2 Value objects

`EventId`, `ConversationId`, `ParticipantId`, `CommandId`, `ObligationId`, `EventType` (namespaced), `StateKey`, `Cursor`, `Frame`,
`Snapshot`, `Part`, `Relation`, `Digest`, `ApprovalTarget`, `Answer`, `Disposition`, `ProtocolError`, `Verification`, `Role`,
`ObligationKind`, `ObligationStatus`, `ExecutionStatus`, `OutcomeStatus`, `Bridge`, `ProtocolVersion`, `ConversationVersion`, `Limits`,
`Capabilities`.

### 4.3 Participants

- **Kinds [D]:** `member` (a principal of the home account), `agent` (with an **owner**: a member or party it serves, or the account),
  `party` (an external human or organization: a guest from another account or a person reached through a channel; Robotelos's existing
  *Party* concept), `system`.
- **Roles:** `owner`, `member`, `guest`, `observer`.
- **Verification [D]:** `unverified`, `channel-verified`, `authenticated`. A phone number heard on a call or a WhatsApp id is evidence
  of a channel identity, not of authority.
- **Privacy of external identifiers [D]:** the external identifier (phone number, WhatsApp id, Teams user id, e-mail address) lives in the
  account's **party directory** (the domain) and **never in a conversation event**; the participant state exposes only the channel kind and
  the verification level. Participants see a display name.
- **Party identifiers are scoped to the home account [D]**, so the same person is the same party across that account's conversations.
- **Personal agents:** an agent's owner is its user. Privacy between participants is by **separate conversations**: a user's private help
  is a direct conversation with their agent; a shared conversation is visible to all its participants.

## 5. Identifiers and limits

| Id | Form | Assigned by | Notes |
|---|---|---|---|
| `event_id` | `evt_` + ULID | server | opaque, unique; the rule is pinned by the conversation version |
| `conversation_id` | `conv_` + ULID | server | |
| participant id (`sender`) | `par_` + ULID | server | opaque; encodes neither account nor location; the same form for members, agents, parties and system |
| `obligation_id` | `obl_` + ULID | server | |
| `receipt_id` | `rcp_` + ULID | server | |
| `projection_id` | `view_` + ULID | server | derived by the server, never chosen by a client |
| `command_id` | any string up to 255 bytes | client or gateway | unique per `(sender, conversation)`; a gateway uses `<gateway>:<external_message_id>` |

**Limits [D]:** an event at most 64 KiB; identifiers at most 255 bytes; at most 32 parts and 32 mentions per message; at most 8 relations
per event; snapshot timeline pages of 50 events by default; the retention window for cursors is configurable per deployment.
All timestamps are RFC 3339 UTC with millisecond precision. Digests use RFC 8785 canonical JSON and SHA-256.

## 6. Event model

### 6.1 The event

```json
{
  "event_id": "evt_01JC8Z4M3Q",
  "conversation_id": "conv_01JB7XK2V1",
  "type": "robotelos.message",
  "sender": "par_01JA5H9T0D",
  "created_at": "2026-11-12T09:30:00.123Z",
  "content": {
    "parts": [{"text": "Book the 19:00 table please.", "mediaType": "text/markdown"}],
    "mentions": ["par_01JA9ZXQ7B"]
  },
  "relations": [{"event_id": "evt_01JC8Y2N9A", "rel_type": "robotelos.reply"}],
  "unsigned": {"command_id": "cmd-123"}
}
```

- **Required:** `event_id`, `conversation_id`, `type`, `sender`, `created_at`, `content`. A state event also has `state_key`.
- **`sender`** is set by the server from the authenticated principal, from a **gateway acting for an identity it verified**, or from the
  execution identity; **never** from a command or from `content` (INV-17). All facts about the sender (kind, display, owner, agent
  version) are participant state.
- **`type`** is namespaced. First-party types start with `robotelos.`; extensions use another namespace; a breaking change creates a new
  type name.
- **`content`** is the type's payload. Message content uses the **A2A part model**: a `Part` has exactly one of `text`, `data` (any
  JSON), `url` or `raw` (bytes, base64), plus `mediaType`.
- **`relations`** (optional array, at most 8): references to **earlier events of the same conversation**, `{event_id, rel_type}`. The graph is
  acyclic by construction. First-party types in v1: `robotelos.reply`, `robotelos.cause`; reserved: `robotelos.thread`, `robotelos.edit`,
  `robotelos.annotation`, `robotelos.reference`, `robotelos.child_of`. `robotelos.annotation` becomes first-party with
  `robotelos.heard` (built in the memory and PostgreSQL stores, A1a; [ADR 0038](../adr/0038-voice-heard-state-and-turn-detection.md)).
- **`unsigned`** holds per-reader additions that are never part of identity: the sender's own `command_id` echo.
- **`via`** is kept in the stored event only, never sent to a client: the path by which the sender's connection came, `direct` or
  `gateway:<credential id>`, set by the server's authentication. Absent means unknown, never direct. An event of an agent has none.
  ([design](design-gateway-end-user-identity.md) section 3; built.)

### 6.2 Timeline events and state events

- **Timeline events** happen once (messages, outcomes).
- **State events** carry a `state_key`; the latest event for `(type, state_key)` is the current state and every earlier version stays in the
  log. A snapshot is the current state plus a bounded page of timeline. One reducer serves every client: a map from `(type, state_key)`
  to the latest content plus the ordered timeline.

### 6.3 The v1 types

| Type | Class | `state_key` | Content |
|---|---|---|---|
| `robotelos.conversation` | state | `""` | `kind`, `conversation_version`, `title?`, `home_account` (opaque reference), `bridges?` (`[{gateway, external_conversation_id, kind}]`) |
| `robotelos.participant` | state | participant id | `kind`, `role`, `membership` (`invite`, `join`, `leave`), `display?`, `owner?` (participant id, for agents), `agent?` (`{agent_id, version}`), `channel?` (kind only), `verification`, `owner_via?` (agents, stored only and never sent: the `via` of the owner who added the agent) |
| `robotelos.message` | timeline | | `parts`, `mentions?`, `agent?` (set by the server for agent-authored messages: `{agent_id, version}`), `asks_approval?` (`true` on an agent message that asks for an approval; a flag only, no approval id; set by the writer of the agent message, never by `submit_message`; [ADR 0038](../adr/0038-voice-heard-state-and-turn-detection.md) M14, built), `asks_confirmation?` (keys of the guessed values an agent message asks the person to confirm, one per guess, a digest that shows no value; set by the writer of the agent message only when the message asks for them, never by `submit_message`; issue #522, built) |
| `robotelos.obligation` | state | obligation id | `kind` (`approval`, `input`, `decision`), `version`, `status` (`open`, `answered`, `expired`, `cancelled`, `superseded`), `raised_by` (participant id), `responders` (participant ids), `prompt` (parts), `target?` (`{operation_ref, effective_digest, summary}`), `response_schema?` (JSON Schema 2020-12), `required_assurance?`, `expires_at?`, `answer?` (`{kind, value?, edited_arguments?, source}`), `question_event_id?` (a choice: the agent message that asks it; built, [ADR 0038](../adr/0038-voice-heard-state-and-turn-detection.md); an approval has none) |
| `robotelos.heard` | timeline | | Built in the memory and PostgreSQL stores (A1a; [ADR 0038](../adr/0038-voice-heard-state-and-turn-detection.md)): `interrupted`, `played_ms`, `total_ms`, `heard_text`, `method` (`estimate`; `aligned` reserved), `spoke_before_end?` (`yes`, `no`, `unknown`: whether the listener spoke before the playout ended; M14, built; any other value is refused; which marker counts: see `robotelos.mark_heard` below). Related to the agent message by `robotelos.annotation`; the sender is the listener |
| `robotelos.execution` | state | execution id | `status` (`admitted`, `running`, `waiting`, `cancelling`, `succeeded`, `failed`, `cancelled`, `cancel_incomplete`), `wait_reason?`, `summary?`. *Note (2026-12-29, [ADR 0065](../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) and [ADR 0064](../adr/0064-every-client-sees-the-persons-goals.md)): internal ids do not reach clients; a goal is shown under an opaque handle.* |
| `robotelos.goal` | state | goal handle (`gl_…`) | Built ([ADR 0064](../adr/0064-every-client-sees-the-persons-goals.md), robotelos/robotelos#594 slice 1a): `revision`, `kind` (`work`, `standing`), `state`, `reason?`, `name`, `done?`, `left?`, `uncertain?`, `questions?` (handles), `next?`, `until?`, `round?`. `state` `GONE`: no longer listed, take it away. Only in a direct conversation whose one person is the goal's owner; for showing, nothing is steered through it |
| `robotelos.outcome` | timeline | | `status` (`succeeded`, `failed`, `unknown`), `execution_id?`, `operation_ref?`, `parts` (summary), `evidence_ref?`; related by `robotelos.cause` to the operation or obligation |

The answering principal of an obligation is the **sender** of the state event that records the answer. **Truth rule:** a success shown to a
user references a committed `robotelos.outcome`; `unknown` is shown as uncertain and never as success (INV-07).

Reserved types: `robotelos.session`, `robotelos.attribution`, `robotelos.surface`, `robotelos.work`, `robotelos.attention`, `robotelos.notice`,
`robotelos.redaction`, `robotelos.receipt`.

## 7. Delivery: views, frames, snapshot and cursor

- A **view** is a server-derived, authorized slice of the journal with its own contiguous sequence. **v1 has exactly one view per
  conversation: every participant sees every event.** Robotelos-internal content (reasoning, tool inputs, internal notes) never enters a
  conversation (INV-09).
  *Note (2026-12-29):* [ADR 0064](../adr/0064-every-client-sees-the-persons-goals.md) and [ADR 0065](../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decide that goal state events go only into the owner's own conversations, so in a call or a group not every participant sees every event of a goal. Joined members of a team conversation still see progress lines, work items and approvals of that conversation's work ([ADR 0050](../adr/0050-who-may-give-an-agent-a-task.md) decision 6, team agents only). Steering stays with the owner.
- The **cursor** is `{projection_id, epoch, sequence}`, issued by the server; `epoch` is constant in v1 and rotates when audience,
  visibility or schema change (reserved with views).
- A **frame** places something at a position:

```json
{"type": "frame", "cursor": {"projection_id": "view_01J7", "epoch": "e1", "sequence": 41}, "event": { }}
```

- A **snapshot frame**:

```json
{
  "type": "snapshot",
  "cursor": {"projection_id": "view_01J7", "epoch": "e1", "sequence": 40},
  "conversation_version": 1,
  "state": [ ],
  "timeline": {"events": [ ], "older_token": "tok_01JC"}
}
```

  `state` holds the current state events; `timeline` a bounded page, newest last, with a token for older pages. A snapshot is never an
  unmarked truncated history.
- **Ephemeral frames** (`{"type": "ephemeral", "kind": "typing" | "token_delta" | "presence", ...}`) have no cursor, are never replayed and
  never establish a business fact (INV-12). The committed message repairs any chunk a client missed.
- **Control answers:** `{"type": "resnapshot_required", "reason": "cursor_expired" | "epoch_changed"}` and `{"type": "error", "error": {...}}`.
- **Visibility [reserved]:** the journal keeps the full event with its audience policy; per-view delivery replaces a sender the view may not
  know with a view-local reference and removes relations to invisible targets (INV-18, INV-20). Not built in v1.

## 8. Command model

### 8.1 The command

```json
{
  "command_id": "cmd-456",
  "type": "robotelos.answer_obligation",
  "conversation_id": "conv_01JB7XK2V1",
  "target": {"obligation_id": "obl_01JC9", "expected_version": 1},
  "content": {
    "answer": {"kind": "approve"},
    "request_digest": "sha256:9f2b..."
  }
}
```

- `command_id` is chosen by the client or gateway, opaque, unique per `(sender, conversation)`. The same id with the same **canonical payload**
  returns the original receipt; the same id with a different payload is a conflict; **the receipt is persisted before success is returned**
  (INV-05).
- The sender is **not** part of a command: it is the authenticated principal, or the party a gateway acts for. A command that carries one
  has it ignored or rejected (INV-17).
- `target` names the versioned thing the command acts on; `expected_version` gives optimistic concurrency.

### 8.2 Command catalog (v1)

| Command | Target | Content | Server checks |
|---|---|---|---|
| `robotelos.create_conversation` | account | `kind`, `title?`, `participants` (initial: ids or an agent reference) | the principal is a member of the home account; a `direct` conversation has one user and one agent |
| `robotelos.update_participant` | participant | `membership` (`invite`, `join`, `leave`), `role?`, `agent_id?` (an owner adds an agent), `display?` (a label for an invitee) | roles allow it; anyone may leave; an agent must have an owner |
| `robotelos.submit_message` | conversation | `parts`, `mentions?`, `relations?` | the sender may speak (role not `observer`); each mention is a participant; each relation target exists in this conversation |
| `robotelos.answer_obligation` | obligation, version | `answer` (`approve`, `reject`, `request_revision`, `provide_input`), `request_digest` (for approvals), `edited_arguments?`, `value?` | see section 10 |
| `robotelos.request_cancellation` | execution | `reason?` | the sender is the owner of the agent or of the conversation; the owner of the work decides the consequence. *Note (2026-12-29, [ADR 0064](../adr/0064-every-client-sees-the-persons-goals.md)): dropped. Words steer goals, and a stop is applied only after the person's yes. Not built.* |

Built in the memory and PostgreSQL stores (A1a; [ADR 0038](../adr/0038-voice-heard-state-and-turn-detection.md)): `robotelos.mark_heard`, target `{event_id}`, content `{played_ms, total_ms, heard_text, method, interrupted}`. Checks: the sender is a joined member; the target is an agent message of this conversation; `played_ms <= total_ms`; `total_ms` under a cap derived from the text length; `heard_text` is a word-boundary prefix of the message text. The connection kind `voice` is not checked (INV-22). A repeat with the same `command_id` is idempotent. Which of several markers of one (message, sender) counts depends on the reader: the latest for the model note and for "interrupted" (ADR 0038 M4, M11); any with `played_ms > 0` committed before the answer for the bind rule (INV-23); the first committed before the answer, judged whole, for `spoke_before_end` (M14). Also checked: the sender is a member (not an agent; observers may mark), the method is `estimate`, `played_ms >= 0`, the cap is 500 ms per rune of the whitespace-normalised text plus 2000 ms. `submit_message` refuses the relation `robotelos.annotation`. Since ADR 0038 M14 (issue #522, built) the content may carry `spoke_before_end` (`yes`, `no` or `unknown`; any other value is refused; a marker without it stays valid; the gateway says `no` only when the audio it received covered the whole window and was silent). The server advertises the feature `heard_spoke_before_end`; a client sends the field only on a connection whose server advertised it. Known cost: the memory store scans every event of the conversation, and PostgreSQL has no index on `event_type` for timeline events, so the markers reader (`HeardMarkers`) reads the conversation timeline.

Client (A2, built): `client.Project` joins the reading participant's own latest `robotelos.heard` marker (later in timeline order; matched by the `robotelos.annotation` relation) to its message as `interrupted`, `playedMs`, `totalMs`, `heardText` (zero values: no record). `Client.MarkHeard` and `Conversation.MarkHeard` send `robotelos.mark_heard` with the method fixed to `estimate`; they do not follow a successor conversation. Limits: `Subscription.Message` and `Conversation.Next` never apply markers (a later marker does not update a message already returned; `Projection()` is the source of truth), and only messages in the loaded timeline window show their state.

Reserved commands: `robotelos.surface_action`, `robotelos.redact`, `robotelos.set_focus`.

Every command is handled the same way: authenticate, authorize, validate, look up the receipt, decide in the domain, commit **one
transaction** (state change, journal append, receipt), publish frames, answer with the receipt.

### 8.3 Receipt, dispositions and errors

```json
{
  "receipt_id": "rcp_01JCA",
  "conversation_id": "conv_01JB7XK2V1",
  "command_id": "cmd-456",
  "disposition": "ACCEPTED",
  "events": ["evt_01JC9A"],
  "frames": [{"projection_id": "view_01J7", "sequence": 42}],
  "error": null
}
```

- **Dispositions:** `ACCEPTED` (committed; effects may still be pending), `REJECTED` (with a stable code), `CONFLICT` (same id, different
  payload), `STALE` (version, digest or focus no longer matches; nothing changed).
- `frames` name the positions that will carry the echo; the echo event has `unsigned.command_id`, so a client replaces its pending item.
- A lost response is recoverable with `get_receipt(command_id, canonical_payload)` or by retrying the same pair.

| Code | Class | Meaning | `retryable` |
|---|---|---|---|
| `not_authenticated` | auth | the connection is not authenticated | no |
| `not_authorized` | auth | the sender may not do this | no |
| `not_participant` | auth | the sender or a mention is not a participant | no |
| `assurance_required` | auth | stronger assurance needed; carries `required_level` and `methods` | after step-up |
| `invalid_command` | request | malformed, unknown field in a closed type, bad reference | no |
| `payload_too_large` | request | over a limit | no |
| `unsupported_version` | negotiation | protocol or conversation version not supported | no |
| `capability_unsupported` | negotiation | a required capability or extension is missing | no |
| `command_conflict` | state | same `command_id`, different payload | no |
| `stale_target` | state | `expected_version`, digest or focus mismatch | after re-reading |
| `expired` | state | the obligation or request has expired | no |
| `unknown_conversation`, `unknown_target` | state | not found or not visible | no |
| `cursor_expired`, `epoch_changed` | delivery | a resnapshot is required | after resnapshot |
| `rate_limited` | server | too many requests; may carry `retry_after_ms` (wait at least this long) | yes |
| `internal` | server | unexpected failure | yes |

## 9. Connection operations and capabilities

Connection operations create no events: `initialize`, `update_capabilities`, `subscribe`, `read_after`, `get_receipt`, `unsubscribe`.
Reserved: `authenticate`.

### 9.1 `initialize`

The client reports its versions and **capabilities**; the server answers with its own and the agreed result.

```json
{
  "protocol_versions": ["1"],
  "conversation_versions": [1],
  "client": {"name": "robotelos-web", "version": "1.4.2", "kind": "web"},
  "capabilities": {
    "content": {
      "media_types": ["text/plain", "text/markdown", "image/png"],
      "markdown": {"dialect": "commonmark", "extensions": ["tables"]},
      "max_event_bytes": 65536
    },
    "ui": {
      "surfaces": [{"format": "a2ui", "versions": ["1.0"], "catalogs": ["https://a2ui.org/specification/v1_0/catalogs/basic/catalog.json"], "inline_catalogs": false}],
      "forms": {"schema": "json-schema-2020-12"}
    },
    "interaction": {"obligations": ["approval", "input", "decision"], "presentation": ["buttons", "text_reply"]},
    "authentication": {"state": "anonymous", "methods": ["oidc_redirect", "passkey", "otp_sms"], "step_up": true},
    "delivery": {"ephemeral": true, "snapshot_paging": true},
    "locale": {"languages": ["de-DE", "en"], "timezone": "Europe/Berlin"},
    "extensions": {}
  }
}
```

```json
{
  "protocol_version": "1",
  "conversation_versions": [1],
  "server": {"name": "robotelos", "version": "0.1.0"},
  "capabilities": {
    "surface_formats": ["a2ui/1.0"],
    "obligation_kinds": ["approval", "input", "decision"],
    "authentication": {"methods": ["oidc_redirect", "passkey", "otp_sms"], "step_up_levels": ["aal1", "aal2"]},
    "limits": {"max_event_bytes": 65536, "max_relations": 8},
    "features": ["ephemeral_frames", "heard_spoke_before_end", "snapshot_paging"]
  },
  "agreed": {"surface_format": "a2ui/1.0", "markdown": true},
  "downgrades": []
}
```

- `client.kind`: `web`, `mobile`, `voice`, `gateway`, `agent`, `adapter`. A gateway reports the limits of its channel (maximum text length,
  number of quick-reply buttons).

### 9.2 Rules

1. **Omitted means unsupported**; unknown keys are ignored; extensions are namespaced.
2. **Capabilities are hints and never authority.** They tailor presentation; the server verifies real assurance (INV-13, INV-22).
3. **Per connection, not per conversation.** An event is the same fact for all connections; what differs is how a connection renders it.
4. **No silent downgrade**: a fallback is reported in `downgrades`.
5. **Extensions are marked optional or required** (as SIP's `Supported` and `Require` option tags **[V-search]**): a required extension the peer
   does not support fails with `capability_unsupported`.
6. **`update_capabilities`** changes the capabilities in force; a command is evaluated with those in force when it arrived.

### 9.3 What the server does with capabilities

- **Obligations** are opened only in a kind the target connection can present; otherwise: another connection of the owner, an out-of-band message
  through a gateway, or a text request answerable by text.
- **Rich content** (surfaces) always carries a plain-text **fallback**; a surface without one is rejected. A client without Markdown shows the
  source or a plain rendering.
- **Render profile for the agent:** computed from the connections that will receive a reply; features every recipient supports are *safe*, others
  are *optional* and need the fallback. Presentation only.
- **Anonymous user:** the connection reports `authentication.state = anonymous`. When something needs stronger identity, the command fails with
  `assurance_required` (`required_level`, `methods`); a client with `step_up` runs a method and retries, others get the request through another
  connection or an out-of-band link. Binding the anonymous party to a verified identity is a state change; merging parties is reserved.
- **Locale** goes to the agent as context. The capability profile in force is recorded with the command log, not in the event.

### 9.4 Other operations

| Operation | Purpose |
|---|---|
| `subscribe(conversation)` | authorize, derive the view, return a snapshot frame; with `cursor`, resume or resnapshot |
| `read_after(cursor, limit)` | frames after the cursor, or `resnapshot_required` |
| `get_receipt(command_id, payload)` | recover a disposition |
| `unsubscribe` | release a subscription; never cancels work |

## 10. Authorization and approvals

- **Roles** live in participant state and are evaluated by the server on every command, snapshot, replay and live catch-up.
- **Responders.** An obligation lists the participants who may answer; **by default the owner of the agent that raised it**. The answer is accepted
  only if the sender is a responder, the connection's assurance is at least `required_assurance`, the obligation is `open` at `expected_version`, it
  has not expired and, for an approval, `request_digest` equals the presented `effective_digest`.
- **Approval digest [D].** `effective_digest = sha256(canonical_json({capability: {id, contract_version, contract_digest}, arguments, binding: {id,
  revision}, environment}))`, with `arguments` the **effective** arguments (after any edit by the approver). Approving a change of arguments creates a
  new version of the obligation and a new digest; a changed offer cannot be approved by a delayed answer (`STALE`).
- **Attribution is not authority.** Nothing in an event or command about who spoke authorizes anything (INV-13). A caller number, a WhatsApp id or a
  diarized speaker never answers an obligation by itself.
- **Exactly one answer is canonical.** Several devices of the owner may try; one is accepted, the others receive `STALE` and see the answered state.
- **Cancellation** is its own command with its own receipt; a client disconnect cancels nothing (INV-08).

## 11. Parties, channels, gateways and calls

v1 builds the participant model (section 4.3). Gateways and calls are **designed** here and built after v1.

### 11.1 Gateways (the Matrix bridge pattern)

Matrix bridges represent remote users as virtual users; an application service registers a namespace of user ids and may act as them **[V]**. The
same pattern fits WhatsApp, Teams, telephony and e-mail:

- A **gateway** is an authenticated ingress registered for a namespace of party identities. It verifies the external identity by the channel's own
  rules (webhook signature, call leg, authenticated Teams user) and submits commands **for that party**. The server sets `sender` to the party id.
- **Inbound deduplication:** `command_id = <gateway>:<external_message_id>`; with the scope `(sender, conversation)` a retried webhook is idempotent.
- **Outbound:** a gateway subscribes like a client with its own identity and delivers events to the channel. Delivery and read receipts from channels
  are not in v1.
- `robotelos.conversation.bridges` records which external conversation (a WhatsApp group, a Teams chat, a call) maps to this conversation.
- In a bridged group chat, a meeting chat or a call every participant sees everything; the single view matches those channels. *Note (2026-12-29, [ADR 0064](../adr/0064-every-client-sees-the-persons-goals.md)): goal state events are not published there; see section 7.*

### 11.2 Calls

- A call is a **session** (`robotelos.session`: media session reference, participants present, start and end), separate from the conversation, as the
  TypeScript domain separates `InteractionSession`. A **telephony gateway speaks SIP** (signaling, SDP, RTP) to carriers or through a SIP-to-WebRTC
  bridge; the protocol carries no SDP and no audio (K section 13).
- Speech enters as one committed `robotelos.message` per **finalized** turn; partial transcripts are ephemeral.
- An unknown speaker is a session-scoped party (`speaker_1`); attribution can be corrected by a state event `robotelos.attribution` (`state_key` = the
  message's event id; speaker, confidence, revision). A withdrawn turn is a redaction (reserved).
- Telephony verification: a STIR/SHAKEN attestation of `A` maps to a strong `channel-verified`, `B` to a partial one, `C` or none to `unverified`;
  STIR/SHAKEN is mainly North American and its exact criteria must be confirmed per market **[V-search, U]**.

## 12. Message layer and transport bindings

### 12.1 Principle

The protocol is defined **at the message level**. A transport only carries bounded messages, in order, between an authenticated peer and the
server (INV-16). Sections 6 to 10 do not depend on any transport. HTTP and SSE are **one binding** of the message layer, not its
definition: the channels the protocol is mainly aimed at (WebSocket, WebRTC data channels, IMS data channels) are message streams, and gRPC
and HTTP are adaptations.

### 12.2 The message layer **[I]**

Three message shapes, all JSON objects, all bounded by the negotiated `max_message_bytes`:

```json
{"id": "r1", "op": "command", "body": { }}
{"id": "r1", "ok": true, "result": { }}
{"id": "r1", "ok": false, "error": {"code": "stale_target", "message": "...", "retryable": false}}
{"push": "frames", "body": {"conversation_id": "conv_01", "frames": [ ], "up_to_date": true}}
```

- **Request** (client to server): `id` (chosen by the client, unique on the connection), `op`, `body`. The operations are `initialize`,
  `update_capabilities`, `subscribe`, `read_after`, `command`, `get_receipt`, `unsubscribe`; `initialize` is the first message of a connection.
- **Response** (server to client): the same `id`, then `ok` with a `result`, or an `error` (the protocol error of section 8.3). A command's
  `result` is its **receipt**.
- **Push** (server to client): unsolicited, without `id`: a frame (event, snapshot, ephemeral) or a control message (`resnapshot_required`).
  Pushes for one subscription are delivered in cursor order. A `frames` push is a **transport batch** of one or more frames of one
  conversation (one level of array, every frame keeping its own cursor); it is bounded by a share of `max_message_bytes`. `up_to_date` is true
  when the last frame is the current end of the journal, so a client can tell catching up from live (an empty batch with `up_to_date` is possible).
  A client persists a **checkpoint**, the cursor of the last frame it has applied, and resumes from it. The consumer sets the pace: a client bounds
  the frames waiting for its handler and, on overflow, drops the queue and resubscribes from its checkpoint (nothing is lost, the journal replays).
  A server may close a stream or connection at any time, and may do so on a schedule (for example SSE every minute) so that resume is exercised
  constantly; a client reconnects and resumes from its checkpoint. `subscribe` and `read_after` answers carry `up_to_date` as well.
- **Chunking** for transports with small messages: a message larger than the limit is sent as continuation messages
  `{"cont": "<id>", "part": 0, "total": 3, "data": "<base64 piece>"}`; reserved, built when a binding needs it. Snapshots are paged so no
  single frame has to be large.
- **Keepalive:** each binding uses its own (ping and pong, comment lines, stream heartbeats); a closed connection is a disconnect, never a
  cancel.

### 12.3 Bindings

| Binding | How messages travel | Works as is? | Adaptations |
|---|---|---|---|
| **HTTP + SSE** (**start**) | requests as `POST /v1/rpc` (body is the request message, the response body is the response message); pushes on `GET /v1/stream` as SSE, each `data:` one message; the first event `connection` carries the connection id that POSTs name in the `Robotelos-Connection` header | yes | SSE is one-way, so every request is a POST; resume is `subscribe(cursor)` as on every transport (no `Last-Event-ID`); works through ordinary proxies; test with `curl` |
| **WebSocket** (next) | one socket; each text frame is one message in either direction | yes, the closest fit | ping and pong; authentication at the upgrade; resume with `subscribe(cursor)`; needs a library in Go |
| **WebRTC data channel** | a reliable ordered channel for requests, responses and frames; optionally a second unordered unreliable channel for ephemeral frames | yes, with limits | message size about 15 KiB for reliable packets on LiveKit **[V-other]**, so negotiate `max_message_bytes`, chunk and page; signaling and peer setup are outside; the peer identity is bound server-side; a closed channel is a disconnect |
| **IMS data channel** | the same as a WebRTC data channel (GSMA TS.66 defines a WebRTC 1.0-based API **[V-other]**) | yes in principle | availability depends on network and device; the subscriber identity is evidence for a party with `channel-verified` and never authority; details are unverified **[U]** |
| **gRPC** | a bidirectional stream `Connect(stream Message) returns (stream Message)`, each message a JSON `bytes` payload | yes | an IDL is needed; use `bytes`, not `google.protobuf.Struct` (numbers become `float64` and digests unstable **[V-other]**); browsers need gRPC-Web or Connect; best for gateways and agents |
| **In-memory, stdio** | a pair of channels or pipes | yes | tests, local tools and the first end-to-end test |

For HTTP and SSE, the account and subject authenticated by the transport credential on every
RPC must match the identity that opened the stream. Optional end-user claims do not change this
identity. The server checks the match before reading the RPC body or admitting a command.
An authenticated caller with a mismatched identity gets the same response as a caller naming
an unknown stream. Credentials renewed for the same identity can still use the stream.
All bindings apply the same account and subject check to `refresh_auth`.

### 12.4 What a transport must provide

Ordered, reliable delivery of whole messages (or an emulation of it); an authenticated peer bound **server-side** to a principal, account and
conversation (a room, call leg or subscriber identity from the transport is evidence, never authority); detection of disconnect; a declared
maximum message size. Ephemeral frames may use an unreliable path; committed frames and responses never.

### 12.5 The start

**HTTP + SSE with an in-memory transport**, standard library only. Reasons: no dependency, debuggable with `curl`, native in browsers, resumable
through `Last-Event-ID`, and the in-memory transport proves from the first test that the server core does not depend on HTTP. The server core is
written against a small `Transport` seam (send and receive whole messages) so the WebSocket binding, built right after the first slice together with gRPC,
is an adapter of about a hundred lines. WebRTC and IMS data channels, gRPC and chunking come when a requirement needs them.

## 13. Time flows

### 13.1 Attach

```mermaid
sequenceDiagram
  participant C as Client
  participant S as Server
  C->>S: initialize with versions and the client capabilities
  S-->>C: initialized with the agreed version, server capabilities and downgrades
  C->>S: subscribe to conversation
  S-->>C: snapshot frame at cursor 40 with state and a timeline page
  Note over C,S: the client applies the snapshot, then waits for frames
  S-->>C: frame at cursor 41
  S-->>C: frame at cursor 42
```

The server authenticates the connection at the transport, authorizes the principal for the conversation, derives the view and
returns a snapshot whose cursor is consistent with the frames that follow (no change lost or duplicated).

### 13.2 A message and the agent's answer

```mermaid
sequenceDiagram
  participant C as Client
  participant S as Server
  participant E as Engine and Broker
  C->>S: command submit_message with command id c1
  S->>S: authorize, validate, look up receipt c1
  S->>S: one transaction: message event, journal, receipt
  S-->>C: receipt ACCEPTED with the frame position 41
  S-->>C: frame 41 message event with unsigned command id c1
  S->>E: wake the agent run
  E->>S: execution state running
  S-->>C: frame 42 execution running
  E-->>C: ephemeral live tokens, no cursor, not replayed
  E->>S: message event with the final answer
  S-->>C: frame 43 message
  E->>S: execution state succeeded
  S-->>C: frame 44 execution succeeded
```

The echo with `unsigned.command_id` lets the client replace its local pending item. Live tokens are ephemeral; the committed
message repairs any chunk a client missed.

### 13.3 An approval answered from a second client

```mermaid
sequenceDiagram
  participant A as Client A
  participant B as Client B (owner on another device)
  participant S as Server
  participant E as Engine and Broker
  E->>S: obligation opened, version 1, target operation and digest
  S-->>A: frame 45 obligation open
  S-->>B: frame 45 obligation open
  E->>S: execution state waiting for input
  S-->>A: frame 46
  S-->>B: frame 46
  B->>S: command answer_obligation, version 1, digest, command id c2
  S->>S: owner is a responder, version and digest match, not expired
  S->>S: one transaction: obligation version 2 answered, journal, receipt
  S-->>B: receipt ACCEPTED
  S-->>A: frame 47 obligation answered by the owner
  S-->>B: frame 47
  S->>E: wake the engine
  E->>S: outcome succeeded with evidence
  S-->>A: frame 48 outcome
  S-->>B: frame 48 outcome
  A->>S: command answer_obligation, version 1 (late)
  S-->>A: receipt STALE, nothing changes
```

### 13.4 Reconnect and a lost response

```mermaid
sequenceDiagram
  participant C as Client
  participant S as Server
  C->>S: command submit_message c3
  Note over C,S: the connection drops before the receipt arrives
  C->>S: initialize
  C->>S: get_receipt for c3 with the canonical payload
  S-->>C: receipt ACCEPTED, or not found
  C->>S: retry submit_message c3 if not found, same payload
  S-->>C: the original receipt, no second event
  C->>S: read_after cursor 44
  S-->>C: frames 45 to 48
  C->>S: read_after an expired cursor
  S-->>C: resnapshot required
  C->>S: subscribe
  S-->>C: snapshot frame
```

### 13.5 A gateway for an external party (WhatsApp as the example)

```mermaid
sequenceDiagram
  participant P as WhatsApp user
  participant G as Gateway
  participant S as Server
  P->>G: message in the group, webhook
  G->>G: verify the webhook signature and the identity
  G->>S: command submit_message for party P, command id wa and the external id
  S->>S: gateway owns the namespace, resolve or create party, authorize
  S->>S: transaction: message event, sender is the party id
  S-->>G: receipt ACCEPTED
  S-->>G: frame with the agent's reply
  G->>P: deliver the reply in the WhatsApp group
  P->>G: webhook retry of the same message
  G->>S: same command id
  S-->>G: the original receipt, no second event
```


## 14. State machines

**Obligation:** `open` goes to `answered`, `expired`, `cancelled` or `superseded` (a new version of the request; a re-ask of an unheard choice is such a new version of the same obligation, not a new status: the obligation stays `open` at version + 1, and an answer to the old one is `STALE`, ADR 0038 M9, built server side in A7a, issue #201; no shipped agent asks again yet). Every change is a new state event
with a higher `version`.

**Visible execution status:** `admitted`, `running`, `waiting` (with a wait reason), `cancelling`, then `succeeded`, `failed`, `cancelled` or
`cancel_incomplete`. An effect whose result is not known is a `robotelos.outcome` with status `unknown`.

**Client subscription:**

```mermaid
stateDiagram-v2
  [*] --> DETACHED
  DETACHED --> ATTACHING: connect
  ATTACHING --> LIVE: snapshot applied
  LIVE --> CATCHING_UP: wakeup or reconnect
  CATCHING_UP --> LIVE: frames applied
  CATCHING_UP --> RESNAPSHOT: resnapshot required
  LIVE --> RESNAPSHOT: epoch changed
  RESNAPSHOT --> LIVE: new snapshot applied
  LIVE --> DETACHED: detach
```

A subscription owns only itself; detaching cancels no work.

## 15. Versioning and extension

- **Three levels:** the **wire version** (negotiated per connection), the **type** (a breaking change is a new name, an additive change a new optional
  field), and the **conversation version** (pins identifier, authorization and redaction rules; a change is a new version and a successor conversation
  linked to the old one).
- **Extensions** use a namespace other than `robotelos.`; a receiver skips or preserves what it does not know, and the cursor still advances (INV-14);
  extensions are optional or required (section 9.2).
- **Registry and stability:** first-party types are listed with a stability level (experimental, active, stable); a proposal process for new types is
  needed once there is a second author.
- **Reserved for later conversation versions:** hash-derived event ids, signed events, a causal event graph (`prev_events`), end-to-end encryption,
  `origin`. They can be introduced without touching v1 conversations.

## 16. Adapters

Adapters are **projections** of the committed facts and never alter them. Mapping details are in K sections 6, 7 and 12.

| Adapter | Carries | Accepted gaps |
|---|---|---|
| **AG-UI** (first) | message, obligation as interrupt and resume, outcome as tool call, state as snapshot and delta, surface as `ACTIVITY_SNAPSHOT` with `a2ui-surface` | no attach for observers (a synthetic run or an attach endpoint), no cursor, no receipt |
| **A2A** | execution as task, obligation as `INPUT_REQUIRED` or `AUTH_REQUIRED`, parts, A2UI as a data part | no sequence; `unknown` only in metadata |
| **A2UI** | the surface payload only | no revision, no resume |
| **AHP** | frame as envelope, event as an `x-` action or native chat actions, view as channel | no receipt, no epoch, connection-wide sequence |
| **ACP** (later) | a coding agent exposed to editors | one connection, no cursor |

`sender` reduces to a role or kind in each adapter; an adapter never invents an identity.

## 17. Reserved extension points

| Feature | Extension point already in v1 | Needed when |
|---|---|---|
| Gateways: WhatsApp, Teams, telephony, e-mail | party model, `bridges`, ingress registry, `command_id` convention | the first external channel |
| Calls: sessions, speaker attribution, partials | `robotelos.session`, `robotelos.attribution`, ephemeral frames | voice |
| Delivery and read receipts from channels | `robotelos.receipt` or ephemeral frames | delivery tracking |
| Hiding events from some participants (views, audience, epoch) | cursor tuple, constant epoch, journal | a customer-service case |
| Responders beyond the owner; finer roles | `responders`, `role` | teams, delegates, customers consenting |
| Redaction | `robotelos.redaction`, rules pinned by the conversation version | retention, erasure, withdrawn turns |
| Generated UI | `robotelos.surface`, `state_key`, a format tag (`a2ui/1.0`) | the first generated UI |
| Threads, edits, annotations, references | `relations` array, namespaced `rel_type` | group chat features |
| Merging parties; stronger authentication in the protocol | party ids opaque; `authenticate` operation | identity resolution |
| Agents of other accounts | A2A adapter, `robotelos.cause`, `robotelos.child_of` | cross-account delegation |
| Federation, signed events, E2EE, causal graph | opaque `sender`, `origin`, conversation version | cross-deployment use |
| Attention, work summaries, focus for voice | state types, `robotelos.set_focus` | many parallel tasks, voice |
| Subscription lease | `subscribe` parameter | abandoned subscriptions |

**Order after v1:** a text gateway first (WhatsApp or e-mail), then Teams, then telephony.

## 18. Invariants and conformance

Each invariant is a test (cases are in the conformance suite sketch of the earlier review (not published); the P-cases there cover parties and gateways, CAP the capabilities, R the relations).

| Id | Invariant |
|---|---|
| INV-01 | The server assigns identifiers and the cursor; clients never do |
| INV-02 | Within a view the sequence is contiguous; a reader sees no gap and no hidden count |
| INV-03 | A snapshot and the frames after it share one boundary: no change lost or duplicated |
| INV-04 | Replay and rebuilding a view execute nothing |
| INV-05 | Same `command_id` and payload returns the original receipt; a different payload is a conflict; the receipt is persisted before success |
| INV-06 | An answer is bound to obligation id, version, digest, responder and expiry; stale answers change nothing; exactly one answer is canonical |
| INV-07 | A success shown to a user references a committed outcome; `unknown` is shown as uncertain |
| INV-08 | A disconnect releases only the subscription |
| INV-09 | Client-visible payloads are filtered before persistence; external identifiers and Robotelos-internal content never enter an event |
| INV-10 | Views are derived by the server; every read and write is authorized |
| INV-11 | A change of audience, visibility or schema rotates the epoch (reserved with views) |
| INV-12 | Ephemeral frames are never replayed and never a business fact |
| INV-13 | Attribution is not authority |
| INV-14 | Unknown types, keys and relation types are skipped or preserved; the cursor still advances |
| INV-15 | An expired cursor yields a resnapshot, never partial history |
| INV-16 | The transport defines no sequence, authorization, persistence or success |
| INV-17 | The sender is set by the server (principal, gateway for a verified identity, or execution identity); never from a payload |
| INV-18 | A view never reveals a sender it may not see (reserved with views) |
| INV-19 | A relation points only to an earlier event of the same conversation; the graph is acyclic |
| INV-20 | A view removes a relation whose target it cannot see (reserved with views) |
| INV-21 | Edits and annotations never change an event's identity or position (reserved; the first annotation, `robotelos.heard`, is built in the memory and PostgreSQL stores (A1a)) |
| INV-22 | Capabilities are hints, never authority; no silent downgrade |
| INV-23 | A voice answer binds only to a question that this listener heard: a `robotelos.heard` marker from the same sender with `played_ms > 0` exists for the question. A tap or a typed answer needs no marker. Built (ADR 0038 M8, A6, issue #200): any marker of that sender with `played_ms > 0` counts if it was committed before the answer; a choice without `question_event_id` refuses spoken answers. A refused answer is silent: nothing is written, the choice stays open at its version, and the message gets its normal reply. "Voice" is the kind the connection declared, a hint and not a security boundary (INV-22). Since ADR 0038 A7a (issue #201) the agent learns of a refusal: the choice is listed in `UnheardChoices`, and an agent may ask it again as version + 1 of the same obligation (at most twice, checked by the server in the commit transaction; no shipped agent does so yet); an answer to the old version is `STALE` |

**Shared test material:** a language-independent suite (the conformance suite sketch of the earlier review (not published)) with the scenario format, the test hooks (`reset`, `seed`,
`commit_fact`, `advance_clock`, `inject_fault`), reducer fixtures in AHP's fixture format, and A2UI's published conformance YAML and JSON Schemas for
surfaces.

## 19. Decisions taken in this proposal, and what still needs confirmation

| # | Decision [D] | Alternative | Confirm |
|---|---|---|---|
| 1 | Name **RoboCoP** | another name, never "MCP" | yes |
| 2 | Participant id as `sender`, opaque (`par_` + ULID) | readable URI | yes |
| 3 | Keyed **state events** in v1 | a reducer per event kind | yes |
| 4 | No `environmentId`; the **home account** is the scope | keep target 26's environment | yes (product) |
| 5 | `command_id` scope `(sender, conversation)` | per account | yes |
| 6 | Approval digest as in section 10 | other fields | yes |
| 7 | Limits as in section 5 | other values | can wait |
| 8 | Party ids scoped to the home account; verification levels `unverified`, `channel-verified`, `authenticated`; exactly one home account per conversation | account-independent party ids | yes |
| 9 | External identifiers stay in the party directory, never in events | identifiers in participant state | yes (privacy) |
| 10 | Agent version in the message `content.agent`, set by the server | only in participant history | can wait |
| 11 | One view per conversation in v1; per-view hiding reserved | views from the start | yes |
| 12 | Relations as a core array; v1 types `reply`, `cause` | single relation in `content` | can wait |
| 13 | Adapter order: AG-UI, A2A, A2UI with surfaces, AHP, ACP | other order | can wait |
| 14 | Events carry no content hash in v1; reserved for a later conversation version | hash now | can wait |
| 15 | Message layer (section 12.2); **first transport HTTP + SSE with an in-memory transport**, WebSocket next, data channels and gRPC when needed | WebSocket first | yes |

**Still genuinely open (need an owner answer):** the redaction skeleton and retention rules; whether surfaces are published by the Go server or the
TypeScript UI; how a party from another Robotelos account is trusted (a guest with a verified channel identity in v1, a trust relationship later).

## 20. First slice and implementation notes

> **Decision 2026-11-12:** the protocol is not built whole. The work starts with the thinnest end-to-end slice (one client, one server, a mocked
> agent) and grows by requirement; what is built and the backlog are in [protocol-slices.md](protocol-slices.md). The list below is the target
> of the first full slice, not the first step.

**Full slice 0 (protocol first, one view, a scripted agent):**
- the core (event, frame, snapshot, cursor, command, receipt), the v1 types and commands, and the connection operations with capabilities;
- JSON Schema 2020-12 and Go types, canonical JSON (RFC 8785) for digests;
- a Go server with command admission and receipts, `timeline.Append` for one view, snapshot and `read_after`, written against a `Transport` seam, with the message layer, an in-memory transport and the HTTP + SSE binding;
- a **scripted agent** behind a port that commits the facts a real run would (messages, an obligation, an outcome);
- acceptance: the P1 cases of the conformance suite sketch of the earlier review (not published) over real HTTP and SSE: a conversation with **two users and a party**, where the agent's owner
  answers an approval and the party cannot; the user on two devices; retry, conflict and lost-response cases; a large snapshot; capability and sender
  cases.

**Slice 1** replaces the scripted agent with the execution spine (Engine, Broker, Operation ledger, fencing; review C and ADR 0002) without changing
the protocol tests.

**Go packages [I]:** `protocol` (types, schemas, errors), `conversation` (aggregates, authorization), `timeline` (journal, views, `Append`),
`gateway` (ingress and HTTP and SSE binding), `capabilities`; the existing `runtime/internal` structure (review C section 13) hosts them.

## 21. Gaps, risks and what was not verified

- No prototype, no schema validation, no conformance run; JSON examples are illustrations.
- The write cost of several views is an assumption (not needed in v1; spike S5 in review D).
- Matrix mentions, `m.in_reply_to`, `m.replace` and the MSC list were not read; AHP's chat-channel text, the tails of the A2A and A2UI specifications,
  ACP and ANP parts, and the SIP RFC texts were not read (the SIP and STIR/SHAKEN statements rest on search results and general knowledge).
- The TypeScript side (documents 06, 11, 21, the projection SQL and the multi-client task lists) was not read in full.
- Teams and WhatsApp identity, group and webhook details were not researched; the gateway design rests on the Matrix pattern, the TypeScript domain and the
  target documents.
- The adapter mappings are proposals and no adapter was built.
