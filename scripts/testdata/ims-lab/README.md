# IMS signaling lab

The workflow starts the disposable [Compose-first Kamailio and PyHSS lab](../../../deploy/ims-lab/README.md). Upstream source and build inputs are pinned in its Compose and Dockerfile; the compatibility wrapper selects the test mode. It exercises synthetic subscribers only. PyHSS provisioning and SIP sockets remain on the Compose network.

## Run the registration checks

Use Linux x86-64 with Docker Compose, Bash, Git, curl and sha256sum. The lab image downloads the pinned upstream SIPp release at build time and verifies its SHA-256 digest. Use the Compose README to keep the environment running for debugging. The wrapper below still runs and cleans up a fresh lab per invocation.

```sh
bash scripts/test-ims-core-bootstrap.sh config
bash scripts/test-ims-core-bootstrap.sh cx
bash scripts/test-ims-core-bootstrap.sh register
bash scripts/test-ims-core-bootstrap.sh access
```

- `cx` validates the generated subscriber profiles and the Cx User-Data returned by PyHSS against the pinned Cx XML schema.
- `register` uses the trusted I-CSCF entry point and supplies the visited-network context as a lab access proxy would.
- `access` uses the P-CSCF, which supplies the visited-network context. SIPp answers the AKA challenge, and the fixture checks the serving S-CSCF recorded by PyHSS. The isolated access profile runs with the IPsec and bearer-policy features disabled.

## Run ISC service-chain verification

The lab runs the product command `cmd/robotelos-ims-as` as the Application Server (AS), as [the workflow](../../../.github/workflows/ims-core-lab.yml) does:

```sh
python3 -B scripts/robotelos_ims_lab_proof_test.py
build_dir=$(mktemp -d)
CGO_ENABLED=0 go build -o "$build_dir/robotelos-ims-as" ./cmd/robotelos-ims-as
ROBOTELOS_IMS_AS_BINARY="$build_dir/robotelos-ims-as" bash scripts/test-ims-core-bootstrap.sh isc
```

The caller uses the Service-Route returned by registration. The registered callee listens for the P-CSCF's downstream TCP leg, sends a busy response and receives an ACK. In every case the callee must receive the INVITE with the Call-ID of this call. The rest of the proof differs:

| Case | Proof |
| --- | --- |
| A call by the subscriber, a call to the subscriber | The INVITE at the callee has the `Via` entry of the AS. `/metrics` counts forwarded call setups in the right direction only, and an answer that came back through the AS. |
| No rule matches | The INVITE has no `Via` entry of the AS, and the AS counted no call setup. |
| The AS is stopped | The INVITE has no `Via` entry of the AS. A packet capture in the AS container shows the INVITE that the S-CSCF sent to it. The capture needs `CAP_NET_RAW`, which Docker grants by default. |
| The AS answers 500, because it runs under a wrong name | The INVITE has no `Via` entry of the AS. `/metrics` counts the 500 and the ACK of the core for it, and no forwarded call setup. |

The rules are in [robotelos_ims_lab_proof.py](../../robotelos_ims_lab_proof.py). The lab arms the pinned S-CSCF’s originating failure route before sending the ISC request, and begins a fresh branch to the callee after the iFC permits continuation. The test checks signaling through the INVITE transaction (486 Busy); no established dialog yet.

Qualification of the Robotelos AS, conference control, decoded media, the second IMS core and operator acceptance is tracked in [Epic #449](https://github.com/robotelos/robotelos/issues/449).
