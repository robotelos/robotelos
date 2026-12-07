---
title: "Omnichannel customer service"
description: "A customer moves between chat, voice and mobile without losing the task that is in progress."
weight: 2
type: solutions
params:
  tag: "Omnichannel customer service"
  headline: "One customer journey. Not a collection of channels."
  mascot: "headset"
  card: "Context and open work follow the customer across channels."
  illustration: "story-customer-journey"
  alt: "One customer journey moving from chat to voice to a mobile approval"
problem:
  title: "Channels keep their own memory"
  paragraphs:
    - "A customer explains a double charge in chat, calls when the chat stalls, and explains it again. Each channel holds its own copy of the conversation, so the agent on the phone does not know that a refund is already under review."
    - "The harder part is the work behind the words. A tariff switch confirmed for next month and a disputed charge still under review move at different speeds, and only the account holder may approve the switch."
scenario:
  title: "Three requests in one service journey"
  steps:
    - who: "Customer, in chat"
      text: "Asks why an add-on was charged twice, and to switch to a cheaper tariff from next month."
    - who: "Customer, on a call"
      text: "Continues on voice. The agent reads the same open requests rather than a summary handed over between systems."
    - who: "Customer, on mobile"
      text: "Receives the tariff offer as an interactive surface and approves it. The approval is accepted only from the account holder."
    - who: "The platform"
      text: "Confirms the tariff switch for the first of next month while the disputed charge stays under review, because the two do not depend on each other."
fit:
  yes:
    - "Customers switch between chat, voice and mobile in one case."
    - "Some requests need the account holder's approval, and others must proceed on their own."
    - "An agent on any channel must see the same open work, not a summary."
  no:
    - "You need a ticketing system of record. Robotelos holds conversations and work, and does not replace your CRM."
capabilities:
  - name: "Shared conversation state"
    text: "Every channel is a client of one conversation with a contiguous, replayable history."
    maturity: conversation-protocol
  - name: "Generative UI for decisions"
    text: "Approvals render as A2UI surfaces with a plain-text fallback for channels that cannot show them."
    maturity: a2ui-surfaces
  - name: "Authorized responders"
    text: "An approval names who may answer it; an answer from anyone else, or a late one, is refused."
    maturity: approvals
  - name: "Voice as another client"
    text: "A voice gateway joins the same conversation instead of running a separate bot."
    maturity: voice
architecture:
  text: "Channels connect through the conversation protocol over SSE, WebSocket or gRPC. The gateway keeps one feed per conversation in PostgreSQL; each channel subscribes from its own cursor."
  links:
    - { label: "Conversations", url: "docs/concepts/conversations/" }
    - { label: "Approvals", url: "docs/concepts/approvals/" }
    - { label: "Transports", url: "docs/specification/transports/" }
next:
  label: "Create your first agent"
  url: "docs/getting-started/create-your-first-agent/"
  text: "In the web console, with the robotelos command, or by asking Claude."
related: [voice, persistent-assistants]
---
