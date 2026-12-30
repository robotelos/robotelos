---
title: "Glossary"
description: "Terms used across Robotelos, its protocol and its documentation."
weight: 8
---

**Actor.** A stateful workload hosted by Agent Substrate. Not a Robotelos execution or effect identity.

**Agent.** The code that proposes what to do next: replies, tool requests and approval requests. Its output is a proposal, not a decision.

**AgentExecution.** Robotelos's logical run of an agent for a task. Owned by Robotelos, not by the execution host.

**Approval.** An obligation that asks a responder to allow an operation. Bound to a digest.

**Attempt.** One try at an execution, fenced so that an older attempt cannot commit over a newer one.

**Command.** A client's request to change a conversation. Carries a `command_id` and gets a receipt.

**Conversation.** An ordered journal of events between participants.

**Digest.** A hash that binds an approval to the exact operation it approves.

**Effect.** A change made outside Robotelos's own state, such as a call to an external system. Recorded with its intent before it is dispatched.

**Event.** An entry in a conversation's journal. Timeline events are kept in order; state events describe the current state of something.

**Execution host.** The compute and isolation that runs agent work. Agent Substrate is one implementation.

**Fencing.** Rejecting work from an attempt or epoch that is no longer current.

**Gateway.** The conversation protocol server on PostgreSQL, run as one or more replicas.

**Harness.** The per-run component that executes one agent run inside an execution host.

**Obligation.** A state event in a conversation that requires a participant to answer.

**Operation.** One recorded model call or capability call in the operation ledger.

**Participant.** A person or agent taking part in a conversation.

**Principal.** The verified identity that a request or a piece of work acts for, in one account. The gateway makes it from the subject of a checked token.

**Receipt.** The server's answer to a command: its disposition and the positions of the events it produced.

**Surface.** A rendered interface for an obligation, in the A2UI format, with a plain-text fallback.

**Task.** A unit of work that belongs to a goal. Owned by Robotelos.

**UNKNOWN.** The state of an effect whose outcome is not known. Resolved only by evidence.

**View.** A conversation's state, reduced from its events and held by a client.

**Draft.** The one editable copy of an agent. Nothing runs from it; publishing it makes a version.

**Version.** A numbered, frozen copy of an agent's draft, made by publishing. It never changes. Its compiled form is the release, which is part of the version.

**Rollout (also called a deployment).** The resource that says which version of an agent an environment runs, with a generation that counts every change and a status that shows how far the fleets have got.

**Promotion.** The record Robotelos creates when a rollout is applied to a gated environment such as production. It waits for approval and changes nothing until approved.

## Next steps

- [Concepts](/docs/concepts/)
- [Specification](/docs/specification/)
