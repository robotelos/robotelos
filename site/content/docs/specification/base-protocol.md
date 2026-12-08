---
title: "Base protocol"
description: "The message layer of RoboCoP: the request, response and push envelopes, the operations, identifiers and limits."
weight: 3
---

## Encoding

All messages are UTF-8 JSON objects. A server and a client MUST accept messages up to `max_message_bytes` (default 1 MiB) and MUST reject larger ones. Field names are snake_case.

Messages are sent over one of the transports in [Transports](/docs/specification/transports/). The message layer is the same on each.

## Envelopes

A message is exactly one of three envelopes.

**Request** (client to server):

```json
{"id": "1", "op": "subscribe", "body": {"conversation_id": "conv_…"}, "trace": {"traceparent": "…"}}
```

- `id` MUST be unique on the connection while the request is pending.
- `op` MUST be one of the operations below.
- `body` depends on the operation.
- `trace` is OPTIONAL. It carries W3C trace context (`traceparent`, `tracestate`) and W3C baggage (`baggage`) for transports without headers. Every member of `trace` is optional, so a request may carry `baggage` alone.
  - `tracestate` belongs to the `traceparent` of the same object. A `tracestate` without a `traceparent` MUST be ignored.
  - A server reads exactly one baggage member, `robotelos.load.run.id`, which names a load test run. The value MUST match `[A-Za-z0-9._-]` and be 1 to 128 characters long. A server records it on the span of the request and on the span of each agent turn that the request queues (a reply turn or a resume turn), and nowhere else. It is not a metric attribute, a log field or an outbound header.
  - A server MUST NOT parse a `baggage` string longer than 1024 bytes. It ignores other members, an invalid value, a value that is too long and a string that is not valid baggage. None of these rejects the call.
  - A server checks the value after percent-decoding, so `a%2Eb` is the run id `a.b` and `%C3%A4` is ignored. It ignores properties on the member. If the key appears more than once, the last member wins. One invalid member anywhere in the string makes the whole string ignored, including a valid run id next to it.
  - Baggage travels only in the `trace` object of the envelope. A server does not read it from HTTP or gRPC headers.

**Response** (server to client, answering a request with the same `id`):

```json
{"id": "1", "ok": true, "result": {…}}
{"id": "1", "ok": false, "error": {"code": "unknown_conversation", "message": "…"}}
```

**Push** (server to client, unsolicited):

```json
{"push": "frames", "body": {…}}
```

A client MUST NOT answer a push. The server MUST NOT send a response with no request.

## Operations

| Operation | Body | Result 
|---|---|---|
| `initialize` | `protocol_versions`, `conversation_versions`, `client`, `capabilities` | `protocol_version`, `conversation_versions`, `server`, `principal`, `capabilities`, `agreed`, `downgrades`
| `command` | a command ([Commands](/docs/specification/commands/)) | a receipt
| `subscribe` | `conversation_id`, optional `cursor` | a snapshot, or an acknowledged resume with `cursor`
| `read_after` | `conversation_id`, `cursor`, optional `limit` | `frames`, `cursor`, `up_to_date`, or `resnapshot_reason`
| `get_receipt` | `command` (the same command, to compare its payload) | the stored receipt
| `unsubscribe` | `conversation_id` | empty

`unsubscribe` releases a subscription. It never cancels work that the server is doing for the conversation.

A client MUST call `initialize` once per connection before any other operation. A server MUST reject other operations before `initialize` with `invalid_command`.

## Pushes

| Push | Body | Meaning |
|---|---|---|
| `frames` | `conversation_id`, `frames`, optional `up_to_date` | One or more frames of one conversation, in cursor order |
| `resnapshot_required` | `conversation_id`, `reason` | The stream cannot continue; subscribe again from a snapshot |

## Identifiers

| Identifier | Scope | Format |
|---|---|---|
| Request `id` | one connection | a string chosen by the client |
| `command_id` | one sender and one conversation | a string chosen by the client; `protocol.NewID` creates one |
| Conversation, participant, event IDs | global | prefixed strings such as `conv_…`, `par_…`, `evt_…` |
| Projection ID and epoch | one conversation | identify the journal a cursor belongs to |

Clients MUST generate `command_id` values that are unique for their sender and conversation. They MAY reuse a `command_id` only to retry the same command.

## Limits

The server advertises its limits in the `initialize` result. These are the version 1 defaults:

| Limit | Default | Meaning |
|---|---|---|
| `max_message_bytes` | 1 MiB | Largest message on the wire |
| `max_event_bytes` | 64 KiB | Largest event |
| `max_parts` | 32 | Parts in one message |
| `max_mentions` | 32 | Mentions in one message |
| `max_relations` | 8 | Relations on one event |
| `page_size` | 50 | Events per page of a timeline read |

A server MUST refuse a command that exceeds a limit with `payload_too_large`. A client SHOULD read the limits from `initialize` rather than hard-code them.

## Errors

An error has a `code`, an optional `message`, and optional `retryable` and `retry_after_ms` fields. The codes are listed in [Commands](/docs/specification/commands/#error-codes) and [Delivery](/docs/specification/delivery/#resnapshot). A client MUST NOT retry an error that is not `retryable` with the same request unless the cause has changed.

## Next steps

- [Transports](/docs/specification/transports/)
- [Commands](/docs/specification/commands/)
