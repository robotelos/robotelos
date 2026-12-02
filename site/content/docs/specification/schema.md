---
title: "Schema"
description: "The JSON Schema of the protocol: every message, command and event as a machine-readable contract, with a download and a readable view."
weight: 5
---

{{% alert title="For adapter authors" color="info" %}}
The JSON Schema is the machine-readable form of this specification. Use it to generate types and validators in your language, or to check the messages your client sends and receives.
{{% /alert %}}

The schema describes the shape of every message: which fields exist, their types, and which fields are required. It does not describe the rules, such as the order of events or how a digest is computed. Those are in the other pages of this specification.

## How to use it

- **Download** the file and load it into any JSON Schema validator. The document uses draft 2020-12.
- **Generate** types from it in your language.
- **Check** your own messages against the envelopes and the definitions. A message that is valid here will be accepted by the server.

Unknown fields must be ignored by readers. The schema therefore does not forbid extra fields, so newer servers can add optional fields without breaking your client.

## The schema

{{< jsonschema >}}

## Next steps

- [Base protocol](/docs/specification/base-protocol/)
- [Conformance](/docs/specification/conformance/)
