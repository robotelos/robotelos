---
title: "Voice AI and telecommunications"
description: "Natural voice interaction on top of structured work that continues beyond the call."
weight: 3
type: solutions
params:
  tag: "Voice AI and telecommunications"
  headline: "Real-time conversations. Long-running intelligence."
  mascot: "voice"
  card: "Low-latency voice in front, durable work behind it."
  illustration: "story-voice-multimodal"
  alt: "A voice call with a synchronized visual surface and durable work behind it"
problem:
  title: "A call is short. The work it starts is not."
  paragraphs:
    - "Voice needs answers in hundreds of milliseconds. Bookings, refunds and diagnostics take minutes or days, and depend on services that may not answer before the caller hangs up."
    - "Putting both on one path forces a bad trade: either every spoken word waits on a database write, or the work disappears with the call."
scenario:
  title: "A call that starts work you can check on later"
  steps:
    - who: "Caller"
      text: "Asks for a table while talking to a friend. The agent recognizes the request among the small talk and confirms it."
    - who: "Voice path"
      text: "Streams progress and presence with their own short-lived rules. The hot path is not written durably at every step."
    - who: "Call screen"
      text: "Shows restaurant options and an Approve button, synchronized with what the agent says."
    - who: "After the call"
      text: "The accepted goal keeps running. When the caller rings back, the agent reports what is confirmed and what is still waiting."
fit:
  yes:
    - "Spoken answers must arrive in hundreds of milliseconds, while the work they start takes minutes or days."
    - "A caller can ring back and expects a status report."
    - "A call screen or mobile app should show what the agent says."
  no:
    - "You need a telephony carrier. Robotelos joins calls through a LiveKit voice gateway and does not provide the phone network."
capabilities:
  - name: "Separate hot and durable paths"
    text: "Ephemeral progress and presence have their own short-lived rules, apart from accepted changes, which are durable."
    maturity: conversation-protocol
  - name: "Voice gateway"
    text: "A LiveKit-based gateway joins the conversation as a client."
    maturity: voice
  - name: "Work beyond the call"
    text: "Goals are claimed by the engine, not by the call session."
    maturity: durable-engine
  - name: "Real-time media in the protocol"
    text: "The same messages over real-time transports for voice and video."
    maturity: realtime-media
architecture:
  text: "Low-latency interaction runs in the voice gateway and the conversation stream; accepted work runs in the engine with its operation ledger. The two meet at the conversation, not inside the audio pipeline."
  links:
    - { label: "Conversations", url: "docs/concepts/conversations/" }
    - { label: "Execution model", url: "docs/concepts/execution-model/" }
next:
  label: "Read the conversation model"
  url: "docs/concepts/conversations/"
  text: "See how messages, progress and outcomes travel to every client."
related: [customer-service, persistent-assistants]
---
