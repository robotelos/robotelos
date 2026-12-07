---
title: "Long-running agentic automation"
description: "Multi-step work with tools, external services, approvals, failures and recovery."
weight: 4
type: solutions
params:
  tag: "Agentic automation"
  headline: "Complex work that survives interruptions."
  mascot: "gears"
  card: "Multi-step work with approvals, failures and recovery."
  illustration: "story-agentic-automation"
  alt: "Multi-step agent work with tools, an approval and recovery after a failure"
problem:
  title: "A retry can do more harm than a failure"
  paragraphs:
    - "Automation calls services the agent does not own. When a reply never arrives, the action may or may not have happened. Retrying blindly can book two tables or pay twice; giving up can leave a reservation nobody knows about."
    - "A model can propose the steps, but it cannot supply a missing fact. Its plans and claims need checks in code before they reach the world."
scenario:
  title: "Replace a booking without double-booking"
  steps:
    - who: "Request"
      text: "Switch dinner from Italian to German while the Italian table request is still unanswered."
    - who: "Planner"
      text: "The model proposes a plan. Code validates its structure, dates and values against what was actually said, and compiles it."
    - who: "Behavior Tree"
      text: "Runs the lookup of the original request first and blocks the new booking while the old one might still apply."
    - who: "Approval"
      text: "A cancellation fee needs your consent. The plan waits for it without holding a worker."
    - who: "Recovery"
      text: "A worker restarts. Its replacement rebuilds from the record and continues from the same operation keys."
fit:
  yes:
    - "Steps call services that may not answer, and a blind retry could double-book or double-pay."
    - "Some actions need a human decision before they run."
    - "You must show afterwards what happened, what is unknown and why."
  no:
    - "The work is a single, harmless call that can safely run again."
capabilities:
  - name: "Proposals checked by code"
    text: "Schema-enforced model proposals, validated and compiled to a plan with a digest; repair is bounded."
    maturity: goal-orchestration
  - name: "Recorded before dispatch"
    text: "Each external call is recorded under a stable key before it is sent; a lost reply becomes UNKNOWN."
    maturity: durable-engine
  - name: "Waiting is work"
    text: "Approvals and inputs are recorded waits with an expiry, so a restart does not lose them."
    maturity: approvals
  - name: "Tools as managed resources"
    text: "Capabilities and MCP tools declared, versioned and rolled out like agents."
    maturity: capability-resources
architecture:
  text: "The engine claims a run with a fence epoch and a lease, commits each decision only if nothing changed underneath it, and resolves uncertain outcomes through the provider's lookup."
  links:
    - { label: "Execution model", url: "docs/concepts/execution-model/" }
    - { label: "Commands and receipts", url: "docs/concepts/commands-and-receipts/" }
    - { label: "Goals and planning", url: "docs/concepts/goals-and-planning/" }
next:
  label: "Read the execution model"
  url: "docs/concepts/execution-model/"
  text: "How operations, fencing and unknown outcomes work, and what is not guaranteed."
related: [persistent-assistants, agent-platforms]
---
