# IMS signaling lab

The calls that the Go tests in [`ims/lab`](../../../ims/lab/calls_test.go) place, and the SIPp files that say what each phone does. The [lab README](../../../deploy/ims-lab/README.md) says how to start the lab, run the tests and read their results, and how to run a [spoken call](../../../deploy/ims-lab/README.md#spoken-call). The rules of the checks have tests that need no Docker: `go test ./ims/lab`.

The lab runs the product command `cmd/robotelos-ims-as` as the Application Server (AS).

The caller uses the Service-Route returned by registration. The registered callee listens for the P-CSCF's downstream TCP leg.

## Calls that are refused as busy

The callee sends a busy response (486) and receives an ACK. In every case the callee must receive the INVITE with the Call-ID of this call. What else shows that the case is right differs:

| Case | Proof |
| --- | --- |
| A call by the subscriber, a call to the subscriber | The INVITE at the callee has the `Via` entry of the AS. `/metrics` counts forwarded call setups in the right direction only, and an answer that came back through the AS. |
| No rule matches | The INVITE has no `Via` entry of the AS, and the AS counted no call setup. |
| The AS is stopped | The INVITE has no `Via` entry of the AS. A packet capture in the container `runner` shows the INVITE that the S-CSCF sent to the address of the AS. The capture needs `CAP_NET_RAW`, which the Compose file grants. |
| The AS answers 500, because it runs under a wrong name | The INVITE has no `Via` entry of the AS. `/metrics` counts the 500 and the ACK of the core for it, and no forwarded call setup. |

In every case the phone is called only once. The lab sees a second call until one second after the first one ended.

## Calls that ring

These cases run after the ones above, with an AS of their own. SIPp waits a limited time for every expected message and fails when one is missing or another one comes. Only the open case has messages that may be missing.

| Case | Proof |
| --- | --- |
| Answered call by the subscriber, the caller hangs up, and then the same with the callee | Both phones complete the call: 180, 200, ACK, BYE and its 200. The AS counted the INVITE in the right direction and its answers, and nothing else: no ACK, no BYE, no dropped message. The callee received one INVITE, with one `Via` entry of the AS. The ACK and the BYE have none at the phone that receives them. |
| Answered call to the subscriber, with both ends | The same for the other direction. |
| Answered call between two subscribers, the caller hangs up | The same, but the AS counted the INVITE in both directions. The callee still received only one INVITE. It has two `Via` entries of the AS with different branches. |
| The caller cancels while it rings | The callee received the CANCEL and answered 487, and the caller received 487. Until the final answer the AS is on the way of the call. So it counted the INVITE, the CANCEL, their answers and the ACK of the 487, and nothing else. |
| The callee answers 503 | **Open:** recorded, neither passed nor failed. |

When the AS counted no INVITE, an answered or cancelled call fails with "the proof is missing". The numbers do not decide, only which counters rose, because a repeat over UDP raises a counter too.

A complete run has 20 cases: 18 must pass and two are open. The lines of the open ones start with `OPEN`. The one of this case says how many INVITEs the callee received, which of them came through the AS, the status that the caller received, and what the AS counted. In the runs of 2026-12-17 the callee received two INVITEs, the second one without the AS, and the caller received 500: the configuration of the S-CSCF takes a 5xx that comes back through the AS for a failure of the AS. By 3GPP TS 24.229 (5.4.3.2) it may do that only while the AS has not sent the call back. So this is a fault of the lab core and says nothing about another core. The lab does not correct it. The case fails only when it is no evidence: no INVITE came through the AS, the AS ended, or the caller received no 408, 500, 502, 503 or 504.

The phones offer and accept PCMU audio but send none. The lab does not compare the headers before and after the AS (robotelos/robotelos#623).

## The Application Server fails

A call must reach the phone also when our server does not work. The table above has the first two cases, a stopped AS and an AS that answers 500, for a call *by* the subscriber. These cases add the rest. The calls end as busy.

| Case | Proof |
| --- | --- |
| The AS answers 500 to a call to the subscriber | As above, but the 500 counts for the direction terminating. |
| The AS is stopped, call to the subscriber | As above: the capture shows the INVITE of this call. |
| The AS is paused, call by the subscriber and call to the subscriber | The process gets SIGSTOP, so its port stays open and nobody answers. To the core, an overloaded AS looks like this. The capture shows the INVITE of this call. A paused AS counts nothing, so there is no other proof. At the end it must still be the same process in the state "stopped". Then it is killed. It never runs again, because it would pass on the old INVITE late. |
| Control: the AS is stopped, and the filter rule of the person called says that the call ends (DefaultHandling 1) | The check of the cases above must fail here, and its error must name the call. The caller must receive 555, the answer of this core for such a rule. So this shows that the check notices a phone that was not reached. The capture shows that the core asked the AS. |
| The AS is killed and started again while the phone rings | **Open:** recorded, neither passed nor failed. |

When a call fails, the error names the case and the start of its Call-ID, and says whether the phone was reached and what the caller received.

In the open case the phone rings for 8 seconds. After the 180 has reached the caller, the lab kills the AS with SIGKILL and starts a new one. The line says whether the call was connected, what the caller received, and what the new process counted. In all three runs of 2026-12-17 the call was connected through the new process: the caller received 200, and the callee received ACK and BYE. The new process was ready 0.1 s after the kill, and it passed the 200 on without ever having seen the INVITE. This says nothing about an AS that is away when the phone answers, or that comes back under another address. The case fails only when it is no evidence: the first process did not pass the INVITE on, the phone did not ring before the kill, the phone never answered, or the new process was not ready before the answer.

## A second service after ours

An operator can send one call to several services, one after the other. Our server must hand the call back, so that the next one still gets it. The service `downstream` of the lab plays the next one. These cases run last, with an AS of their own. The calls end as busy.

The subscriber `chained` has two filter rules for calls by it and two for calls to it: our AS with the priorities 0 and 2, and the next service with 1 and 3. The lower number is asked first, and no priority occurs twice, as 3GPP TS 29.228 (B.2.2) requires. The rule of the next service stands first in the profile, so the order comes from the priorities. The subscriber `downstream-only` has a rule for the next service for calls by it, and one for our AS for calls to it.

| Case | Proof |
| --- | --- |
| A call by `chained`, a call to `chained` | The INVITE at the callee has the marker of the next service once, and one `Via` entry of each of the two. The entry of the next service is the newer one, so it got the call after our AS. `/metrics` counts as for a call through our AS alone. |
| A call by `downstream-only` | The INVITE has the marker and the `Via` entry of the next service and none of our AS, and the AS counted no call setup. |
| Control: the two calls through our AS at the start of the run, by subscribers without a rule for the next service | The check of the chain must fail with "the next service did not get the call". |
| Control: the call by `chained`, checked as if our AS had no part | The check must fail, because our AS is on the way. |

The controls make no call of their own. They show that the check notices a chain that ends after our server.

The lines that start with `Recorded, not judged` list the `Via` entries of the INVITE at the phone and count its `P-Served-User` headers. In the runs of 2026-12-17 there were two of them after two services: this core adds one each time that it asks a service, and keeps the earlier one. In these calls our AS was asked first and saw one header. It sees two when both people have a rule for it, as in the call from `originating` to `terminating`, and it passes that call on.

How the chain continues on this core: the S-CSCF puts two `Route` entries on the call, first the service and then itself. The second one has the fixed user part `iscmark`, and its parameters keep the position: `s` is the number of the next rule to look at, `h` the handling when the service fails, `d` the direction and `a` the subscriber. A service removes its own entry and leaves the other one alone. When the call comes back with it, the core goes on at rule `s`. On 2026-12-17 a packet trace showed this in both directions: our AS sent the second entry back exactly as it got it. The trace was taken by hand and is not part of the tests.

This shows our lab core with one release of Kamailio and a next service that we wrote for the test. It says nothing about the core or the services of an operator. Not tested: more than two services, a failure of one of the two, an answered call, and a call where both people have such a chain.

## Registration event over UDP

[uac-reg-event.xml](uac-reg-event.xml) is a phone that speaks only UDP. After its registration it subscribes to its own registration event and answers the first NOTIFY with 200. The test `TestRegistrationEventOverUDP` passes when no process listens on TCP at the phone address (a weak look; the evidence is the NOTIFY over UDP and the negative control), the SUBSCRIBE received 200, and the first NOTIFY came over UDP, is larger than the 1300 bytes at which the P-CSCF switches requests to TCP, and names the identity of the phone as active. The [lab README](../../../deploy/ims-lab/README.md#large-requests-to-a-udp-only-phone-p-cscf) says what the lab changes in the P-CSCF for this, and what stays open (robotelos/robotelos#759). It is no case of the result file.

## Rules

The rules are in [`ims/lab`](../../../ims/lab), each with its tests. The order of the cases is in [layout.go](../../../ims/lab/layout.go). What a run writes into its [result file](../../../deploy/ims-lab/README.md#grade-a-run) is in [results.go](../../../ims/lab/results.go). [telephony-run.json](telephony-run.json) is the file of a complete run with invented commits and digests. A test makes exactly this file: `go test ./ims/lab -update` writes it again. Another test compares it with the [catalog](../../../ims/compat/catalog/catalog.json). So a new case needs a change in the order, in this file and in the catalog. The pinned configuration of the S-CSCF does not continue a call by itself when the AS fails. The [lab README](../../../deploy/ims-lab/README.md#what-the-lab-changes-in-the-core) says what the lab changes there.

Qualification of the Robotelos AS, conference control, decoded media, the second IMS core and operator acceptance is tracked in [Epic #449](https://github.com/robotelos/robotelos/issues/449).
