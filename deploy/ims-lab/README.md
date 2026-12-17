# IMS reference lab (Kamailio + PyHSS)

This is the restricted, synthetic IMS signaling profile, not a production IMS or a full VoLTE/VoNR environment. It uses no Open5GS packet core, IPsec, bearer policy or forced RTP relay. Media backends remain a separate qualification profile under [#619](https://github.com/robotelos/robotelos/issues/619) and [#622](https://github.com/robotelos/robotelos/issues/622).

## Start and inspect

Linux x86-64 with Docker Compose v2 (BuildKit named Git contexts) and GitHub access for initial image builds:

```sh
export ROBOTELOS_COMMIT=$(git rev-parse HEAD)
docker compose -f deploy/ims-lab/compose.yaml config --quiet
docker compose -f deploy/ims-lab/compose.yaml build
docker compose -f deploy/ims-lab/compose.yaml up -d --no-build --pull never --wait --wait-timeout 300
docker compose -f deploy/ims-lab/compose.yaml ps
docker compose -f deploy/ims-lab/compose.yaml logs -f scscf
```

Builds happen only at image build time. Compose owns the service definitions, private network, health checks and volumes. No ports are published, except the one of the [spoken call](#spoken-call); upstream database passwords are synthetic and must never be used outside this lab. Do not connect real subscribers. If another lab uses the default subnet, set `IMS_LAB_PREFIX` to a free three-octet private IPv4 prefix and use a distinct Compose project (`-p`) in every command, `build` included. The images carry the project name, so one lab never runs the images of another. Do not change the prefix during a running project. The upstream P-CSCF initialization may report denied IPsec/packet routing setup commands in this restricted profile; those facilities are deliberately disabled. Readiness is checked with the actual CSCF RPC and open Cx peer.

| Service | Holds |
| --- | --- |
| `dns`, `mysql` | What the core needs to run |
| `pyhss` | The subscriber database: subscribers, keys and filter rules. Nothing else runs there |
| `icscf`, `scscf`, `pcscf` | The Kamailio core |
| `runner` | The SIP phones (SIPp), the Robotelos Application Server under test and the packet capture. The core finds the Application Server under the name `robotelos-ims-as` |
| `downstream` | A second service, for the calls that pass two of them. It is another Kamailio with a [small configuration](downstream.cfg): it adds the header `X-Robotelos-Lab-Downstream` to a new call and passes it on by the next `Route` entry. The core finds it under the name `robotelos-ims-downstream`, port 5091. It shares no code with our product, so a mistake of ours cannot hide there |

Compose builds the Application Server from the working tree. After a change of its code, build and start the runner again:

```sh
docker compose -f deploy/ims-lab/compose.yaml up -d --build --wait runner
```

The proof prints the SHA-256 of the program that it tests. Set `ROBOTELOS_COMMIT` again before this command when the commit has changed. After a change of the Dockerfile, build all images and start the whole lab again: the result file takes the commit of the core from the image of the runner.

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
| `isc` | `cx`, six registrations through the P-CSCF and the calls through the Application Server: refused as busy, answered, cancelled, and calls in both directions while the server is stopped, is paused or answers 500, and calls that a second service gets after ours. Two more results, marked `OPEN`, are only recorded. It takes about two minutes. This is the proof in CI; the [scenario README](../../scripts/testdata/ims-lab/README.md) lists the cases |

The mode `go` places the same calls as Go tests. They are in [`ims/lab`](../../ims/lab/calls_test.go) and will replace the proof `isc` ([#718](https://github.com/robotelos/robotelos/issues/718)). They have the same 20 cases, and both write the same result file. At the end of a complete run one more phone registers through the I-CSCF, as in the mode `register`. A complete run stops at its first failure. To run one case alone, give its name:

```sh
docker compose -f deploy/ims-lab/compose.yaml exec -T runner ims-lab-test go
docker compose -f deploy/ims-lab/compose.yaml exec -T runner ims-lab-test go my-run -run 'TestCalls/busy/call-busy-originating$'
```

The result file of one case alone has no case, because a case passes only together with its group. The group `next-service` also needs the calls of the group `busy`, because its control uses them: `-run 'TestCalls/(busy|next-service)'`. After a change of a test, build and start the runner again, as after a change of the server.

Always use `exec`, not `run`: the address and the name of the Application Server belong to the one container of the service.

A proof needs a fresh lab. It stops before it writes anything to PyHSS when there are subscribers already. Reset the lab, and then start it again:

```sh
docker compose -f deploy/ims-lab/compose.yaml down --volumes
```

This removes only this project's disposable lab database. `down` without `--volumes` keeps it.

## Spoken call

With a second file, `compose.speech.yaml`, the lab also holds a call of two people who speak. Both simulated phones call a room on Asterisk, through the P-CSCF, the S-CSCF and the Application Server. The assistant joins them there. The scenario runner `robotelos-e2e` drives the call from your machine.

| Service | Holds |
| --- | --- |
| `runner` | Registers the two phones and the room when it starts, and is healthy only after that |
| `ims-as` | The Robotelos Application Server, from the image of the runner |
| `asterisk` | The room |
| `phone-caller` | The two phones (`voice/cmd/phone-caller`), with their API on `127.0.0.1:8095` |

The last three share the network of `runner`, because the phones and the room registered its address.

You need two more services on your machine. The first is a speech server with the API of OpenAI (such as Speaches) on port 8000. The second is a Robotelos stack with the goal agent: the gateway on port 8787, and the sandbox in which the agent books on port 8793. [Steps 1 and 2 here](../../runtime/internal/evalkit/e2e/testdata/model-user/README.md#1-build) build and start it with a local model, and step 3 says where the token of the person is. Choose a token for the phones and start the lab:

```sh
export ROBOTELOS_PHONE_TOKEN=$(openssl rand -hex 32)
export ROBOTELOS_E2E_CALLER_TOKEN=$ROBOTELOS_PHONE_TOKEN
docker compose -f deploy/ims-lab/compose.yaml -f deploy/ims-lab/compose.speech.yaml build
docker compose -f deploy/ims-lab/compose.yaml -f deploy/ims-lab/compose.speech.yaml up -d --no-build --pull never --wait --wait-timeout 300
```

Then run the specs, with the token of the person at the agent in `ROBOTELOS_E2E_TOKEN`:

```sh
go run ./runtime/cmd/robotelos-e2e --url ws://127.0.0.1:8787/v1/ws --transport ws --agent concierge --profile live \
  --specs runtime/internal/evalkit/e2e/testdata/phone --language en --listen 25s \
  --channel voice --caller-url http://127.0.0.1:8095 --voice-robotelos-url ws://host.docker.internal:8787/v1/ws \
  --effects-url http://127.0.0.1:8793 --inspect-url http://127.0.0.1:8787
```

Stop the lab with both files:

```sh
docker compose -f deploy/ims-lab/compose.yaml -f deploy/ims-lab/compose.speech.yaml down --volumes
```

With only `compose.yaml`, Compose leaves the last three containers and the volume `speech`, with the password in it. The phones hang up first and write their files, which can take up to 90 seconds. The recordings stay in `deploy/ims-lab/results/<time>-speech/recordings`, with one directory for each call. `call.wav` is the whole call. `alice.wav` and `bob.wav` have what each phone sent (left) and heard (right). `call.json` has the steps with their times and is written last, so a directory that has it is complete. The logs of the services go away with the containers; save them before with `logs` when you need them.

| Variable | Default |
| --- | --- |
| `ROBOTELOS_PHONE_TOKEN` | None. Without it `phone-caller` ends with status 2 and `up --wait` fails; `logs phone-caller` says why |
| `ROBOTELOS_PHONE_PORT` | `8095`, always on `127.0.0.1` |
| `ROBOTELOS_PHONE_SPEACHES_URL` | `http://host.docker.internal:8000/v1` |
| `ROBOTELOS_PHONE_ALLOWED_URL` | `ws://host.docker.internal:8787/v1/ws`. The phones send the token of the person only to these addresses |
| `ROBOTELOS_PHONE_AUTHORITY_STOPS_AFTER` | None. Only for the proof below, such as `15s` |

The assistant is in the call only while its permission is renewed. A permission lasts 10 s, and the program asks for a new one every 3 s. To see what happens without a renewal, set `ROBOTELOS_PHONE_AUTHORITY_STOPS_AFTER=15s` before `up`. The authority then stops answering 15 s after the assistant came in. The last permission ends at most 10 s later, the assistant leaves by itself, and the two people stay in the call. The setting can only make the assistant leave earlier. In `call.json` the step `permission ended` is the moment at which the audio of the assistant was closed, and `absence confirmed` the one at which Asterisk did not show its leg any more. A dismissal and the end of the call write the same two steps.

Keep in mind:

- The lab asks for registrations of one hour (3600 s), and the core grants 54 minutes (3240 s). After that the lab still looks healthy, but calls fail. Reset it and start it again.
- When the runner restarts, it does not register again. `docker compose ... restart runner`, with both files, also restarts the three services that share its network. A plain `docker restart` of the runner takes the network from them, and `phone-caller` becomes unhealthy. The `up` command does not repair that; use `restart runner`.
- Every lab for spoken calls needs a fresh project. The proof modes refuse on it, and the preparation refuses on a lab that a proof has used.
- `docker compose config` without `--quiet` prints the token.
- On Linux `host.docker.internal` is the address of the Docker bridge. The speech server and the agent must listen there too, not only on `127.0.0.1`.
- The preparation makes a random password for the interface of Asterisk. It is only in the volume `speech` and in the containers, and `down --volumes` removes it.

What such a run shows, and what it does not:

- The signaling of both calls passes the core and the Application Server. The audio goes directly between the phones and Asterisk, not through a media function of the core.
- The room is an Asterisk that SIPp registered as a subscriber. It is not a conference service of an operator.
- The lab program sets the consent of both people. Nothing recognizes it from their words.
- The lab has no grant. The authority that is asked before each renewal is a function of the lab program that always says yes.
- The caller service checks by sound level that both phones heard the notice, not by its words.
- `call.wav` is put together from the packets of the phones by their time of arrival.

CI only builds and starts these services, checks that the phones are healthy and that they refuse a request without the token, and looks for the two secrets in the logs and results. It makes no call, because a call needs speech models and an agent. A pull request starts the workflow when it changes `voice/phonelab` or `voice/cmd/phone-caller`, but not for the other packages of `voice` and `protocol` that they use.

## Evidence of a run

Every run creates a new directory `deploy/ims-lab/results/<time>-<mode>` and reads only its own files. A second argument of `ims-lab-test` gives another name; a name that exists already is refused. Set `IMS_LAB_RESULTS` to keep the results elsewhere. Git ignores the directory.

| File | Content |
| --- | --- |
| `proof.log` | The output of the proof |
| `register-*-messages.log`, `<case>-caller-messages.log`, `<case>-callee-messages.log` | The SIP messages of every phone. SIPp writes `*-errors.log` beside them only when something unexpected happens, for example a repeated answer. The mode `go` also keeps what SIPp writes to stderr, in `*-stderr.log` |
| `<case>-counters.txt` | The counters of the Application Server before and after the call, or of both servers of the call with a restart |
| `*-capture.txt` | The datagrams that reached the address of the stopped or paused Application Server |
| `robotelos-ims-as.log` | The log of the Application Server |
| `cx.log` | Only of the mode `go`: the output of the check over Cx |
| `telephony-run.json` | Only of the modes `isc` and `go`: the result of every case, for the [grader](#grade-a-run) |
| `recordings/` | Only of a lab for spoken calls: the recordings of its calls |

When the proof fails in CI, the workflow keeps this directory and the container logs for 7 days.

### Grade a run

The proofs `isc` and `go` write one file, `telephony-run.json`. The scenario runner grades it against the 20 cases of [`ims-ordinary-calls`](../../docs/architecture/design-ims-test-and-load.md#43-cases-of-ims-ordinary-calls):

```sh
go run ./runtime/cmd/robotelos-e2e telephony --profile ims-ordinary-calls deploy/ims-lab/results/<name of the run>/telephony-run.json
```

A good run has the status `incomplete` and the reason `open` alone: 18 cases pass, and two are only recorded. So the command does not end with status 0.

- **The commit:** the lab cannot know which commit you test, so you tell it with `ROBOTELOS_COMMIT` before `up`. Without it the proof runs as usual, writes no result file and says so at its start and at its end. In a lab that runs already, add `-e ROBOTELOS_COMMIT=$(git rev-parse HEAD)` to `docker compose exec`. A value that is not a full commit stops the proof before it uses the lab. Nobody checks that the commit fits: changes that are not committed show only in `program_sha256` and `lab_sources_sha256`, and changes of the proof itself show nowhere.
- **The core:** `core_commit` is the argument `KAMAILIO_COMMIT` of the Dockerfile, which also chooses the source that is built. `lab_sources_sha256` is made when the image of the runner is built. It covers the files of this directory except `README.md` and `results`. The proof in `scripts/` is not part of it.
- **A pass comes late:** a case is written as passed only when nothing can take it back any more. The cases that share one server wait until it has stopped without an error. The six cases of a failing server also wait for the control with the rule that ends the call, and the cases of the second service for the controls of the chain. When such a check fails, all of these cases fail with `control-failed`.
- **A failure:** the proof stops at the first one, writes the case with a short code such as `phone-not-reached`, and ends with an error. The cases after it are missing, and so are the cases that still waited. A failure outside every case, for example of a registration, leaves only missing cases.
- **What the file never holds:** phone numbers, addresses, Call-IDs or text of messages. Every value is from a fixed list, a commit or a digest. The other files of the directory do hold them.

## What the lab changes in the core

The filter rules of the lab say that a call continues when the Application Server fails (DefaultHandling 0). The pinned configuration of the S-CSCF does not do that by itself. It sets its failure route only after the module `ims_isc` has sent the request to the server. Kamailio copies the failure route when it sends, so it never runs. The patch therefore changes two places in `kamailio_scscf.cfg`:

| Route | Change |
| --- | --- |
| Calls by a subscriber (`orig`, `isc_orig_failure`) | The failure route is set before the request goes out, and taken back when no rule matches. After a failure the core makes a new branch to the callee. A cancelled call ends. |
| Calls to a subscriber (`term`, `isc_term_failure`) | The same, but without a branch of its own: the core looks up the phone again, and that gives the new address. Before this it forgets the address of the Application Server. |

Without the second change a call to a subscriber fails when the server fails. Measured on 2026-12-17: the core asked the server, the phone never rang, and the caller received 500, at once when the server answered 500 and after 5 seconds when it was stopped or paused. This is a finding about the configuration of this lab core. An operator has its own core and must test the same cases there.

What this lab core does after the change:

- **No answer from the server:** it waits 5 seconds and then calls the phone. The time is the default of `isc_fr_timeout` in the module `ims_isc` (5000 ms). The configuration does not set it. Its `fr_timer` of 10 seconds does not count here.
- **The phone answers 5xx through the server:** the core takes this for a failure of the server and calls the phone a second time, in both directions. When both people are subscribers, each side could do that; this is not tested. See the [open case](../../scripts/testdata/ims-lab/README.md#calls-that-ring).
- **The phone rings for a long time:** after 30 seconds of ringing the call was connected as usual. After 120 seconds (`fr_inv_timer`) the core takes the silence for a failure of the server and tries to call the phone again. In the one call to a subscriber that was measured, the cancel of the first call came at the same moment and stopped that: the caller received 408 and the phone a CANCEL. So after 120 seconds a second call is possible. The module has a limit of its own, `isc_fr_inv_timeout` with 20 seconds, but it has no effect: the module puts the old value back directly after sending, and the first provisional answer starts the timer with that one. This was measured by hand on 2026-12-17, with one call for each time and direction, and is not part of the proof.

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
- `kamailio-lab.patch` carries the P-CSCF settings of the restricted profile and the [changes of the S-CSCF](#what-the-lab-changes-in-the-core). It is applied once at build with zero fuzz. The modified fixture is not unmodified upstream conformance evidence.
- The build changes one line of the start script of PyHSS: the second program waits until the first one answers. With the fixed 5 seconds of the upstream script two programs could create the same table on a slow machine, and PyHSS ended.
- [The workflow](../../.github/workflows/ims-core-lab.yml) calls Compose directly, so CI and local use are the same. Tested locally with Docker Compose v5.6.0 and BuildKit v0.33.1; older versions are not tested.
