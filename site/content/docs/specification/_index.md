---
title: "RoboCoP specification"
linkTitle: "Specification"
description: "The Robotelos Conversation Protocol (RoboCoP), version 1: the exact rules for clients, servers and agents."
weight: 8
no_list: true
---

The Robotelos Conversation Protocol (RoboCoP) lets clients talk to agents through a server. Clients send commands. The server decides what is accepted, records the result as events in a journal, and streams those events to every client that follows the conversation. The same messages work over HTTP with Server-Sent Events, WebSocket and gRPC.

This specification gives the exact rules. The concept pages explain the same ideas in plain language; where the two differ, this specification prevails.

## Conformance language

The key words **MUST**, **MUST NOT**, **REQUIRED**, **SHALL**, **SHALL NOT**, **SHOULD**, **SHOULD NOT**, **RECOMMENDED**, **MAY** and **OPTIONAL** are to be interpreted as described in [BCP 14](https://www.rfc-editor.org/info/bcp14) ([RFC 2119](https://www.rfc-editor.org/rfc/rfc2119), [RFC 8174](https://www.rfc-editor.org/rfc/rfc8174)) when, and only when, they appear in capitals.

## Overview

RoboCoP is built on five ideas:

1. **Commands go in, events come out.** A client never writes to the journal. It proposes a command, and the server records the events the command causes.
2. **The journal is the single source of truth.** Every client's view is the journal reduced to a state. Two clients that have seen the same positions have the same view.
3. **Commands are idempotent.** A command carries an identity and a payload digest. Retrying the same command never applies it twice.
4. **Agents propose, the server decides.** Agent output is a proposal. Authorization, approvals and the customer-visible record belong to the server.
5. **Clients resume from a cursor.** A client that disconnects asks for the events after its last position, and the server either serves them or asks for a new snapshot.

{{< diagram name="protocol-flow" caption="One conversation from start to finish. Steps 1 to 7 are described in the Client API part of this specification." >}}

## The parts of the protocol

Read the part that matches what you build.

| API | For | Pages |
|---|---|---|
| **Client API** | Connecting a person, a terminal or an application to a conversation | [Base protocol](/docs/specification/base-protocol/), [Transports](/docs/specification/transports/), [Schema](/docs/specification/schema/), [Data model](/docs/specification/data-model/), [Commands](/docs/specification/commands/), [Delivery](/docs/specification/delivery/), [Approvals](/docs/specification/approvals/) |
| **Shared rules** | Every implementation | [Roles and ownership](/docs/specification/architecture/), [Security](/docs/specification/security/), [Versioning](/docs/specification/versioning/), [Conformance](/docs/specification/conformance/) |

Each page starts with a short note for adapter authors, so the protocol can be explained to someone who does not need every rule.
