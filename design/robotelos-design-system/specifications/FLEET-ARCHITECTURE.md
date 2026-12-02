# Control plane and fleet architecture — proposed marketing specification

## Headline
Define centrally. Reconcile locally.

## Supporting copy
Manage agent definitions, versions and deployment intent through a declarative control plane. Fleet Agents connect to the control plane, reconcile assigned desired state within each fleet and report observed status. Runtime workers serve interactions and execute AI agents using locally applied configuration. The management channel is separate from the live data-plane request path.

## Responsibilities
| Component | Responsibility |
|---|---|
| Control plane | Management APIs (CLI/UI/MCP), durable desired state, fleet coordination, assignments and observed-state visibility. |
| Fleet Agent | Fleet-side management process; initiates authenticated connectivity, receives or fetches assignments, validates revisions, reconciles local runtime state and reports health/status. Not an AI agent or execution worker. |
| Local configuration | Applied desired-state revision / snapshot, read by runtime components. Exact storage and atomic activation semantics must be verified. |
| Data plane | Interaction, orchestration, durable execution, runtime workers and execution providers. |

## Reconciliation
1. Fleet Agent initiates registration/connectivity.
2. Control plane delivers or exposes assigned desired revision.
3. Fleet Agent validates and persists/stages configuration locally.
4. Fleet Agent reconciles runtime configuration; the runtime activates the applicable revision.
5. Fleet Agent observes actual state and reports applied revision, health and errors.
6. Repeat until desired and observed states converge, following implementation-specific retry and rollout policies.

## Diagram guidance
`platform-architecture` gives the overall control/data plane boundary; `distributed-fleets` shows deployment topology; `fleet-reconciliation` explains the control loop. The fleet-initiated channel is a proposed pull-oriented architecture, not a claim about a specific wire protocol. A loss of control-plane connectivity may permit existing work to continue subject to valid local configuration, credentials, policy and available dependencies. Do not promise disconnected operation, zero downtime, automatic rollback, exactly-once side effects or universal failover without code and test evidence. The sequence is illustrative and is not an API contract. Verify the current implementation before publishing.
