# IMS reference lab (Kamailio + PyHSS)

This is the restricted, synthetic IMS signaling profile, not a production IMS or a full VoLTE/VoNR environment. It uses no Open5GS packet core, IPsec, bearer policy or forced RTP relay. Media backends remain a separate qualification profile under [#619](https://github.com/robotelos/robotelos/issues/619) and [#622](https://github.com/robotelos/robotelos/issues/622).

## Start and inspect

Linux x86-64 with Docker Compose v2 (BuildKit named Git contexts) and GitHub access for initial image builds:

```sh
docker compose -f deploy/ims-lab/compose.yaml config --quiet
docker compose -f deploy/ims-lab/compose.yaml build
docker compose -f deploy/ims-lab/compose.yaml up -d --no-build --pull never --wait --wait-timeout 300
docker compose -f deploy/ims-lab/compose.yaml ps
docker compose -f deploy/ims-lab/compose.yaml logs -f scscf
```

Builds happen only at image build time. Compose owns the service definitions, private network, health checks and volumes. No ports are published; upstream database passwords are synthetic and must never be used outside this lab. Do not connect real subscribers. If another lab uses the default subnet, set `IMS_LAB_PREFIX` to a free three-octet private IPv4 prefix and use a distinct Compose project (`-p`) in every command, `build` included. The images carry the project name, so one lab never runs the images of another. Do not change the prefix during a running project. The upstream P-CSCF initialization may report denied IPsec/packet routing setup commands in this restricted profile; those facilities are deliberately disabled. Readiness is checked with the actual CSCF RPC and open Cx peer.

## Run existing proof scenarios

Start with fresh lab state for each proof invocation: the current synthetic provisioning fixture assumes an empty subscriber database. Run any one of the following after startup:

```sh
docker compose -f deploy/ims-lab/compose.yaml exec -T pyhss ims-lab-test cx
# or register (through I-CSCF), access (through P-CSCF)
docker compose -f deploy/ims-lab/compose.yaml exec -T pyhss ims-lab-test access
```

For the product ISC matrix, build the same binary as CI and copy it to the isolated proof namespace:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /tmp/robotelos-ims-as ./cmd/robotelos-ims-as
docker compose -f deploy/ims-lab/compose.yaml cp /tmp/robotelos-ims-as pyhss:/tmp/robotelos-ims-as
docker compose -f deploy/ims-lab/compose.yaml exec -T pyhss ims-lab-test isc
```

The existing Python/SIPp proof stays in PyHSS's network and filesystem namespace in this migration because it uses the pinned PyHSS Diameter codec, local iFC files, loopback API and raw packet capture for the stopped-AS case. The runner is a separate command, not part of HSS startup. It does not publish an AS port or grant access to the Docker socket. A separate runner container and answered/media call fixtures can be extracted later with equivalent evidence. See [scenario README](../../scripts/testdata/ims-lab/README.md).

Keep the lab up to inspect state. Reset before another proof:

```sh
docker compose -f deploy/ims-lab/compose.yaml down --volumes
```

This removes only this project's disposable lab database. `down` without `--volumes` retains it.

## Reproducibility and provenance

- [docker_open5gs source](https://github.com/herlesupreeth/docker_open5gs/tree/da68435950ae1a761e5d812aace5b6281b855da2) (BSD-2-Clause), pinned BuildKit Git context.
- Ubuntu base digest, Redis image digest (PyHSS needs Redis 7; only its two programs are copied), Kamailio source commit, PyHSS source commit and SIPp SHA-256 are pinned in Dockerfile. Apt and pip packages still float, as before; image IDs are logged in CI. Do not claim bit-for-bit reproducible builds yet.
- `kamailio-lab.patch` carries the same P-CSCF restricted-profile settings and S-CSCF originating ISC failure-route changes previously applied at runtime. It is applied once at build with zero fuzz. The modified fixture is not unmodified upstream conformance evidence.
- The legacy `scripts/test-ims-core-bootstrap.sh` now only invokes Compose and runs/cleans up tests. CI and local use the same declarative stack. Existing mode names and proof code are retained.
