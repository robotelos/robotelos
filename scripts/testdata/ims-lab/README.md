# IMS signaling lab

The cases of the proof `isc`. The [lab README](../../../deploy/ims-lab/README.md) says how to start the lab, run a proof and read its results, and how to run a [spoken call](../../../deploy/ims-lab/README.md#spoken-call). The rules of the proof have tests that need no Docker:

```sh
python3 -B scripts/robotelos_ims_lab_proof_test.py
```

The lab runs the product command `cmd/robotelos-ims-as` as the Application Server (AS).

The caller uses the Service-Route returned by registration. The registered callee listens for the P-CSCF's downstream TCP leg, sends a busy response and receives an ACK. In every case the callee must receive the INVITE with the Call-ID of this call. The rest of the proof differs:

| Case | Proof |
| --- | --- |
| A call by the subscriber, a call to the subscriber | The INVITE at the callee has the `Via` entry of the AS. `/metrics` counts forwarded call setups in the right direction only, and an answer that came back through the AS. |
| No rule matches | The INVITE has no `Via` entry of the AS, and the AS counted no call setup. |
| The AS is stopped | The INVITE has no `Via` entry of the AS. A packet capture in the container `runner` shows the INVITE that the S-CSCF sent to the address of the AS. The capture needs `CAP_NET_RAW`, which the Compose file grants. |
| The AS answers 500, because it runs under a wrong name | The INVITE has no `Via` entry of the AS. `/metrics` counts the 500 and the ACK of the core for it, and no forwarded call setup. |

The rules are in [robotelos_ims_lab_proof.py](../../robotelos_ims_lab_proof.py). The lab arms the pinned S-CSCF’s originating failure route before sending the ISC request, and begins a fresh branch to the callee after the iFC permits continuation. The test checks signaling through the INVITE transaction (486 Busy); no established dialog yet.

Qualification of the Robotelos AS, conference control, decoded media, the second IMS core and operator acceptance is tracked in [Epic #449](https://github.com/robotelos/robotelos/issues/449).
