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

| Service | Holds |
| --- | --- |
| `dns`, `mysql` | What the core needs to run |
| `pyhss` | The subscriber database: subscribers, keys and filter rules. Nothing else runs there |
| `icscf`, `scscf`, `pcscf` | The Kamailio core |
| `runner` | The SIP phones (SIPp), the Robotelos Application Server under test and the packet capture. The core finds the Application Server under the name `robotelos-ims-as` |

Compose builds the Application Server from the working tree. After a change of its code, build and start the runner again:

```sh
docker compose -f deploy/ims-lab/compose.yaml up -d --build --wait runner
```

The proof prints the SHA-256 of the program that it tests.

The runner talks to PyHSS over the network: to its API for the subscribers and over Cx for the profiles. Its image starts from the PyHSS image, because the proof uses the pinned Diameter codec of PyHSS. That codec opens the database when it starts, so the runner is also a client of the lab's MySQL. It writes the filter rules into a volume that PyHSS reads.

## Run the proofs

```sh
docker compose -f deploy/ims-lab/compose.yaml exec -T runner ims-lab-test isc
```

| Mode | What it proves |
| --- | --- |
| `cx` | The generated subscriber profiles and the Cx User-Data that PyHSS returns follow the pinned Cx XML schema |
| `register` | `cx`, and a registration through the I-CSCF. The fixture supplies the visited network, as an access proxy would |
| `access` | `cx`, and a registration through the P-CSCF, which supplies the visited network. SIPp answers the AKA challenge, and the fixture checks the serving S-CSCF that PyHSS recorded |
| `isc` | `cx`, three registrations through the P-CSCF and the calls through the Application Server. This is the proof in CI; the [scenario README](../../scripts/testdata/ims-lab/README.md) lists the cases |

Always use `exec`, not `run`: the address and the name of the Application Server belong to the one container of the service.

A proof needs a fresh lab. It stops before it writes anything to PyHSS when there are subscribers already. Reset the lab, and then start it again:

```sh
docker compose -f deploy/ims-lab/compose.yaml down --volumes
```

This removes only this project's disposable lab database. `down` without `--volumes` keeps it.

## Evidence of a run

Every run creates a new directory `deploy/ims-lab/results/<time>-<mode>` and reads only its own files. A second argument of `ims-lab-test` gives another name; a name that exists already is refused. Set `IMS_LAB_RESULTS` to keep the results elsewhere. Git ignores the directory.

| File | Content |
| --- | --- |
| `proof.log` | The output of the proof |
| `register-*-messages.log`, `<case>-caller-messages.log`, `<case>-callee-messages.log` | The SIP messages of every phone. SIPp writes `*-errors.log` beside them only when something unexpected happens, for example a repeated answer |
| `<case>-counters.txt` | The counters of the Application Server before and after the call |
| `as-stopped-capture.txt` | The datagrams that reached the address of the stopped Application Server |
| `robotelos-ims-as.log` | The log of the Application Server |

When the proof fails in CI, the workflow keeps this directory and the container logs for 7 days.

## Two labs beside each other

The second lab needs its own project name, its own free subnet, and the same values in every command:

```sh
export IMS_LAB_PREFIX=172.23.10
docker compose -p ims-two -f deploy/ims-lab/compose.yaml build
docker compose -p ims-two -f deploy/ims-lab/compose.yaml up -d --no-build --pull never --wait --wait-timeout 300
docker compose -p ims-two -f deploy/ims-lab/compose.yaml exec -T runner ims-lab-test isc ims-two-1
```

Both labs may share the results directory, because every run has its own name there.

## Reproducibility and provenance

- [docker_open5gs source](https://github.com/herlesupreeth/docker_open5gs/tree/da68435950ae1a761e5d812aace5b6281b855da2) (BSD-2-Clause), pinned BuildKit Git context.
- Ubuntu base digest, Redis image digest (PyHSS needs Redis 7; only its two programs are copied), Kamailio source commit, PyHSS source commit and SIPp SHA-256 are pinned in Dockerfile. Apt and pip packages still float, as before; image IDs are logged in CI. Do not claim bit-for-bit reproducible builds yet.
- `kamailio-lab.patch` carries the same P-CSCF restricted-profile settings and S-CSCF originating ISC failure-route changes previously applied at runtime. It is applied once at build with zero fuzz. The modified fixture is not unmodified upstream conformance evidence.
- [The workflow](../../.github/workflows/ims-core-lab.yml) calls Compose directly, so CI and local use are the same. Tested locally with Docker Compose v5.6.0 and BuildKit v0.33.1; older versions are not tested.
