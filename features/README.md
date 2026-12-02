# Robotelos Go feature plans

This folder contains implementation plans for the greenfield Go prototype. The plans reuse Robotelos's product contracts and acceptance scenarios while adapting implementation details to Go and the selected infrastructure.

## Active feature

- [Durable execution and Substrate provider slice](durable-substrate-slice.md): settle execution identity, the Robotelos executor protocol, durability ownership, and a restartable single-operation execution before expanding into a user-facing Goal/Task flow.

## Planning rules

- Product invariants and acceptance behavior from the predecessor's `docs/robotelos-target` are reusable inputs.
- TypeScript package structure, runtime APIs, completed-task status, and legacy migration/backward-compatibility work are not Go requirements.
- Substrate owns sandbox actor placement and suspend/resume. Robotelos owns Goals, Tasks, AgentExecutions, authorization, interaction history, effects, and customer-visible outcomes.
- AX is a reference for declarative resources, operator workflow, and Substrate integration patterns. AX resources and lifecycle are not Robotelos's domain model.
- A feature is complete only when its stated evidence is demonstrated at the relevant boundary. A fake provider test does not establish real Substrate recovery.

