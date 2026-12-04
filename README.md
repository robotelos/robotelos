<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="site/static/design/brand/logo-wordmark-dark.svg">
    <img src="site/static/design/brand/logo-wordmark-light.svg" alt="robotelos" width="260">
  </picture>
  <br>
  <img src="design/robotelos/mascot-source/welcome.png" alt="The Robotelos Gopher waving" width="160">
</p>


# Robotelos


**Engineering purposeful autonomy.**


[![ci](https://github.com/robotelos/robotelos/actions/workflows/ci.yml/badge.svg)](https://github.com/robotelos/robotelos/actions/workflows/ci.yml)
[![codecov](https://codecov.io/gh/robotelos/robotelos/graph/badge.svg)](https://codecov.io/gh/robotelos/robotelos)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/robotelos/robotelos/badge)](https://scorecard.dev/viewer/?uri=github.com/robotelos/robotelos)


Robotelos is an open source **platform**, not an agent SDK or a library. At its core is a **durable engine** that executes agent definitions, the way a workflow engine executes workflow definitions. A definition describes what an agent can do and how it should behave: its capabilities, instructions, and tools. You deploy it, and the engine runs it. Nobody scripts the goals. When a person talks to the agent, the platform infers the goal from their messages, plans the tasks, and works toward it. Work survives failures and resumes instead of starting over.


**The current focus is conversational AI:** agents that people talk to through the interfaces they already use, with the platform keeping those conversations live and the work behind them recoverable.


The platform has two parts:


- The **Control Plane** manages accounts, agents, releases, fleets, and deployments.
- The **Data Plane** handles execution and conversations.


Because the platform owns execution, agent code stays small. You don't write retry loops, state persistence, or a chat backend. The Go SDKs in this repository are one way to author agent definitions for the engine.


The name joins **robotics**, the architectural inspiration, with **telos** (τέλος), the ancient Greek idea of a goal or purpose. Robotics and game development have long used goal management, hierarchical task planning, behavior trees, and durable execution to act reliably. Robotelos applies those ideas to AI systems that pursue a goal, adjust when circumstances change, recover after a failure, and follow through. Intelligence is a capability. Purpose gives it direction.


## Open source, and yours to host


Robotelos is Apache-2.0 software. You can run the whole platform yourself, and an enterprise can host it on its own infrastructure, on premises or in a private cloud, without a vendor-operated service in the path.


- **Your infrastructure.** The Control Plane, the Data Plane and the gateway are Go services. They need PostgreSQL, an OpenID Connect identity provider (the development stack uses Keycloak) and, for hosted execution, a Kubernetes cluster. [`deploy/`](deploy) holds the images, manifests and the Helm chart.
- **Your data.** Accounts, agents, conversations and the execution ledger live in your PostgreSQL databases. The Control Plane and the Data Plane use separate databases, and row level security isolates accounts from each other.
- **Your credentials.** Secrets are references. Values go through a one-time secret intake into your secret store and stay out of releases, logs and browser bundles.
- **Your models and tools.** Model providers and MCP servers are registered per account, so an organization decides which ones its agents may reach.
- **No lock-in.** The contracts are open: the Harness contract (protobuf), the Control API and the Robotelos Conversation Protocol. Execution hosts and transports are replaceable.


Which of this is built today, and which is a plan, is stated on the [status page](https://robotelos.dev/docs/overview/status/).

See the [architecture](https://robotelos.dev/docs/architecture/) and the [status page](https://robotelos.dev/docs/overview/status/) for what is implemented today, the [roadmap](https://robotelos.dev/docs/project/roadmap/) for project direction, and the [GitHub roadmap project](https://github.com/orgs/robotelos/projects/1/views/5) for issue-level planning.


The project is under active development. Some areas are prototypes or plans, and the repository does not yet describe a complete, supported production installation. The [documentation](https://robotelos.dev/docs/) distinguishes implemented behavior from target designs and historical notes.


## What the platform provides


- **Goal driven work.** Goals come from conversations. The system plans tasks and records goals, tasks, runs, operations, capabilities, and effects as structured state.
