# Deployment units: proposal

> Status: HISTORICAL (superseded by docs/adr/0011-two-servers-control-and-data-plane.md) | 2026-11-25 | Superseded in part, by its own status line: two servers with roles, not four units. Kept for the reasoning; path pinned by `runtime/dataplane/gateway/config.go`.

Status: **proposal** of 2026-11-12, **superseded in part by [ADR 0011](../adr/0011-two-servers-control-and-data-plane.md)** (2026-11-16): there are two servers, the control plane and the data plane, and the gateway and the engine are roles of the data plane binary, not units of their own. The text below is the reasoning and is kept; where it says four units, read two servers with the roles it names. It answers one question: what are the processes we deploy, and what do we call them?

## The problem with "control plane" and "data plane"

They name two **concerns** from the PRD (section 5): who may do what and what is defined, versus advancing accepted work. They are not a good
description of **processes**. Today `controlplane` is an HTTP shell with health checks, and `dataplane` polls a dispatch outbox. A client chat
service, which the PRD calls a *channel*, fits neither name well, and long-lived connections scale and fail differently from both.

A deployment unit should be named for what it is responsible for and chosen by four questions: does it scale differently, does it hold
different credentials (trust), does it fail independently, does it release on its own cadence?

## Proposed units

| Unit | Responsibility | Scales with | Trust |
|---|---|---|---|
| `control` | Definitions, versions, deployments, policy, admission, identity and principals; the management API that operators, CI and admin tools call. Today's `controlplane`. | Management traffic (low) | Issues and verifies identity |
| `gateway` | Everything a client or channel connects to: the conversation protocol over WebSocket, gRPC and SSE now; webhook, WhatsApp, Teams and telephony gateways later. | Open connections | Verifies identity, never holds effect credentials |
| `engine` | Progression of executions: claim with fence, decide, Operation ledger, Broker (single door for effects), harness lifecycle and the Substrate host adapter. Today's `dataplane`. | Active executions | Holds effect credentials (the Broker) |
| `harness` | One bounded step of one execution, inside a Substrate actor or a pod. Not a long-lived service. | Per run | Sandboxed, no authority |
| `migrate` | Database migrations. | Run once | Schema owner |

"Control plane" and "data plane" stay as concepts in the PRD: `control` is the control-plane concern, `engine` and `gateway` are data-plane
concerns. The rename changes process and image names, not the product model.

## Control and gateway: how they differ

Both expose network interfaces, which is why `api` was a poor name for one of them (it was dropped). They differ in what they serve:

| | `control` | `gateway` |
|---|---|---|
| Question it answers | What exists and who may do what | Who is talking to which agent right now |
| Owns | Agent definitions and versions, deployments, policy, principals | Open connections and the conversation protocol (journal, cursors, receipts) |
| Caller | Operators, CI, admin tools, other roles | End-user clients and external channels (WhatsApp, Teams, phone) |
| Interaction | Request and response, CRUD, low traffic | Long-lived streams, per-conversation ordering, fan-out |
| Scales with | Management traffic | Number of open connections |
| Failure | A slow or down control role blocks publishing and admission | A down gateway disconnects users; the conversation and the work continue |

The gateway never decides policy; it asks the control role (or a token it issued) who the caller is. The control role never holds a client connection.

## One binary, several roles

Ship **one binary with roles** (`robotelos serve --role=control,gateway,engine`), with the roles selectable per deployment. This is a common pattern for
platforms that must run both as one process for development and as several deployments in production.

- Development and small installations: one process, all roles, one database.
- Production: separate Deployments per role from the same image, so the gateway scales on connections and the engine on executions.
- The roles are packages in `runtime/`; a role talks to the others through the database and versioned contracts, never through in-process shortcuts
  that would break when the roles are split.

Split a role into its own deployment only when one of the four questions above says so. Do not split in advance.

## What this changes in the repository

- Built as decided in ADR 0011: `cmd/robotelos-control-plane` is the control plane server (roles `accounts` and `executions`), `cmd/robotelos-data-plane` the data plane server (roles `gateway` and `engine`), `cmd/robotelos-migrate` (moved from `runtime/cmd/migrate` on 2026-12-07) stays, and the
  gateway is a role of the data plane (see `deploy/gateway/README.md`).
- One `cmd/robotelos` entry point (or a thin `cmd` per role while the binary is being introduced) and one image.
- `harness` stays a separate binary and image because it runs in a different place and under a different trust level.
- The development server `protocol/cmd/robotelos-protocol-server` was removed; `robotelos dev up` runs the gateway on PostgreSQL (ADR 0011).

## Open

- Whether `engine` should be split into engine and Broker for trust reasons. ADR 0002 makes the Broker the single door for effects, which is a
  trust boundary, so a separate Broker unit is plausible later.
- Whether the management API and the identity issuer stay in one role.
- Names are a proposal. `gateway` is the least certain, because "gateway" is overloaded in this ecosystem (for example the Substrate network
  gateway); `channels` or `connect` are alternatives.
