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

Use the revision in [the workflow](../../../.github/workflows/ims-isc-relay.yml) to build the lab relay in a temporary directory. The command below keeps the repository's Go module and dependencies out of the fixture build.

```sh
robotelos=$(pwd)
fixture_dir=$(mktemp -d)
git clone https://github.com/emiago/sipgo.git "$fixture_dir/sipgo"
(
  cd "$fixture_dir/sipgo"
  git checkout --detach 2b7047b9adb800cb5c5dd554144df9adde38f91c
  go get github.com/gobwas/ws@v1.5.0
  mkdir -p cmd/robotelos-isc-relay
  cp "$robotelos"/scripts/testdata/ims-isc-relay/*.go cmd/robotelos-isc-relay/
  go test -race ./cmd/robotelos-isc-relay
  go vet ./cmd/robotelos-isc-relay
  CGO_ENABLED=0 go build -o "$fixture_dir/robotelos-isc-relay" ./cmd/robotelos-isc-relay
)
ROBOTELOS_IMS_AS_BINARY="$fixture_dir/robotelos-isc-relay" bash scripts/test-ims-core-bootstrap.sh isc
```

The relay trusts the configured lab S-CSCF address and consumes its own top Route before returning the SIP request with the continuation Route intact. It forwards the opaque continuation token and leaves dialog ownership with the SIP endpoints. The caller uses the Service-Route returned by registration. The registered callee listens for the P-CSCF's downstream TCP leg, sends a busy response and receives an ACK. The matrix checks originating and terminating invocation, bypass, and configured continuation when the AS is unavailable. The lab arms the pinned S-CSCF’s originating failure route before sending the ISC request, and begins a fresh terminating branch after the iFC permits continuation. The test checks signaling through the INVITE transaction (486 Busy); no established dialog yet.

Qualification of the Robotelos AS, conference control, decoded media, the second IMS core and operator acceptance is tracked in [Epic #449](https://github.com/robotelos/robotelos/issues/449).
