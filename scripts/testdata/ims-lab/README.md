# IMS signaling lab

The workflow starts a disposable Kamailio and PyHSS network at the revision pinned in the bootstrap runner. It exercises synthetic subscribers only. PyHSS provisioning and SIP sockets remain on the Compose network.

## Run the registration checks

Use Linux x86-64 with Docker Compose, Bash, Git, curl and sha256sum. The runner downloads the pinned upstream SIPp release and verifies its SHA-256 digest.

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

## Run a spoken call

The mode `speech` adds an Asterisk as the room of the call, and two simulated phones (`voice/cmd/phone-caller`). Both phones call the room through the P-CSCF, the S-CSCF and the AS. The lab then stays up until you stop it with Ctrl-C, and the scenario runner drives it. You need two more services on this machine: a speech server with the API of OpenAI (such as Speaches) on port 8000, and a Robotelos agent on port 8787.

Choose a token for the phones, for example with `openssl rand -hex 16`, and set it as `ROBOTELOS_PHONE_TOKEN` and `ROBOTELOS_E2E_CALLER_TOKEN`. Then start the lab:

```sh
CGO_ENABLED=0 go build -o "$build_dir/phone-caller" ./voice/cmd/phone-caller
ROBOTELOS_IMS_AS_BINARY="$build_dir/robotelos-ims-as" ROBOTELOS_PHONE_CALLER_BINARY="$build_dir/phone-caller" \
  bash scripts/test-ims-core-bootstrap.sh speech
```

When it prints `Spoken calls ready`, run the specs in another shell, with the token of the agent in `ROBOTELOS_E2E_TOKEN`:

```sh
go run ./runtime/cmd/robotelos-e2e --url ws://127.0.0.1:8787/v1/ws --transport ws --agent concierge --profile live \
  --specs runtime/internal/evalkit/e2e/testdata/phone --language en --listen 25s \
  --channel voice --caller-url http://127.0.0.1:8095 --voice-robotelos-url ws://host.docker.internal:8787/v1/ws \
  --effects-url http://127.0.0.1:8793 --inspect-url http://127.0.0.1:8787
```

When you stop the lab, it copies the recordings and the logs to `ROBOTELOS_PHONE_RESULTS` (default: a new directory below `/tmp`) and prints the directory. While it runs, they are in the PyHSS container in `/tmp/robotelos-recordings`. Each call has its own directory. `call.wav` is the whole call, `alice.wav` and `bob.wav` have what each phone sent (left) and heard (right), and `call.json` has the steps with their times. `call.json` is written last.

The addresses can be changed with `ROBOTELOS_PHONE_SPEACHES_URL`, `ROBOTELOS_PHONE_ALLOWED_URL` and `ROBOTELOS_PHONE_PORT`. The registrations last for one hour, so start the lab again after that.

What such a run shows, and what it does not:

- The signaling of both calls passes the core and the AS. The audio goes directly between the phones and Asterisk, not through a media function of the core.
- The room is an Asterisk that SIPp registered as a subscriber. It is not a conference service of an operator.
- The lab program sets the consent of both people. Nothing recognizes it from their words.
- The caller service checks by sound level that both phones heard the notice, not by its words.
- `call.wav` is put together from the packets of the phones by their time of arrival.

CI does not run this mode: it needs real speech models and a real agent.

Qualification of the Robotelos AS, conference control, decoded media, the second IMS core and operator acceptance is tracked in [Epic #449](https://github.com/robotelos/robotelos/issues/449).
