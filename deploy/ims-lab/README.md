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

A run prints the SHA-256 of the program that it tests. Set `ROBOTELOS_COMMIT` again before this command when the commit has changed. After a change of the Dockerfile, build all images and start the whole lab again: the result file takes the commit of the core from the image of the runner.

The runner talks to PyHSS over the network: to its API for the subscribers and over Cx for the profiles. Its image starts from the PyHSS image, because a run uses the pinned Diameter codec of PyHSS. That codec opens the database when it starts, so the runner is also a client of the lab's MySQL. It writes the filter rules into a volume that PyHSS reads.

## Run the tests

The calls are Go tests in [`ims/lab`](../../ims/lab/calls_test.go). This command runs all of them in the container `runner`:

```sh
docker compose -f deploy/ims-lab/compose.yaml exec -T runner ims-lab-test isc
```

A complete run takes about two minutes and does this:

1. It adds six subscribers to PyHSS. Then it asks PyHSS for their profiles over Cx, as the core does, and checks them against the pinned XML schema of Cx.
2. It registers the phones of the subscribers through the P-CSCF. SIPp answers the AKA challenge, and PyHSS must know the S-CSCF of every phone.
3. It places 20 calls. Some are refused as busy, some are answered, and one is cancelled. In other calls our server is stopped, is paused or answers 500, or a second service gets the call after ours. Two calls are only recorded, and their lines start with `OPEN`. The [scenario README](../../scripts/testdata/ims-lab/README.md) lists the cases.
4. It registers one more phone directly at the I-CSCF. This phone names the visited network itself, which the P-CSCF does for the others. Its profile is checked over Cx too.
5. It registers one more phone through the P-CSCF that speaks only UDP. The phone subscribes to its own registration event and must receive the first NOTIFY over UDP, although it is larger than the limit of the P-CSCF (`TestRegistrationEventOverUDP`, see [below](#what-the-lab-changes-in-the-core)).

A complete run stops at its first failure. To run one case alone, give its name:

```sh
docker compose -f deploy/ims-lab/compose.yaml exec -T runner ims-lab-test isc my-run -run 'TestCalls/busy/call-busy-originating$'
```

The result file of one case alone has no case, because a case passes only together with its group. The group `next-service` also needs the calls of the group `busy`, because its control uses them: `-run 'TestCalls/(busy|next-service)'`. After a change of a test, build and start the runner again, as after a change of the server.

Always use `exec`, not `run`: the address and the name of the Application Server belong to the one container of the service.

Every run needs a fresh lab. It stops before it writes anything to PyHSS when there are subscribers already. Reset the lab, and then start it again:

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

You need two more services on your machine. The first is a speech server with the API of OpenAI (such as Speaches) on port 8000. The second is a Robotelos stack with the goal agent: the gateway on port 8787, and the sandbox in which the agent books on port 8793. [Steps 1 and 2 here](../../evalkit/e2e/testdata/model-user/README.md#1-build) build and start it with a local model, and step 3 says where the token of the person is. Choose a token for the phones and start the lab:

```sh
export ROBOTELOS_PHONE_TOKEN=$(openssl rand -hex 32)
export ROBOTELOS_E2E_CALLER_TOKEN=$ROBOTELOS_PHONE_TOKEN
docker compose -f deploy/ims-lab/compose.yaml -f deploy/ims-lab/compose.speech.yaml build
docker compose -f deploy/ims-lab/compose.yaml -f deploy/ims-lab/compose.speech.yaml up -d --no-build --pull never --wait --wait-timeout 300
```

Then run the specs, with the token of the person at the agent in `ROBOTELOS_E2E_TOKEN`:

```sh
go run ./evalkit/cmd/robotelos-e2e --url ws://127.0.0.1:8787/v1/ws --transport ws --agent concierge --profile live \
  --specs evalkit/e2e/testdata/phone --language en --listen 25s \
  --channel voice --caller-url http://127.0.0.1:8095 --voice-robotelos-url ws://host.docker.internal:8787/v1/ws \
  --effects-url http://127.0.0.1:8793 --inspect-url http://127.0.0.1:8787
```

Stop the lab with both files:

```sh
docker compose -f deploy/ims-lab/compose.yaml -f deploy/ims-lab/compose.speech.yaml down --volumes
```

With only `compose.yaml`, Compose leaves the last three containers and the volume `speech`, with the password in it. The phones hang up first and write their files, which can take up to 90 seconds. The recordings stay in `deploy/ims-lab/results/<time>-speech/recordings`, with one directory for each call. `call.wav` is the whole call. `alice.wav` and `bob.wav` have what each phone sent (left) and heard (right). `call.json` has the steps with their times and is written last, so a directory that has it is complete. The logs of the services go away with the containers; save them before with `logs` when you need them.

Each phone writes one line `phone call media statistics` (Call-ID, packets received, sent and lost, fraction lost, jitter, `codec`, `rtcp_mux`, `rtcp_received`, and `complete`, which is false when the call was not torn down yet) into the `phone-caller` log when its call ends. `rtcp_received` counts the RTCP packets heard from the far end. The Asterisk of the lab is configured with `rtcp_mux = yes` (`ims/lab/speech.go`), so its answer should carry `a=rtcp-mux` and a count above 0 is expected; no lab call has confirmed this yet. At the answer the phone writes one line `phone: answer media` (Call-ID, `codec`, `rtcp_mux`, `audio`), so the answer is visible before the call ends. A count of 0 with `rtcp_mux=true` means that the phone accepted none: malformed datagrams and those from another source address are not counted, and a very short call may also show 0. `rtcp_mux=false` means the answer had no `a=rtcp-mux`; then a count of 0 does not prove that the far end sent none, because RTCP sent to the port above the audio is not heard. `down` discards the logs, so stop the call and save the log first with `docker compose -f deploy/ims-lab/compose.yaml -f deploy/ims-lab/compose.speech.yaml logs phone-caller`; with `compose.yaml` alone there is no `phone-caller`.

| Variable | Default |
| --- | --- |
| `ROBOTELOS_PHONE_TOKEN` | None. Without it `phone-caller` ends with status 2 and `up --wait` fails; `logs phone-caller` says why |
| `ROBOTELOS_PHONE_PORT` | `8095`, always on `127.0.0.1` |
| `ROBOTELOS_PHONE_SPEACHES_URL` | `http://host.docker.internal:8000/v1` |
| `ROBOTELOS_PHONE_MEDIA_TIMEOUT` | Empty: off. A Go duration such as `30s`: a phone hangs up when the room sent it no audio for so long. The limit counts from the answer, so it must be longer than the silence during the setup of the call |
| `ROBOTELOS_PHONE_ALLOWED_URL` | `ws://host.docker.internal:8787/v1/ws`. The phones send the token of the person only to these addresses |
| `ROBOTELOS_PHONE_AUTHORITY_STOPS_AFTER` | None. Only for the proof below, such as `15s` |

The assistant is in the call only while its permission is renewed. A permission lasts 10 s, and the program asks for a new one every 3 s. To see what happens without a renewal, set `ROBOTELOS_PHONE_AUTHORITY_STOPS_AFTER=15s` before `up`. The authority then stops answering 15 s after the assistant came in. The last permission ends at most 10 s later, the assistant leaves by itself, and the two people stay in the call. The setting can only make the assistant leave earlier. In `call.json` the step `permission ended` is the moment at which the audio of the assistant was closed, and `absence confirmed` the one at which Asterisk did not show its leg any more. A dismissal and the end of the call write the same two steps.

Keep in mind:

- The lab asks for registrations of one hour (3600 s), and the core grants 54 minutes (3240 s). After that the lab still looks healthy, but calls fail. Reset it and start it again.
- When the runner restarts, it does not register again. `docker compose ... restart runner`, with both files, also restarts the three services that share its network. A plain `docker restart` of the runner takes the network from them, and `phone-caller` becomes unhealthy. The `up` command does not repair that; use `restart runner`.
- Every lab for spoken calls needs a fresh project. The tests refuse to run in it, and the preparation refuses a lab that the tests have used.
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

Every run creates a new directory `deploy/ims-lab/results/<time>-isc` and reads only its own files. A second argument of `ims-lab-test` gives another name; a name that exists already is refused. Set `IMS_LAB_RESULTS` to keep the results elsewhere. Git ignores the directory.

| File | Content |
| --- | --- |
| `proof.log` | The output of the run |
| `register-*-messages.log`, `<case>-caller-messages.log`, `<case>-callee-messages.log` | The SIP messages of every phone. SIPp writes `*-errors.log` beside them only when something unexpected happens, for example a repeated answer. What SIPp writes to stderr is in `*-stderr.log` |
| `<case>-counters.txt` | The counters of the Application Server before and after the call, or of both servers of the call with a restart |
| `*-capture.txt` | The datagrams that reached the address of the stopped or paused Application Server |
| `robotelos-ims-as.log` | The log of the Application Server |
| `cx.log` | The output of the check over Cx |
| `telephony-run.json` | The result of every case, for the [grader](#grade-a-run) |
| `recordings/` | Only of a lab for spoken calls: the recordings of its calls |

When a run fails in CI, the workflow keeps this directory and the container logs for 7 days.

### Grade a run

A run writes one file with its results, `telephony-run.json`. The scenario runner grades it against the 20 cases of [`ims-ordinary-calls`](../../docs/architecture/design-ims-test-and-load.md#43-cases-of-ims-ordinary-calls):

```sh
go run ./evalkit/cmd/robotelos-e2e telephony --profile ims-ordinary-calls deploy/ims-lab/results/<name of the run>/telephony-run.json
```

A good run has the status `incomplete` and the reason `open` alone: 18 cases pass, and two are only recorded. So the command does not end with status 0.

- **The commit:** the lab cannot know which commit you test, so you tell it with `ROBOTELOS_COMMIT` before `up`. Without it the tests run as usual, write no result file and say so at the start and at the end. In a lab that runs already, add `-e ROBOTELOS_COMMIT=$(git rev-parse HEAD)` to `docker compose exec`. A value that is not a full commit stops the run before it uses the lab. Nobody checks that the commit fits: changes that are not committed show only in `program_sha256` and `lab_sources_sha256`, and changes of the tests themselves show nowhere.
- **The core:** `core_commit` is the argument `KAMAILIO_COMMIT` of the Dockerfile, which also chooses the source that is built. `lab_sources_sha256` is made when the image of the runner is built. It covers the files of this directory except `README.md` and `results`. The tests in `ims/lab` and the files in `scripts/` are not part of it.
- **A pass comes late:** a case is written as passed only when nothing can take it back any more. The cases that share one server wait until it has stopped without an error. The six cases of a failing server also wait for the control with the rule that ends the call, and the cases of the second service for the controls of the chain. When such a check fails, all of these cases fail with `control-failed`.
- **A failure:** the run stops at the first one, writes the case with a short code such as `phone-not-reached`, and ends with an error. The cases after it are missing, and so are the cases that still waited. A failure outside every case, for example of a registration, leaves only missing cases.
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
- **The phone rings for a long time:** after 30 seconds of ringing the call was connected as usual. After 120 seconds (`fr_inv_timer`) the core takes the silence for a failure of the server and tries to call the phone again. In the one call to a subscriber that was measured, the cancel of the first call came at the same moment and stopped that: the caller received 408 and the phone a CANCEL. So after 120 seconds a second call is possible. The module has a limit of its own, `isc_fr_inv_timeout` with 20 seconds, but it has no effect: the module puts the old value back directly after sending, and the first provisional answer starts the timer with that one. This was measured by hand on 2026-12-17, with one call for each time and direction, and is not part of the tests.

### Large requests to a UDP-only phone (P-CSCF)

The pinned `kamailio_pcscf.cfg` sets `udp_mtu = 1300` and `udp_mtu_try_proto = TCP`. With that the P-CSCF sends every request over 1300 bytes to a phone over TCP (RFC 3261, 18.1.1). The first NOTIFY of the registration event is about 1.4 KB. A phone that speaks only UDP refuses the TCP connection, the P-CSCF answers the S-CSCF with 477, and the phone never learns its registration state (robotelos/robotelos#759).

The patch changes `kamailio_pcscf.cfg` in two places:

| Place | Change |
| --- | --- |
| Global setting | `udp_mtu_try_proto = UDP`. Without a TCP flag Kamailio checks no size, so requests in a dialog, such as the NOTIFY, stay on UDP. `udp_mtu = 1300` stays. |
| After `route(WITHINDLG)` | `udp_mtu_try_proto(TCP);`. That route ends every request with a To tag, so only initial requests reach this line. A large INVITE still goes over TCP, which the callees of the calls need: they listen on TCP only. |

A per-message `udp_mtu_try_proto(UDP)` would not help: Kamailio adds the flags of a message to the global one and cannot take TCP away. The I-CSCF and the S-CSCF are unchanged.

`TestRegistrationEventOverUDP` checks this. A new subscriber registers through the P-CSCF and subscribes to `reg` with SIPp over UDP. The test passes only when no process listens on TCP at the address of the phone (a weak look: SIPp may already have ended, so the evidence is the NOTIFY over UDP and the negative control), the SUBSCRIBE received 200, and the first NOTIFY came over UDP, is larger than 1300 bytes, has the event `reg` and the body `application/reginfo+xml`, and names the identity of the phone as active with an active contact. Negative control: on the core without this change the same test must fail with "the phone received no NOTIFY". This control is run by hand and is not part of a run. The scenario expects the 200 of the SUBSCRIBE before the NOTIFY, as every live run saw it (about 1 ms apart); a NOTIFY first would end the scenario, and that order was never run.

Known gap: an initial request over 1300 bytes, for example a large INVITE to a UDP-only phone, is still switched to TCP and fails there. Criterion 2 of robotelos/robotelos#759 stays open.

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
