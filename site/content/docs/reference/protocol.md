---
title: "Protocol quick reference"
description: "Bindings, operations, pushes, dispositions, commands, events and parts of the conversation protocol (MCoP) v1, on one page."
weight: 6
aliases:
  - /docs/reference/commands/
---

A cheat sheet for the conversation protocol (MCoP, the Robotelos Conversation Protocol), as built. It lists names and one-line meanings. The [Specification](/docs/specification/) has the exact rules, the field tables and the error codes; where this page and the specification differ, the specification prevails.

## Bindings

| Binding | Endpoint | Notes |
|---|---|---|
| HTTP and SSE | `POST /v1/rpc` for requests, `GET /v1/stream` for pushed frames | Clients resume with `subscribe` from a cursor. The SSE stream does not use `Last-Event-ID` |
| WebSocket | `GET /v1/ws` | One JSON message per text frame |
| gRPC | one bidirectional stream | Raw JSON bytes per message; no IDL |
| Health | `GET /healthz` (process alive), `GET /readyz` (ready to serve) | HTTP listener only |

Every binding carries the same messages and passes the same end-to-end suite. Requests carry a bearer token in the `Authorization` header; the server maps it to a principal (participant ID, account, display name). See [Transports](/docs/specification/transports/).

## Operations

| Operation | Purpose |
|---|---|
| `initialize` | Negotiate the protocol version and client information |
| `command` | Send a command; returns a receipt |
| `subscribe` | Start a stream for a conversation from a snapshot or a cursor |
| `read_after` | Read events after a cursor, without a stream |
| `get_receipt` | Fetch the stored receipt of a command by its ID |
| `unsubscribe` | Stop a stream |

## Pushed messages

| Push | Meaning |
|---|---|
| `frames` | Events in cursor order, batched per message; each frame carries its own cursor |
| `up_to_date` | The stream has reached the end of the journal. Also set on `subscribe` and `read_after` results |
| `resnapshot_required` | The client's cursor cannot be served. Subscribe again from a snapshot |

## Dispositions

Every command receives exactly one disposition in its receipt: `ACCEPTED` (applied; events are in the journal), `REJECTED` (invalid or not allowed; see the error), `CONFLICT` (same `command_id`, different payload) or `STALE` (targets a version that is no longer current). See [Receipts](/docs/specification/commands/#receipts).

## Commands

| Command | What it does | Main fields |
|---|---|---|
| `robotelos.create_conversation` | Creates a direct or group conversation; the sender becomes its owner | `kind`, `title`, `participants` |
| `robotelos.submit_message` | Adds a message. Starts an agent turn when an agent is addressed | `parts`, `mentions`, `relations` |
| `robotelos.answer_obligation` | Answers an open obligation, such as an approval. The first valid answer counts | `target.obligation_id`, `target.expected_version`, `answer.kind`, `request_digest` |
| `robotelos.update_participant` | Invites, adds, removes or changes the role of a participant of a group | `target.participant_id`, `membership` (`invite`, `join`, `leave`), `role`, `agent_id`, `display` |

Every command carries a `command_id`. A retry with the same ID and payload returns the original receipt. Fields, rules and who may send what: [Command catalog](/docs/specification/commands/#command-catalog), [Groups and participants](/docs/concepts/groups/) and [Approvals](/docs/specification/approvals/#answering).

## Events

| Type | State event | Content |
|---|---|---|
| `robotelos.conversation` | no | Title and agent of the conversation |
| `robotelos.participant` | yes | Participant ID, display name and account |
| `robotelos.message` | no | Message parts. Agent replies carry a `robotelos.reply` relation |
| `robotelos.outcome` | no | `succeeded` or `failed`. Failures carry a `robotelos.cause` relation |
| `robotelos.obligation` | yes | Kind, version, status, responders, prompt, target, expiry and answer once answered |
| `robotelos.surface` | yes | A2UI v1.0 messages, a plain-text fallback and the obligation ID |

Two relations connect events: `robotelos.reply` (this event replies to the one named) and `robotelos.cause` (this event is the cause of the one that carries it). See the [data model](/docs/specification/data-model/).

## Parts

A message or reply is a list of parts. Each part has exactly one of: `text` (plain text), `data` (structured JSON), `url` with `mediaType` (a reference to content) or `raw` (inline bytes).

## Approval digest

The digest of an approval is the SHA-256 of the capability ID, the contract version and the effective arguments, as computed by `protocol.ApprovalDigest`. See [Approvals](/docs/specification/approvals/).

## Errors and versions

Every error has a code (`not_authenticated`, `rate_limited`, `cursor_expired` and others) and the specification says which are safe to retry: [Error codes](/docs/specification/commands/#error-codes). The only protocol version built is `1`: [Versioning](/docs/specification/versioning/).

## Next steps

- [Specification](/docs/specification/)
- [Go client guide](/docs/build/go-client/)
