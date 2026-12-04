---
title: "Persistent AI assistants"
description: "An assistant that pursues several goals, collects information, asks for approval and continues across devices."
weight: 1
type: solutions
params:
  tag: "Persistent AI assistants"
  headline: "An assistant that keeps working, even when you leave."
  mascot: "approve"
  card: "Goals that continue after the conversation ends."
  illustration: "story-persistent-assistant"
  alt: "A personal assistant pursuing several goals across sessions and devices"
problem:
  title: "Most assistants stop when you do"
  paragraphs:
    - "A chat assistant answers well while you watch. Ask it to book a table, a taxi and to tell a friend once the table is confirmed, and the work outlives the conversation: replies arrive late, a service stops answering, and you close the tab."
    - "When you come back, you expect an account of what happened, what is still waiting and which decisions are yours. A transcript of the chat cannot tell you whether the restaurant actually booked the table."
scenario:
  title: "An evening arranged in one conversation"
  steps:
    - who: "You, on your laptop"
      text: "Ask for a table for two at seven near the station, a taxi there, and a message to Maria once the table is confirmed. The assistant now holds three goals."
    - who: "The assistant"
      text: "Books the taxi, which only needs an address. Holds the message to Maria, because telling her about an unconfirmed table would pass a guess along as a fact."
    - who: "You, on your phone"
      text: "Approve the restaurant offer and the taxi fare separately. Approving one does not approve the other."
    - who: "The platform"
      text: "Loses the restaurant's reply. The table stays unknown instead of failed, so no second table is booked while the first one might exist."
    - who: "You, an hour later"
      text: "Ask where things stand from any device. The taxi is confirmed with the operator's receipt, the table is being checked, and the message to Maria is on hold."
fit:
  yes:
    - "Work continues after the user closes the tab, and they expect a report when they return."
    - "One assistant pursues several goals that depend on each other, such as a table, a taxi and a message."
    - "People start on one device and approve on another."
  no:
    - "The assistant only answers questions inside one session and never acts on the outside world."
capabilities:
  - name: "Goals with their own state"
    text: "Each request is a goal that can wait, continue or be abandoned independently of the others."
    maturity: goal-orchestration
  - name: "Independent execution"
    text: "Work is claimed by a worker and recorded in the platform, so closing every client stops nothing."
    maturity: durable-engine
  - name: "Approvals bound to exact terms"
    text: "An answer applies to the offer you were shown, and only the first valid answer counts."
    maturity: approvals
  - name: "Every device, one state"
    text: "Laptop, phone and terminal follow one ordered stream and resume from their own cursor."
    maturity: multi-client
architecture:
  text: "The gateway serves the conversation; the engine claims each goal's run, records every operation before dispatch, and settles a lost reply by asking the provider. Clients only project that state."
  links:
    - { label: "Execution model", url: "docs/concepts/execution-model/" }
    - { label: "Goals and planning", url: "docs/concepts/goals-and-planning/" }
    - { label: "Multi-client", url: "docs/concepts/multi-client/" }
next:
  label: "Run the quickstart"
  url: "docs/getting-started/quickstart/"
  text: "Start a local instance and watch an approval in action in about five minutes."
related: [customer-service, agentic-automation]
---
