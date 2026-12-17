# IMS signaling lab

The cases of the proof `isc`. The [lab README](../../../deploy/ims-lab/README.md) says how to start the lab, run a proof and read its results, and how to run a [spoken call](../../../deploy/ims-lab/README.md#spoken-call). The rules of the proof have tests that need no Docker:

```sh
python3 -B scripts/robotelos_ims_lab_proof_test.py
```

The lab runs the product command `cmd/robotelos-ims-as` as the Application Server (AS).

The caller uses the Service-Route returned by registration. The registered callee listens for the P-CSCF's downstream TCP leg.

## Calls that are refused as busy

The callee sends a busy response (486) and receives an ACK. In every case the callee must receive the INVITE with the Call-ID of this call. The rest of the proof differs:

| Case | Proof |
| --- | --- |
| A call by the subscriber, a call to the subscriber | The INVITE at the callee has the `Via` entry of the AS. `/metrics` counts forwarded call setups in the right direction only, and an answer that came back through the AS. |
| No rule matches | The INVITE has no `Via` entry of the AS, and the AS counted no call setup. |
| The AS is stopped | The INVITE has no `Via` entry of the AS. A packet capture in the container `runner` shows the INVITE that the S-CSCF sent to the address of the AS. The capture needs `CAP_NET_RAW`, which the Compose file grants. |
| The AS answers 500, because it runs under a wrong name | The INVITE has no `Via` entry of the AS. `/metrics` counts the 500 and the ACK of the core for it, and no forwarded call setup. |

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

The proof has 17 results that must pass and one that is open. The line of the open one starts with `OPEN`. It says how many INVITEs the callee received, which of them came through the AS, the status that the caller received, and what the AS counted. In the runs of 2026-12-17 the callee received two INVITEs, the second one without the AS, and the caller received 500: the configuration of the S-CSCF takes a 5xx that comes back through the AS for a failure of the AS. By 3GPP TS 24.229 (5.4.3.2) it may do that only while the AS has not sent the call back. So this is a fault of the lab core and says nothing about another core. The lab does not correct it. The case fails only when it is no evidence: no INVITE came through the AS, the AS ended, or the caller received no 408, 500, 502, 503 or 504.

The phones offer and accept PCMU audio but send none. The cases do not yet carry the catalog numbers of robotelos/robotelos#620, and the lab does not compare the headers before and after the AS. Both come with the result file (robotelos/robotelos#587, robotelos/robotelos#623).

## Rules

The rules are in [robotelos_ims_lab_proof.py](../../robotelos_ims_lab_proof.py). The lab arms the pinned S-CSCF’s originating failure route before sending the ISC request, and begins a fresh branch to the callee after the iFC permits continuation.

Qualification of the Robotelos AS, conference control, decoded media, the second IMS core and operator acceptance is tracked in [Epic #449](https://github.com/robotelos/robotelos/issues/449).
