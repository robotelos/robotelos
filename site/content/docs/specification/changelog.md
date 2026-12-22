---
title: "Changelog"
description: "A summary of what RoboCoP version 1 includes, and how changes are versioned."
weight: 13
---

## What version 1 includes

| Area | Contents |
|---|---|
| Messages | Requests, responses and pushes; six operations: `initialize`, `command`, `subscribe`, `read_after`, `get_receipt`, `unsubscribe` |
| Transports | HTTP with Server-Sent Events, WebSocket and gRPC, with the same messages on each; discovery at `/.well-known/robotelos` |
| Commands | Create a conversation, send a message, manage participants, answer an approval |
| Receipts | `ACCEPTED`, `REJECTED`, `CONFLICT` and `STALE`, stored with the events |
| Conversations | Direct and group conversations; owner, member, guest and observer roles |
| Delivery | Snapshots, ordered frames, cursors, `read_after`, and resnapshot when a cursor cannot be served |
| Approvals | Obligations bound to an operation digest, answered once, with A2UI surfaces and a plain-text fallback |
| Storage | In memory for development; PostgreSQL with row level security for the gateway |
| Tests | An automated suite that every transport and store must pass |

## How changes are versioned

Changes that add optional fields or event types, and that older clients can ignore, stay within version 1. Changes that remove or rename a field, or change the meaning of an existing one, start a new version. The rules are in [Versioning](/docs/specification/versioning/).

## Product name

The protocol's official name is RoboCoP (Robotelos Conversation Protocol). The former working name was MCoP. This branding change does not change the v1 wire contract. The UI's same-origin `/mcop` proxy, TypeScript client identifiers, and protocol-specific environment variables were renamed; see the [upgrade notes](/docs/specification/migration/). The former UI route and configuration names have no compatibility aliases.

## Additions within version 1

- The discovery document may carry two optional fields, `environment` (`local`, `dev`, `stg` or `prod`) and `effects_mode` (`sandbox` or `real`). A server that does not set them leaves them out, which means it does not state them.
- The request `trace` object may carry `baggage`, a W3C baggage string. A server reads only the member `robotelos.load.run.id` (see [Base protocol](/docs/specification/base-protocol/)). `trace.traceparent` is now optional, so a trace may carry only `baggage`. An older server that selects one whole trace per request may ignore the connection's `traceparent` for a request that has only `baggage`.

- A server may also record the run id on the span of each agent turn the request queues, so a search by run id finds the turns. The turn runs in a trace of its own, and the id is still read from the request only.

- A server may offer more operations about the principal rather than one conversation, each named by a feature in `initialize` (see [Server operations](/docs/specification/base-protocol/#server-operations)). A client that does not know them never calls them.

## Next steps

- [Versioning](/docs/specification/versioning/)
- [Conformance](/docs/specification/conformance/)
