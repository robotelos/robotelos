<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Design: the IMS Application Server

> Status: PROPOSED (2026-12-16, robotelos/robotelos#542). Nothing here is built. Section 3 lists the decisions the owner has to take. Facts about the code were read from `main` at 5559a347. Items marked UNKNOWN were not verified.

## 1. Why

The IMS core is the operator's call network. For calls of a subscriber with our service, it sends the call setup to an Application Server (AS) and expects it back. This interface is called ISC.

Today a test relay plays the AS in the lab ([main.go](../../scripts/testdata/ims-isc-relay/main.go)). It is not part of the product, so a Gate B result would prove only the relay. This slice replaces it with a command of the product.

**What this slice does not give:** no assistant joins a call yet. The AS receives a call setup, checks it and hands it back. Inviting the assistant needs the participation controller (robotelos/robotelos#532) and the connection to the mixer (plan item 4.2).

## 2. What the standard and the lab say

Read in ETSI TS 124 229 V19.7.0 (2026-08), the published form of 3GPP TS 24.229, and in the S-CSCF configuration of the pinned lab core. The S-CSCF is the server of the core that calls the AS.

| Question | Answer | Source |
| --- | --- | --- |
| May an AS only pass calls on? | Yes. "AS acting as a SIP proxy" is a defined role. It removes its own entry from the `Route` header and sends the request on by the next entry. | 5.7.4 |
| When does the core continue the call without the AS? | If the filter rule allows it, and either no SIP response comes within a configured time, or the AS answers 408 or 5xx. A 408 or 5xx counts only if the AS has not yet sent a 1xx answer and has not yet sent the request back. | 5.4.3.2, 5.4.3.3 |
| What does another final answer do, such as 403? | The core passes it to the caller. The call fails. | 5.4.3.2 |
| What does the lab core do? | It continues on `(408)\|(5..)`. Without any answer it waits 10 seconds (`fr_timer`). Proven only for a call by our subscriber with the AS down, and only with our patch of the core configuration ([bootstrap script](../../scripts/test-ims-core-bootstrap.sh)). UNKNOWN for a call to our subscriber. | `kamailio_scscf.cfg` at the pinned revision |
| Does the lab core check that the AS had not yet sent the call back? | The configuration looks only at the status; the module behind it was not read. If the phone of the person called answers 5xx, the core may start the call a second time. UNKNOWN, and not specific to our AS. The lab has to show it. | the same file |
| Must the AS change a charging header? | Yes. It replaces the operator identifiers (`orig-ioi`, `term-ioi`) in `P-Charging-Vector`. See section 6. | 5.7.4 |

## 3. Decisions for the owner

### D1. How does the AS pass calls on?

| Option | Effect |
| --- | --- |
| **A. Without memory (recommended).** Each message is checked and forwarded on its own (a stateless proxy, RFC 3261 section 16.11). | Small: no timers, no per-call memory, no cleanup of late or forked answers. If the process restarts while a phone rings, the new process handles the answer in the same way. It cannot act on its own later in the setup, for example end a ringing call. |
| B. With memory for each call setup (a transaction-stateful proxy, sipgo client and server). | The AS could wait for a decision or end a ringing call. It needs timers, CANCEL handling and the cleanup for late and forked answers that [ADR 0051](../adr/0051-sipgo-as-the-sip-library.md) lists. A restart loses the calls that are ringing. |
| C. In the middle of the call (B2BUA). | Excluded by [ADR 0048](../adr/0048-ims-assistant-participation-and-call-control.md) for the first topology. |

A is enough because the assistant joins an established call through the mixer, not during setup. If a later feature needs B, only the adapter package changes.

### D2. Does the AS stay on the path after the call is answered?

**Recommended: no.** The AS does not add itself to `Record-Route`. After the answer, the ACK, later changes and the hang-up do not pass through it. An outage of the AS then cannot affect a call that is already running.

The price: the AS does not see the hang-up. The participation controller must learn it from the mixer. That fits ADR 0048, where the mixer owns the running call, but it makes the mixer's hang-up signal mandatory for robotelos/robotelos#532 and plan item 4.2.

### D3. Where does the participation controller run?

ADR 0048 leaves this open. **Recommended: in another process.** The AS is on the path of every call setup of a subscriber, so it stays small and has no access to the mixer, audio, models or the database. A fault in the assistant cannot stop phone calls. robotelos/robotelos#532 decides which process it is; the voice gateway is the natural candidate, because it already runs the voice session.

### D4. How far do we trust the connection to the core?

The lab core uses plain UDP. There the AS can only check the sender's IP address, and a sender can forge that address.

**Recommended:**

- This slice supports only UDP. The command refuses to start until the operator confirms with a separate setting that the network is isolated (`ROBOTELOS_IMS_AS_INSECURE_UDP=true`, like `ROBOTELOS_VOICE_GATEWAY_INSECURE`).
- The AS sends only to the configured core, never to an address from the message. So nobody can use it to reach other systems.
- A risk remains: a forged call setup would reach the core from the address of our AS, and a core may trust that address. The AS cannot detect this over plain UDP. Only the isolated network prevents it.
- What the AS learns over plain UDP, for example who is in the call, must not count as proof for admitting the assistant outside the lab. That needs an authenticated connection (TLS with certificates on both sides, or IPsec run by the operator). It is a separate issue and a condition for an operator pilot.

### D5. What happens to a call when our AS has a problem?

| Option | Effect |
| --- | --- |
| **A. The call goes on without our service (recommended).** The AS answers 500, and the core skips it. | People can always phone. The assistant is not available for that call. This needs a filter rule of the operator that allows it. |
| B. The call is refused. | No call without our service. This would fit a service that must check every call, such as a block list. Ours does not. If the AS is down, the operator's rule decides anyway. |

A stays safe, because the AS only passes calls on. Admitting the assistant is a separate check that refuses in case of doubt (robotelos/robotelos#532).

## 4. Behavior

**Accept.** The AS reads a packet only from the IP address of a configured core server. It drops any other packet before parsing it, counts it, and sends no answer. "Rejects" in the issue means this: an answer would go to a possibly forged address.

**Forward a request.**

1. The first `Route` entry must be the AS itself. The second must be the core server that sent the request.
2. Remove the first entry. Leave the second unchanged, including the token the core uses to recognize the call.
3. Lower `Max-Forwards` by one. Add it with 70 if it is missing.
4. Add a `Via` entry. Its `branch` is computed from the incoming `branch`, so a repeated message, a CANCEL and the ACK of a failed call get the same value, also after a restart.
5. Send it back to the configured address of the same core server.

**Forward a response.** The first `Via` must be the AS. Remove it and send the response back to the core server that sent it.

**When something is wrong** (with D5 option A):

| Case | Answer | Result for the call |
| --- | --- | --- |
| Request from a trusted core, but the routes are wrong | 500 | The core continues without us, if its filter rule says so |
| `Max-Forwards` is 0 (a loop) | 483 | The call fails, as the SIP standard requires |
| ACK, or a response that does not match | none, counted | none |
| Message cannot be parsed | none, counted | The core continues after its timer |
| Sending to the core fails | none, counted, because an answer would take the same way | The core repeats the message or continues after its timer |
| AS is down | none | The core continues after its timer (10 seconds in the lab) |

**Start and stop.**

- Invalid configuration: exit status 2 before any socket opens. Listener cannot start, or fails later: exit status 1. The supervisor (systemd, Kubernetes) restarts the process.
- `/healthz` and `/readyz` on a separate HTTP address. Ready means that the SIP socket is open.
- On SIGTERM: report not ready, keep forwarding for a configured time, then exit. Safe drain in front of an operator core stays plan item 4.4.

**Logs and metrics.** Counters by result, by direction (originating, terminating) and by SIP method, readable at the health address. The lab uses them to see what reached the AS. No phone numbers, SIP addresses, Call-IDs or message bodies in logs.

## 5. Structure

| Part | Content |
| --- | --- |
| `cmd/robotelos-ims-as` | Entry point only |
| `ims/app` | Configuration, start, stop, health |
| `ims/isc` | The SIP adapter: checks and forwarding. The only package that imports sipgo (ADR 0051, decision 3). With D1 option A it uses only the message package `sipgo/sip` and reads the UDP socket itself. sipgo's transport and transactions stay unused. ADR 0051 expects them from sipgo, so it gets a note about this. |

- New component `ims` in `internal/architecture/components.yaml`. It may import only `internal` and `otelsetup`.
- A test in `internal/architecture` allows the sipgo import only in `ims/isc`.
- `go.mod` gets sipgo v1.7.5 and `github.com/gobwas/ws` v1.5.0. The license script, `govulncheck` and `make check` run again, and ADR 0051 records the result.

| Setting | Meaning |
| --- | --- |
| `ROBOTELOS_IMS_AS_LISTEN` | UDP address, for example `0.0.0.0:5090` |
| `ROBOTELOS_IMS_AS_HOST` | Name under which the core calls the AS |
| `ROBOTELOS_IMS_AS_PEERS` | Trusted core servers, `name=ip:port`, separated by commas. Required. |
| `ROBOTELOS_IMS_AS_INSECURE_UDP` | Must be `true` (D4) |
| `ROBOTELOS_IMS_AS_HEALTH_LISTEN` | HTTP address for health |
| `ROBOTELOS_IMS_AS_DRAIN` | Time to keep forwarding after SIGTERM |

CLI, MCP and UI: no change. This is the configuration of a server, not a function for a user. Parity for inviting and dismissing the assistant belongs to robotelos/robotelos#532.

Database: none. The AS starts no external operation, so it has nothing to record in the operation ledger.

## 6. Not in this slice

- **Charging header.** The AS passes `P-Charging-Vector` on unchanged, which differs from 5.7.4. A correct value needs the identifiers of a real operator. Answers also need the value from the request, which the AS would have to carry in its own `Via` entry or store. Needed before an operator pilot.
- TCP and TLS to the core. Large messages over UDP can be split or lost; the lab core sends over UDP regardless of size.
- Status requests (OPTIONS) that a core can send to check whether the AS is alive. The lab core sends them only to the servers on its dispatcher list, and that list is empty.
- The third-party REGISTER that a core can send to an AS. The filter rules of the lab match only call setups (INVITE), so it does not come. The AS would answer both with 500.
- Emergency calls and disabled subscribers from plan item 4.1. The core decides these by its filter rules. Item 4.1 stays open until the lab shows them.
- A container image and a Helm chart. Gate C needs the image, so it comes before robotelos/robotelos#543.
- The second core (robotelos/robotelos#543).

## 7. Tests and steps

Each test is written first and must fail first.

**Pull request 1, the command:**

- Forwarding: routes, `Via`, `Max-Forwards`; all other headers and the body stay the same, with a message that carries realistic IMS headers.
- The same message through two separate instances gives the same result (restart while ringing). The same for CANCEL and ACK.
- Over real UDP sockets: a call setup and its answer; an untrusted sender gets no answer and nothing is sent on; two core servers do not mix.
- Every row of the table "When something is wrong", except the last.
- Missing or invalid settings end with status 2 and open no socket. An occupied port ends with status 1 and readiness is never reported.
- A fuzz test for the packet handler, a benchmark for one message, and a check that no goroutine remains after stop.

**Pull request 2, the lab:**

- The workflow builds `cmd/robotelos-ims-as` from this module and runs it in place of the relay. The relay's Go code is deleted; the SIPp files move.
- The existing cases stay: originating, terminating, not subscribed, AS down.
- New: an answered call with ACK and hang-up, once by the caller and once by the person called. Today's lab ends every call with "busy". The hang-up must not appear at the AS (D2).
- New: the AS answers 500 to a call by our subscriber, and the core still connects it. The test starts the AS with a wrong `ROBOTELOS_IMS_AS_HOST`, so every route is refused.
- New: a call to our subscriber, once with the 500 answer and once with the AS down. The test records the result, because it is not known yet (section 2).
- New: both people are subscribers, so the AS gets the same call twice.
- New: the caller hangs up while the phone rings (CANCEL).
- New: the phone of the person called answers 5xx. The test records whether the core calls again (section 2).

The lab needs Linux and Docker and is not part of `make check`. It proves the profile of one open-source core, not an operator's.

**Risks:** sipgo writes each message again from its parsed form, so a header it does not know could change; the first test covers this. UNKNOWN: how the pinned core treats an answered call through the AS, because the lab has never run one.

## 8. Changes to the issue text

- robotelos/robotelos#531 no longer blocks; ADR 0048 and ADR 0051 are accepted.
- "Rejects" for an untrusted peer means: drops without an answer.
- The lab cases are checked in the lab workflow, not in `make check`.
- Trusted peer, supervision and configuration checks are recorded here, not "already decided".
