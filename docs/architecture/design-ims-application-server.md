<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Design: the IMS Application Server

> Status: PROPOSED (2026-12-16, robotelos/robotelos#542). The owner took the five decisions in section 3 on 2026-12-16. Pull request 1, the command, is built (robotelos/robotelos#617). Pull request 2 makes the lab run the command. The command passed the lab cases in section 2 on one open-source core (2026-12-16 and 2026-12-17). An outage of the AS during an answered call, and later changes of a call, are not tested. Facts about the older code were read from `main` at 5559a347. Items marked UNKNOWN were not verified.

## State boundary clarification — 2026-12-16

D1–D5 remain unchanged. The product AS holds configuration, sockets, readiness/drain and metrics, not per-call transaction/dialog or participation state. Ordinary forwarding must not depend on a database, AI, media backend or participation controller. Trusted network/call owner, not the AS, supplies live membership/generation/lifecycle. Stateful participation and voice are separate: one logical owner per tenant/call/generation, durable PostgreSQL intent and resource receipts, separate ownership and authorization leases, local media affinity and fail-closed gates (robotelos/robotelos#532, robotelos/robotelos#533, robotelos/robotelos#534 and robotelos/robotelos#601). AS replica routing/failover and participation recovery are independently qualified (robotelos/robotelos#614 and robotelos/robotelos#622); deterministic SIP branches alone do not prove network failover. No automatic B2BUA/Record-Route change, no seamless active AI speech migration requirement.

## 1. Why

The IMS core is the operator's call network. For calls of a subscriber with our service, it sends the call setup to an Application Server (AS) and expects it back. This interface is called ISC.

At first a test relay played the AS in the lab ([main.go at 8304dc6a](https://github.com/robotelos/robotelos/blob/8304dc6a89ba84310ce381991137111482a52cd4/scripts/testdata/ims-isc-relay/main.go)). It was not part of the product, so a Gate B result would have proven only the relay. This slice replaces it with a command of the product.

**What this slice does not give:** no assistant joins a call yet. The AS receives a call setup, checks it and hands it back. Inviting the assistant needs the participation controller (robotelos/robotelos#532) and the connection to the mixer (plan item 4.2).

This server does not meet every rule of the standards yet. The [compatibility kit](design-ims-as-compatibility-kit.md#known-deviations-of-the-product) lists what is missing and describes the independent tests.

## 2. What the standard and the lab say

Read in ETSI TS 124 229 V19.7.0 (2026-08), the published form of 3GPP TS 24.229, and in the S-CSCF configuration of the pinned lab core. The S-CSCF is the server of the core that calls the AS.

| Question | Answer | Source |
| --- | --- | --- |
| May an AS only pass calls on? | Yes. "AS acting as a SIP proxy" is a defined role. It removes its own entry from the `Route` header and sends the request on by the next entry. | 5.7.4 |
| When does the core continue the call without the AS? | If the filter rule allows it, and either no SIP response comes within a configured time, or the AS answers 408 or 5xx. A 408 or 5xx counts only if the AS has not yet sent a 1xx answer and has not yet sent the request back. | 5.4.3.2, 5.4.3.3 |
| What does another final answer do, such as 403? | The core passes it to the caller. The call fails. | 5.4.3.2 |
| What does the lab core do? | Its configuration continues on `(408)\|(5..)`. The lab tests an AS that answers 500, is stopped or is paused, for calls by and to our subscriber: the callee is reached in every case, but only with our [changes of the core configuration](../../deploy/ims-lab/README.md#what-the-lab-changes-in-the-core). Without them a call to our subscriber fails. With no answer from the AS the core waits 5 seconds: that is the default of `isc_fr_timeout` in its module `ims_isc`, and the configuration does not set it. `fr_timer` (10 seconds) does not count here. | `kamailio_scscf.cfg` at the pinned revision; `ims_isc_mod.c` and `isc.c` of Kamailio at the pinned commit |
| Does the lab core check that the AS had not yet sent the call back? | The configuration looks only at the status; the module behind it was not read. If the phone of the person called answers 5xx, this core starts the call a second time (seen on 2026-12-17 with 503, in both directions). By the rule above it should not. It is a fault of this configuration, and not specific to our AS. | the same file |
| Must the AS change a charging header? | Yes. It replaces the operator identifiers (`orig-ioi`, `term-ioi`) in `P-Charging-Vector`. See section 6. | 5.7.4 |

### What is tested today

Only these points are tested on an IMS core, with the product command `robotelos-ims-as`. The lab runs one open-source core (Kamailio) and one AS. The first five rows are calls that end with "busy" ([run 49827365092](https://github.com/robotelos/robotelos/actions/runs/49827365092), 2026-12-16). The calls below them ring; they ran on a development machine on 2026-12-17 (robotelos/robotelos#539). The next four rows are the cases of a failing AS, from the same machine and day (robotelos/robotelos#540). The last two rows are calls with a second service, also from there (robotelos/robotelos#603).

| Tested | Result | How it was seen |
| --- | --- | --- |
| A call by our subscriber goes through the AS | passed | The `Via` of the AS is in the call setup that the called phone receives. The AS counted it for this direction only, and an answer came back through it. |
| A call to our subscriber goes through the AS | passed | the same, for the other direction |
| A call where no rule matches (the caller has only the rule for incoming calls, the person called has none) does not reach the AS | passed | No `Via` of the AS, and no request counted |
| A call by our subscriber with the AS process stopped and its host still reachable | passed, with our patch of the core configuration. The whole test call took about 5.2 seconds. | The core's setup for this call was seen on the network, and the called phone was reached. |
| A call by our subscriber that the AS refuses with 500 | passed | The AS counted the 500 and the core's confirmation, and the called phone was reached. |
| Answered calls by and to our subscriber, ended by the caller and by the called phone | passed | Both phones completed the call. The AS counted the INVITE and its answers, and no ACK and no BYE. The ACK and the BYE have no `Via` of the AS. |
| An answered call between two of our subscribers | passed | The AS counted both directions. The called phone received one INVITE, with two `Via` entries of the AS. |
| A call by our subscriber that the caller cancels while it rings | passed | The called phone received the CANCEL, and the caller received 487. |
| A called phone that answers 503 | open | The core called the phone a second time without the AS, and the caller received 500. See the next to last row of the table above. |
| A call to our subscriber that the AS refuses with 500 | passed, with our patch of the core configuration | The AS counted the 500 for this direction and the core's confirmation, and the called phone was reached. |
| A call to our subscriber with the AS process stopped | passed, with our patch. The core waited 5 seconds. | The core's setup for this call was seen on the network, and the called phone was reached. |
| Calls by and to our subscriber while the AS process is paused and its port stays open | passed, with our patch. The core waited 5 seconds. | The same. The process was still paused at the end, and then it was killed. |
| The AS is killed and started again while the phone rings | open | The call was connected: the new process was ready before the phone answered, and it passed the 200 on. The called phone received the ACK and the BYE. |
| Calls by and to our subscriber with a second service after the AS in the filter rules | passed | The call setup at the called phone has the marker of the second service once, and one `Via` of each. The `Via` of the second service is the newer one. The second service is a Kamailio with a configuration of the lab, not the service of an operator. |
| A call by a subscriber whose only rule for it names the second service | passed | Its marker and its `Via` are there, no `Via` of the AS, and no request counted. |

With a deliberate fault the lab fails: once it expected the wrong direction, once the server was not stopped ([run 49830612474](https://github.com/robotelos/robotelos/actions/runs/49830612474)). Before the product existed, a test relay passed the first four cases ([run 49546154296](https://github.com/robotelos/robotelos/actions/runs/49546154296) and three earlier runs).

**Everything else in this document about how the AS, the core or a phone behaves is an expectation** from the standard, the configuration or the source code. It counts as working only after a test of section 7 has shown it.

## 3. Decisions of the owner

Robert Winkler accepted the five recommendations D1 to D5 together on 2026-12-16, in conversation, after seeing a table with question, recommendation and effect. The other options and the detail under each heading, such as names of settings, were not reviewed one by one.

### D1. How does the AS pass calls on?

| Option | Effect |
| --- | --- |
| **A. Without memory (decided).** Each message is checked and forwarded on its own (a stateless proxy, RFC 3261 section 16.11). | Small: no timers, no per-call memory, no cleanup of late or forked answers. If the process restarts while a phone rings, the new process should handle the answer in the same way (tested in pull request 1). It cannot act on its own later in the setup, for example end a ringing call. |
| B. With memory for each call setup (a transaction-stateful proxy, sipgo client and server). | The AS could wait for a decision or end a ringing call. It needs timers, CANCEL handling and the cleanup for late and forked answers that [ADR 0051](../adr/0051-sipgo-as-the-sip-library.md) lists. A restart loses the calls that are ringing. |
| C. In the middle of the call (B2BUA). | Excluded by [ADR 0048](../adr/0048-ims-assistant-participation-and-call-control.md) for the first topology. |

A is enough because the assistant joins an established call through the mixer, not during setup. If a later feature needs B, only the adapter package changes.

### D2. Does the AS stay on the path after the call is answered?

**Decided: no.** The AS does not add itself to `Record-Route`. After the answer, the ACK, later changes and the hang-up should not pass through it. An outage of the AS should then not affect a call that is already running. The [lab](../../scripts/testdata/ims-lab/README.md#calls-that-ring) shows for its core that the ACK and the hang-up do not reach the AS, from either side. It has not tested an outage during a call, nor a later change of the call.

The price: the AS does not see the hang-up. The participation controller must learn it from the element that carries the audio (the mixer in the lab) or from another trusted source in the network. That fits ADR 0048, where that element owns the running call, but it makes a trusted hang-up signal mandatory for robotelos/robotelos#532 and plan item 4.2.

### D3. Where does the participation controller run?

**Decided: in another process.** The AS is on the path of every call setup of a subscriber, so it stays small and has no access to the mixer, audio, models or the database. A fault in the assistant should then not stop phone calls. It is a process of its own, not the voice gateway (decided on 2026-12-21, see [the participation controller](design-participation-controller.md), E1; not built yet).

### D4. How far do we trust the connection to the core?

The lab core uses plain UDP. There the AS can only check the sender's IP address, and a sender can forge that address.

**Decided:**

- This slice supports only UDP. The command refuses to start until the operator confirms with a separate setting that the network is isolated (`ROBOTELOS_IMS_AS_INSECURE_UDP=true`, like `ROBOTELOS_VOICE_GATEWAY_INSECURE`).
- The AS sends only to the configured core, never to an address from the message. So nobody can use it to reach other systems.
- A risk remains: a forged call setup would reach the core from the address of our AS, and a core may trust that address. The AS cannot detect this over plain UDP. Only the isolated network prevents it.
- What the AS learns over plain UDP, for example who is in the call, must not count as proof for admitting the assistant outside the lab. That needs an authenticated connection (TLS with certificates on both sides, or IPsec run by the operator). It is a separate issue and a condition for an operator pilot.

### D5. What happens to a call when our AS has a problem?

| Option | Effect |
| --- | --- |
| **A. The call goes on without our service (decided).** The AS answers 500, and the core is expected to skip it (not tested). | People should still be able to phone. The assistant is not available for that call. This needs a filter rule of the operator that allows it. |
| B. The call is refused. | No call without our service. This would fit a service that must check every call, such as a block list. Ours does not. If the AS is down, the operator's rule decides anyway. |

A stays safe, because the AS only passes calls on. Admitting the assistant is a separate check that refuses in case of doubt (robotelos/robotelos#532).

### Two additions accepted on 2026-12-16

The owner accepted both after a comparison with the public documentation of two other products, Rhino TAS and HCLTech TAS. Neither is tested.

1. **The AS answers status requests (OPTIONS).** A core that sends them can notice a stopped server before a call does. Whether it then avoids that server depends on the core.
2. **Several servers may share one address.** We expect that any of them can then handle the answer to a ringing call. This needs a setup by the operator, described in section 5, and we expect no extra code.

## 4. Behavior

**Accept.** The AS accepts a packet only from the IP address of a configured core server. It looks at the IP address, not the port. An IPv4 address in IPv6 form counts as the same address. It drops any other packet before parsing it, counts it, and sends no answer. "Rejects" in the issue means this: an answer would go to a possibly forged address.

**Check the text.** We send the received text on, so the core must read in it what we read. The AS drops a message from a trusted core server as malformed, counts it and sends no answer, if one of these rules is broken:

- The start line and the headers end their lines with CR LF. They hold no other control character except TAB. The body is not checked.
- A request line is exactly `METHOD SP URI SP SIP/2.0` in ASCII. The method is compared byte for byte, so `ack` is not ACK. A status line starts with `SIP/2.0 `, three digits and a space.
- A header name is a SIP token. Names of headers, hosts and parameters are compared without regard to the case of ASCII letters only.
- `Max-Forwards`, `Content-Length`, `Call-ID`, `CSeq`, `From` and `To` stand at most once, compact names included.
- The first two entries of the `Via` and `Route` lists are not empty.

Header values may hold UTF-8, and folded header lines are allowed. They are sent on as one line. Bytes after the body are cut. If there is a body without `Content-Length`, the header is added, and its compact name `l` is written out.

**Forward a request.**

1. There must be at least two `Route` entries. The first must be the AS itself, the second the core server that sent the request. Both need the scheme `sip` and the parameter `lr`, UDP or no transport, and no `maddr`. Without a port, the first means 5060 and the second the configured port of the core server. The host of the first entry must equal `ROBOTELOS_IMS_AS_HOST` and its port the port of the listener. The host of the second must equal the `name` of the core server whose IP address sent the packet, or that IP address, and its port the configured port. Both entries must have the form `<sip:user@host:port;parameters>`, where only the host and `lr` are required. A display name, a password, a URI header (`?`), and quotes, `\` or `%` in the parameters are refused. The user part may hold letters, digits and `-_.!~*'()&=+$%`. Other characters that SIP allows there, such as `/`, `?`, `;` and `,`, are refused, and so is an empty value such as `lr=`. `transport` may stand only once, `lr` may repeat. After its `>`, the first entry may have more text, but no quotes, `\` or angle brackets. That text is removed with the entry. What follows the `>` of the second entry, and all further entries, are sent on unchecked. If that text is not a valid parameter, the core may not be able to read the header, as a test with Kamailio 5.6.3 showed.
2. Remove the first entry. Leave the second unchanged, including the token the core uses to recognize the call.
3. Lower `Max-Forwards` by one. Add it with 70 if it is missing. This is checked before the routes.
4. Add a `Via` entry with the configured name and the port of the listener. Its `branch` is computed from the incoming `branch`, so a repeated message, a CANCEL and the ACK of a failed call get the same value, also after a restart. An incoming `Via` entry with spaces around its host or port is dropped, although SIP allows them.
5. Send it back to the configured address of the same core server.

**Forward a response.** There must be at least two `Via` entries, and the first must carry the name and port of the AS. Remove it and send the response back to the core server that sent it. This holds for every status, also 100.

**Answers of our own** (200, 483, 500, 503) go to the configured address of the core server. The tag in `To` is computed from the incoming `branch`, so a repeated request gets the same answer. A `tag=` in quotes or inside the address is not a tag. An ACK never gets an answer. An ACK that has the branch of the request and our computed tag confirms our own answer: the AS counts it and does not send it on. If the request already had a tag in `To`, our answer keeps it, so the AS does not recognize that ACK and handles it like any other.

**Status requests.** An OPTIONS request is meant for the AS itself when it has no `Route` entry except one for the AS, and its request URI has the port of the listener (5060 if absent) and one of these hosts: `ROBOTELOS_IMS_AS_HOST`, the IP address of the listener, or any IP address if the listener uses all addresses (`0.0.0.0` or `[::]`). The AS answers 200, and 503 while it is stopping. This is checked before `Max-Forwards`. Any other OPTIONS request is handled like every request. The sender check comes first, so an unknown sender gets no answer.

**Reading.** One goroutine reads and handles all packets, one after the other, with a buffer of 65535 bytes. There is no goroutine per packet. A closed socket ends the loop. After 10 read errors in a row the command stops with exit status 1.

**When something is wrong** (with D5 option A). The last column is the expected result, unless it says "tested":

| Case | Answer | Result for the call |
| --- | --- | --- |
| Request from a trusted core, but the routes are wrong | 500 | The core continues without us, if its filter rule says so |
| `Max-Forwards` is 0 (a loop) | 483 | The call fails, as the SIP standard requires |
| ACK with wrong routes, or a response whose first `Via` is not the AS | none, counted | none |
| Request without `Via`, or with a `branch` that does not start with `z9hG4bK` | none, counted | The core continues after its wait |
| Message cannot be parsed, or breaks a rule of "Check the text" | none, counted | The core continues after its wait |
| Sending to the core fails | none, counted, because an answer would take the same way | The core repeats the message or continues after its wait |
| AS is down | none | The core continues without us. Tested in both directions: the lab core waits 5 seconds (`isc_fr_timeout`, see section 2). |

**Start and stop.**

- Invalid configuration: exit status 2 before any socket opens. Listener cannot start, or fails later: exit status 1. The supervisor (systemd, Kubernetes) restarts the process.
- `/healthz` and `/readyz` on a separate HTTP address. Ready means that the SIP socket is open.
- On SIGTERM: report not ready, keep forwarding for a configured time, then exit. Safe drain in front of an operator core stays plan item 4.4.

**Logs and metrics.** Counters by result, by direction (originating, terminating) and by SIP method, readable at the health address under `/metrics`. The direction comes from `sescase` in `P-Served-User` (`orig`, `term`), as in the relay. Without it, and for responses, it is `unknown`. The lab uses them to see what reached the AS. No phone numbers, SIP addresses, Call-IDs or message bodies in logs.

## 5. Structure

| Part | Content |
| --- | --- |
| `cmd/robotelos-ims-as` | Entry point only |
| `ims/app` | Configuration, start, stop, health |
| `ims/internal/isc` | The SIP adapter: checks and forwarding. The only package that imports sipgo (ADR 0051, decision 3). With D1 option A it uses only the message package `sipgo/sip` and reads the UDP socket itself. sipgo's transport and transactions stay unused. ADR 0051 expects them from sipgo, so it gets a note about this. |

- New component `ims` in `internal/architecture/components.yaml` with the paths `ims` and `cmd/robotelos-ims-as`. It may import only `internal`, and `otelsetup` if the counters use it.
- A test in `internal/architecture` allows the sipgo import only in `ims/internal/isc`. Lab code under `scripts/testdata` is excepted (ADR 0051).
- `go.mod` gets sipgo v1.7.5, and `github.com/gobwas/ws` v1.5.0 and `github.com/gobwas/httphead` v0.1.0 (both indirect). `github.com/icholy/digest` from the table in ADR 0051 is not needed, because only `sipgo/sip` is imported. The license script, `govulncheck` and `make check` run again, and ADR 0051 records the result.

| Setting | Meaning | Rule |
| --- | --- | --- |
| `ROBOTELOS_IMS_AS_LISTEN` | UDP address | Required. IP address and port, port not 0. |
| `ROBOTELOS_IMS_AS_HOST` | Name under which the core calls the AS | Required. Host name or IP address, without a port. |
| `ROBOTELOS_IMS_AS_PEERS` | Trusted core servers, `name=ip:port`, separated by commas. `name` is the host the core writes in its own `Route` entry. | Required, at least one. IP addresses only, no lookup of names. The same IP address twice is an error. |
| `ROBOTELOS_IMS_AS_INSECURE_UDP` | The operator confirms an isolated network (D4) | Required. Read as in [ADR 0047](../adr/0047-booleans-and-prefixes-from-the-environment.md). Without a value, or with a false or invalid one, the command does not start. |
| `ROBOTELOS_IMS_AS_HEALTH_LISTEN` | HTTP address for health and counters | Default `127.0.0.1:8091`. |
| `ROBOTELOS_IMS_AS_DRAIN` | Time to keep forwarding after SIGTERM | Default 30 seconds, from 0 to 10 minutes. |

CLI, MCP and UI: no change. This is the configuration of a server, not a function for a user. Parity for inviting and dismissing the assistant belongs to robotelos/robotelos#532.

Database: none. The AS starts no external operation, so it has nothing to record in the operation ledger.

### Scale, speed and failure

Nothing in this table is tested, except where it says so.

| Goal | What we expect | Limit, and what is known |
| --- | --- | --- |
| Scale | No memory per call and no shared store. More servers run next to each other under one name, and a core that supports it picks one for each call setup through DNS. Only call setups pass through, no audio and no running calls. | Not shown in the lab. The lab core sets `use_dns_failover`, but `use_dns_cache=off` switches it off again (Kamailio `dns_cache.c`). The lab runs only one AS. |
| Speed | One check in memory per message. No database, no name lookup and no call to another service. | Proposed target: at most 50 ms more setup time at the 95th percentile (QR-031 in the [plan](ims-assistant-implementation-plan.md)). Measured with plan item 6.2. |
| Nothing to lose | The AS stores nothing. The state of a running call is in the phones, the core and the mixer. The record of the assistant's participation belongs in the database of the data plane (robotelos/robotelos#533, not built). | Follows from the design: there is no store. |
| One server fails before it has passed the setup on | A core with failover tries another server. By its source code the lab core does not (not tested, the lab has one AS). It continued without us after 5 seconds. | Tested with one AS, for calls by and to our subscriber. The 5 seconds are the default of `isc_fr_timeout` in the lab core. An operator should set a short time. |
| One server fails while a phone rings | The answer goes to the address of the server that passed the setup on. The phone repeats its final answer (200) for 64 times the timer T1: 32 seconds by the SIP default, 128 seconds with the value TS 24.229 recommends for phones (table 7.7.1). If a server is back at the same address in that time, the call can still be connected. | If not, the call fails. Seen in the lab: a new process at the same address, ready before the phone answered, passed the 200 on, and the call was connected. Not tested: a server that is away when the phone answers. A server at another address takes over only if the core falls back to the name in `Via`. UNKNOWN in the lab. |
| One server fails after the answer | No effect, because the AS has left the path (D2). | Tested in part: in the lab the ACK and the BYE of an answered call do not pass the AS. No server was stopped during a call. |
| Too many calls at once | Packets that the AS cannot read in time are lost. The core repeats them and then continues without us. | Not tested. Limits belong to plan item 6.2. |

An operator runs at least two servers. There are two ways, and neither is tested:

- **Each server has its own fixed address** under one name. The core has to choose another server when one fails.
- **All servers share one address**, for example through a load balancer. `ROBOTELOS_IMS_AS_HOST` is the name of the shared address, and the listener uses the same port as the shared address. Packets from the core must arrive with the core's own address as the sender, or the AS drops them. Packets from the AS must leave with the shared address as the sender, or the answers go to a single server. The load balancer must stop sending to a server whose `/readyz` fails, so `ROBOTELOS_IMS_AS_HEALTH_LISTEN` must be reachable for it. Otherwise the 503 of one stopping server can make the core treat the shared address as down. All servers need the same settings.

The second pull request keeps one server in the lab. Before an operator pilot, the lab runs both ways with two servers and stops one of them: before it passes a call on, while the phone rings, and after the answer.

## 6. Not in this slice

- **Charging header.** The AS passes `P-Charging-Vector` on unchanged, which differs from 5.7.4. The rule is built and tested with synthetic identifiers before Gate B (robotelos/robotelos#616). Real values come from the operator. Answers also need the value from the request, which the AS would have to carry in its own `Via` entry or store. The real values are needed before an operator pilot.
- TCP and TLS to the core. Large messages over UDP can be split or lost; the lab core sends over UDP regardless of size.
- A lab test of status requests. The AS answers them (section 4), but the lab core sends them only to the servers on its dispatcher list, and that list is empty.
- The third-party REGISTER that a core can send to an AS. The filter rules of the lab match only call setups (INVITE), so it does not come. The AS would answer it with 500.
- Emergency calls and disabled subscribers from plan item 4.1. The core decides these by its filter rules. Item 4.1 stays open until the lab shows them.
- A container image and a Helm chart. Gate C needs the image, so it comes before robotelos/robotelos#543.
- The second core (robotelos/robotelos#543).

## 7. Tests and steps

Each test is written first and must fail first.

**Pull request 1, the command:**

- Forwarding: routes, `Via`, `Max-Forwards`; all other headers and the body stay the same, with a message that carries realistic IMS headers.
- The same message through two separate instances gives the same result (restart while ringing). The same for CANCEL and ACK.
- Over real UDP sockets: a call setup and its answer; an untrusted sender gets no answer and nothing is sent on; two core servers do not mix.
- Every row of the table "When something is wrong", except the last. Read and send errors come from a replaced socket.
- Repeated read errors end with status 1. After SIGTERM the AS reports not ready, still forwards, and ends after the configured time.
- A status request gets 200, and 503 while stopping, with the name, the listener's IP address and any IP address on a listener for all addresses. One from an unknown sender gets no answer. One with a further `Route` entry is passed on.
- `/healthz`, `/readyz` and the counters. Logs contain no phone number, address, Call-ID or parser text.
- Only `ims/internal/isc` imports sipgo.
- Missing or invalid settings end with status 2 and open no socket. An occupied port ends with status 1 and readiness is never reported.
- A fuzz test for the packet handler, a benchmark for one message, and a check that no goroutine remains after stop.

**Pull request 2, the lab:**

- The workflow builds `cmd/robotelos-ims-as` from this module and runs it in place of the relay. The relay's Go code is deleted; the SIPp files move.
- The existing cases stay: originating, terminating, not subscribed, AS down.
- New: the AS answers 500 to a call by our subscriber, and the core still connects it. The test starts the AS with a wrong `ROBOTELOS_IMS_AS_HOST`, so every route is refused.

The other lab cases have their own issues (decision T5 of 2026-12-16): robotelos/robotelos#539 for answered calls, two subscribers, a cancelled call and a 5xx answer of the phone; robotelos/robotelos#540 for a call to our subscriber while the AS fails, a paused AS, and a restart while the phone rings. robotelos/robotelos#587 to robotelos/robotelos#591 add the result file, the load tests and the setup time.

The lab needs Linux and Docker and is not part of `make check`. It proves the profile of one open-source core, not an operator's.

**Risks:** the core could read a message in another way than the AS. The AS uses sipgo to parse and writes the received text itself, because sipgo changes headers when it writes. The rules under "Check the text" and for the `Route` entries refuse the ambiguous forms we know; tests and a fuzz test with a second reader cover them. The lab core has read the calls of the [lab cases](../../scripts/testdata/ims-lab/README.md), not the unusual forms. It completes answered and cancelled calls through the AS. When the callee answers 503, it calls the callee a second time without the AS, which is a fault of its configuration (section 2).

## 8. Changes to the issue text

- robotelos/robotelos#531 no longer blocks; ADR 0048 and ADR 0051 are accepted.
- "Rejects" for an untrusted peer means: drops without an answer.
- The lab cases are checked in the lab workflow, not in `make check`.
- Trusted peer, supervision and configuration checks are recorded here, not "already decided".
