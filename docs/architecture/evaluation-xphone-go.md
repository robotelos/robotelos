<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Evaluation: xphone-go as headless SIP/IMS test endpoints (spike)

> Status: DECIDED | 2026-12-17 | Decision of the project owner on 2026-12-17: xphone-go is not adopted as a dependency, and its SIP layer is not copied. Well-tested parts of it may be copied with its MIT notice. | Time-boxed spike of [#687](https://github.com/robotelos/robotelos/issues/687) under [#449](https://github.com/robotelos/robotelos/issues/449). Test-only: nothing here is a product dependency, and root `go.mod`/`go.sum` are unchanged. Results below are from local runs on 2026-12-17 (Windows host, Docker Desktop, Linux containers). No CI job exists for it. The spike code was removed after the spike; it is kept in commit `1006b3a579fd2f5dc8c9dfd91276102be4cac1b5`. Recommendation: **reject for IMS; for ordinary SIP, adoption is blocked by the open license of `gotranspile/g722` and by two defects seen in the run.**

Candidate: [github.com/x-phone/xphone-go](https://github.com/x-phone/xphone-go) `v0.7.0`, commit `5373a181a5ae51fbb9385d670a756a38e679cdba` (MIT, beta). [ADR 0051](../adr/0051-sipgo-as-the-sip-library.md) stays as it is: sipgo v1.7.5 is the product SIP library. xphone is built on sipgo, so it is **not** an independent check of our sipgo use. The independent SIPp and raw-wire oracle of [#621](https://github.com/robotelos/robotelos/issues/621) stays required.

## How to run it

The spike code (`scripts/test-xphone-spike.sh` and `scripts/testdata/xphone-spike/`) was removed from the tree after the spike. It lives in commit `1006b3a579fd2f5dc8c9dfd91276102be4cac1b5` and can be run by checking out that commit; it is untested on later `main`. The commands below are what was run at that commit.

```sh
bash scripts/test-xphone-spike.sh audit   # module diff, go-licenses, govulncheck, static binary
bash scripts/test-xphone-spike.sh lab     # private Asterisk + two xphone phones + capture check
bash scripts/test-xphone-spike.sh ims     # Kamailio/PyHSS lab, project rt687, prefix 172.24.10
```

The default command (`all`) runs `audit` and `lab`. Outputs go to `XPHONE_SPIKE_OUT`, or to a new temporary directory outside the repository. The Go sources were in `scripts/testdata/xphone-spike/` behind the build tag `xphone_spike`. They built only with the temporary module file that the script writes (`go get -modfile`). The phones run as one static `CGO_ENABLED=0` linux/amd64 test binary in their own container. The private Asterisk is `asterisk=1:20.6.0~dfsg+~cs6.13.40431414-2build5` on `ubuntu:24.04@sha256:168a88cc…` (the same apt pin as `.github/workflows/asterisk-mixer-lab.yml`). It runs on its own Docker network `xphone687` (172.29.87.0/24) with endpoints `alice` and `bob` (`rewrite_contact`, `force_rport`, `rtp_symmetric`, ulaw only, RFC 4733). Asterisk's PJSIP logger writes every SIP message, and `tcpdump -i any` in the phone container records the wire.

Evidence of the runs quoted here (not committed): `%TEMP%/xphone-spike-687/run4` (audit + Asterisk lab, final), `run1` (first lab run, DTMF finding), `run6-ims` (IMS), `ims/rt687-a-baseline` (SIPp baseline). Each holds `lab.pcap`, `asterisk-sip.log`, `sip-alice.jsonl`/`sip-bob.jsonl` (xphone's observer, credentials redacted by xphone), `manifest.json`, `licenses.csv`, `license-check.txt`, `govulncheck.txt` and `modules.diff`.

## Coverage matrix

Legend: **run** = proven by a run of this spike; **source** = read from the source only; **not supported**; **not run**.

| Item (issue acceptance and spike list) | Result | Evidence |
|---|---|---|
| Registration (digest MD5) against Asterisk | run: passed | `registration` subtest; REGISTER 401/200 in the Asterisk SIP log |
| Call Alice to Bob and Bob to Alice, answer, 200/ACK, dialog active | run: passed | `alice_calls_bob_caller_hangs_up`, `bob_calls_alice_callee_hangs_up`; ACK in both directions on the wire |
| SDP PCMU | run: passed | Codec PCMU and `PCMU/8000` in local and remote SDP of both legs; Asterisk offers `m=audio … RTP/AVP 0 101` |
| Two-way audio with distinct deterministic markers | run: passed | Library side: each phone's decoded PCM holds the other's marker (600/1400 Hz, 800/1600 Hz) and none of the other ten markers |
| Markers decoded from the captured RTP, independent of xphone | run: passed | `TestCaptureEvidence`: pcap reader in the spike, PCMU decoded with `voice/rtp.DecodePCMU`, Goertzel per 20 ms frame; all four legs of every call (caller to Asterisk, Asterisk to callee, both ways) |
| RFC 4733 DTMF | run: passed **after a workaround** | With `WithCodecs(CodecPCMU)` xphone's INVITE offer was `m=audio … RTP/AVP 0` with no telephone-event, so `SendDTMF` failed with "telephone-event not negotiated" (run1). xphone's own doc comment on `CodecTelephoneEvent` (`options.go:142-145`) says it is added to offers automatically (the README makes no such promise); `sipua.go:269` uses the configured codecs as they are. With `WithCodecs(CodecPCMU, CodecTelephoneEvent)` digits `5` and `9` arrived both ways (run4), and the capture shows the events to both RTP ports |
| BYE from each side | run: passed | Caller hangs up (Alice to Bob) and callee hangs up (Bob to Alice); local `EndedByLocal`, remote `EndedByRemote`; BYE in both directions on the wire |
| Busy 486 | run: passed | Bob rejects with 486; Asterisk returns `SIP/2.0 486 Busy Here` to Alice; `Dial` returns `*sipgo.ErrDialogResponse` with 486 |
| CANCEL before answer | run: **failed on the callee side** (xphone defect) | The wire was correct in both directions: CANCEL, 200 for CANCEL and 487. But the callee's xphone call never ended (no `OnEnded` within 5 s; state stays ringing). Cause read from source: sipgo matches a CANCEL to its INVITE server transaction, answers 200 and lets the transaction send 487 (`sip/transaction_layer.go:154-183` in v1.7.5, the same block in v1.4.3). sipgo tells the user of such a CANCEL through `ServerTransaction.OnCancel` (`sip/transaction.go:120-126` in v1.7.5, also in v1.4.3). xphone registers only the server-level `OnCancel` (`sipua.go:575`, `server.go:713`), which sipgo calls only for a CANCEL that matches no transaction. The fault is in xphone, not in sipgo; the fix belongs upstream in xphone. Our `ims/internal/isc` is not affected: it uses from sipgo only the `sip` package's parser, address parsing, types and status codes (`ims/internal/isc/message.go:10-23`, `ims/internal/isc/forward.go:14`, `:204-256`), not its server or transaction layer |
| Timeout (explicit case) | run: caller passed, callee **failed** | `WithDialTimeout(2s)`: `Dial` returns `ErrDialTimeout` after 2.0 s and CANCEL goes out; the callee's call does not end (same defect as above) |
| Concurrent calls | run: passed | Three simultaneous Alice to Bob calls with markers 1000/1800, 1200/2000, 400/2200; no cross-talk in the library check or the capture check |
| Negative controls: wrong marker, missing marker, timeout | run: passed (the checks fail as they must) | Wrong marker on real audio gives `ErrWrongMarker`; marker of nobody gives `ErrMarkerMissing`; waiting 2 s for a silent callee gives `context.DeadlineExceeded` + `ErrMarkerMissing`; the same on the capture; synthetic tests in `TestDetector` |
| Cleanup: goroutines, sockets | run: passed | After `Disconnect`: goroutines 2 before, 4 after (limit +2), sockets 0 to 0 |
| Cleanup: Asterisk channels and contacts | run: passed | After the run `core show channels count` = `0 active channels`, `pjsip show contacts` = `No objects found` (xphone sends REGISTER with Expires 0) |
| Contact without port (direct Alice to Bob probe) | run: **confirmed** | xphone's REGISTER and 200 OK Contact carry no port: `Contact: <sip:alice@172.29.87.20>`, `Contact: <sip:bob@172.29.87.20>`, although the socket is an ephemeral port (`sipua.go:164-167`, `sipua.go:701-707`). On a direct call the ACK and BYE went to port 5060, Bob never received the ACK and retransmitted his 200 OK. Behind Asterisk it works only because of `rewrite_contact`. Alice's own INVITE Contact (dialog client of sipgo) has the port |
| Fixed local SIP port | source: not supported | `newSipUA` passes only `WithClientHostname` and `WithClientNAT` to sipgo (`sipua.go:146-149`); no option sets the local port |
| IMS: REGISTER through the P-CSCF with AKAv1-MD5 | run: **not registered**; AKA itself: source: not supported | The run showed only an MD5 challenge: 401 with `algorithm=MD5` (xphone sends no AKA hint), xphone answered MD5 and got 403 three times. The run never offered xphone an AKA challenge. That xphone cannot answer one is read from the source (`icholy/digest` `digest.go:51-88`, xphone `sipua.go:661-679`), below |
| AKA / Milenage hook | source: not supported | See below |
| Service-Route and route set on INVITE, outbound proxy + Route header | run: **failed** (xphone finding) | The Service-Route became the first Route and next hop, because xphone puts custom headers before the outbound-proxy Route (`sipua.go:318-333`); no INVITE reached the P-CSCF |
| Route set as one comma-joined Route header, no outbound proxy | run: failed; cause: source, not re-run (harness, **not** an xphone finding) | Our harness joined both routes into one `Route` header. sipgo's lazy Route parse stops at the comma with an error (`parse_address.go:364`), `Route()` then returns nil (`headers.go:407-415`, `parseHeaderLazy` at `:1190-1203`) and `Destination()` falls back to the Request-URI (`request.go:213-223`). xphone's `WithHeader` keeps one value per header name (`options.go:189-196`, a map), so it cannot send two separate `Route` headers in a set order |
| Route set through the outbound proxy only (no Route header) | not run | Not tried in the time box |
| Path handling by the core | run (SIPp baseline only) | `Path: <sip:term@pcscf…;lr>` in the SIPp registration of the baseline |
| Originating and terminating iFC, bypass | run (SIPp baseline only); xphone: not run | The `isc` proof passed (below). xphone never reached a registered state in the core, so no iFC was invoked through it |
| IMS headers (P-Access-Network-Info, P-Preferred-Identity, Security-Client, …) | source: not supported as a feature | Only free headers on `Dial` (`WithHeader`); nothing on REGISTER |
| Focused CI | not run | No CI job: adding one is a decision of the owner because the license check fails. [`ims-signaling-spike.yml`](../../.github/workflows/ims-signaling-spike.yml) is the precedent for a path-filtered, non-gating job; `scripts/test-xphone-spike.sh` (removed, see commit `1006b3a`) was written so such a job could call it |
| Existing SIPp XML and independent wire tests still run | run | IMS `isc` baseline passed in project rt687 (below); the spike changes no lab file |

## IMS lab (Kamailio + PyHSS, PR 684/691)

All commands used `docker compose -p rt687 -f deploy/ims-lab/compose.yaml` with `IMS_LAB_PREFIX=172.24.10`, the build included. xphone ran in its own container `xphone687-ims` at `172.24.10.40` (unused address) on `rt687_default`, without the lab DNS.

(a) **SIPp baseline**: `exec -T runner ims-lab-test isc rt687-a-baseline` passed: Cx profiles, three AKAv1-MD5 registrations through the P-CSCF, iFC originating/terminating through the Application Server, bypass, DefaultHandling with stopped and refusing AS. Then `down --volumes`.

Then `scripts/test-xphone-spike.sh ims` (run6-ims) on a fresh lab. The first attempt (run5) did not start: `pcscf` stayed unhealthy for 5 min while the Docker engine answered `500 Internal Server Error` for about 13 minutes on this shared machine; that run was stopped and the lab removed. No `pyhss exited (1)` was seen in run6, so the retry for the known health-check race (PR 694) was not needed. Three synthetic subscribers were provisioned with the public Milenage test set 1 (`001010000000001` to `…003`, bypass profile without iFC), through a helper that imports `scripts/test-ims-cx-profiles.py`.

(b) **xphone REGISTER through the P-CSCF** (subscriber 1, `WithOutboundProxy(sip:172.24.10.21:5060)`, `WithAuthUsername(<IMSI>@<domain>)`): run, **not registered**. The core answered `401 Unauthorized - Challenging the UE` with `algorithm=MD5, qop="auth"`, not AKAv1-MD5: SIPp's first REGISTER carries an empty `Authorization` header with `algorithm=AKAv1-MD5`, xphone's carries none, and the S-CSCF then picks MD5. xphone answered MD5 with its configured password and got `403 Authentication Failed`, three times (its retry setting). So the AKA path was not even reached, and no authentication was faked. Evidence: `ims-register-xphone.jsonl`, `ims-register.pcap`, `ims-core.log`.

(c) **SIPp registers, xphone calls**: SIPp 3.8.0 (the lab runner's pinned binary, in the network namespace of the xphone container, because Ubuntu's SIPp 3.7.2 rejected the AKA keyword in the injection field) registered subscriber 2 from `172.24.10.40:5094` with AKAv1-MD5: passed, `Service-Route: <sip:orig@scscf.ims.mnc001.mcc001.3gppnetwork.org:6060;lr>`. Then xphone (registrarless, same address, its own ephemeral port) dialed subscriber 3:
- `WithOutboundProxy(P-CSCF)` + `WithHeader("Route", <Service-Route>)`: **failed before sending**. xphone appends the custom headers before the outbound-proxy Route (`sipua.go:318-333`), so the Service-Route is the first Route and sipgo takes the S-CSCF as next hop, bypassing the P-CSCF: `fail to lookup SRV for "scscf.ims.mnc001.mcc001.3gppnetwork.org"`.
- One `Route` header with both entries (`<sip:P-CSCF;lr>, <Service-Route>`), no outbound proxy: **failed before sending**: sipgo looked up the Request-URI host `ims.mnc001.mcc001.3gppnetwork.org` instead of the first route. Cause, read from the sipgo v1.7.5 source after the run and not re-run: sipgo parses one address per `Route` header; at the comma `parseRouteAddress` returns `errComaDetected` (`parse_address.go:364`), the lazy parse treats that as a failure (`headers.go:1190-1203`), `Route()` returns nil (`headers.go:407-415`), and `Destination()` falls back to the Request-URI (`request.go:213-223`). This is how our harness built the header, not an xphone finding. xphone cannot send two separate `Route` headers either: `WithHeader` stores one value per name in a map (`options.go:189-196`).
- Outbound proxy only, with no `Route` header: not tried.
- No INVITE reached the P-CSCF, so Service-Route consumption (RFC 3608), the P-CSCF registration check and iFC through xphone were **not run**. Even with a correct route set, xphone's source port is ephemeral (no fixed local port), while the line was registered from port 5094; the P-CSCF's check against the registered contact would then be expected to refuse it (expected, not run).

Finally `down --volumes`; the script listed no remaining `rt687` containers, networks or volumes.


## AKA / Milenage adapter assessment

There is no hook. xphone answers every 401/407 with `client.DoDigestAuth` and a fixed password (`sipua.go:661-679`, REGISTER; `sipua.go:363-372`, INVITE through `WaitAnswer`). sipgo passes the challenge to `icholy/digest`, which supports only MD5 and SHA-2 variants and fails on anything else with `digest: unsupported algorithm` (`digest.go:51-58`, `digest.go:77-88` in v1.2.0). An AKA adapter would need: the nonce (RAND‖AUTN) before the answer is built, Milenage f1–f5 to get RES, and RES as the digest password with algorithm `AKAv1-MD5`. `digest.Options` has an `A1` field that could carry it, but sipgo does not expose it and xphone exposes neither the challenge nor a credential callback. Either library would need a change, which is a fork. `wmnsk/milenage` (MIT) or `free5gc/milenage` (Apache-2.0) would compute RES, but there is no place to plug them in. The first REGISTER also cannot carry the AKA hint (empty `Authorization` with `algorithm=AKAv1-MD5`) that SIPp sends. Result: AKA is out of scope for xphone without upstream work. SIPp stays the IMS UE.

## License and security

- **Module graph** (`modules.diff`): adding xphone-go v0.7.0 adds only `github.com/x-phone/xphone-go v0.7.0` and `github.com/x-phone/fakepbx v0.2.0` to `go list -m all`; no root module changed version, so nothing was downgraded. Resolved: sipgo **v1.7.5** (xphone asks for v1.4.3), pion/rtp **v1.10.6** (asks v1.10.1), gobwas/ws **v1.5.0** (asks v1.3.2; ADR 0051 needs ≥ 1.5.0), icholy/digest v1.2.0, gotranspile/g722 v0.0.0-20240123003956-384a1bb16a19 (already in the root graph, not linked by product code). xphone compiled against sipgo v1.7.5 in the root module; the fallback to an isolated module was not needed.
- **go-licenses v2** `check --include_tests` with tag `xphone_spike` on the exact test package, allowlist read from `scripts/dependency-licenses.ps1`: **fails** with `Did not find license for library 'github.com/gotranspile/g722'`. The module has no LICENSE file; its README says "Distributed under the BSD license" (Goncharov), public domain for Underwood's parts, and a CMU copyright notice. No workaround was applied. All other linked modules: x-phone/xphone-go MIT, emiago/sipgo BSD-2-Clause, icholy/digest MIT, pion/rtp MIT, pion/randutil MIT, gobwas/ws MIT, gobwas/httphead MIT, google/uuid BSD-3-Clause, coder/websocket ISC; the rest (OpenTelemetry, gRPC, x/net, …) come from the root module's own packages. `gopkg.in/hraban/opus.v2` and the G.729 code are behind the `opus`/`g729` tags and not linked.
- go-licenses and govulncheck refuse `GOFLAGS=-modfile` ("build flag -modfile only valid when using modules"), so the script runs them on a copy of the tracked Go sources whose `go.mod`/`go.sum` are the spike module file: the same graph, outside the repository. They also need `GOROOT` of the pinned toolchain (go1.27.5), else go-licenses reports the standard library as packages without module info and govulncheck scans an older Go.
- **govulncheck v1.9.0 -test** (tag `xphone_spike`): `No vulnerabilities found.`
- Root `go.mod` and `go.sum`: unchanged (`git diff --quiet`, checked by the script after every audit).

## Checks of this change

- **`make check` did not complete.** It was stopped on purpose while the Docker engine hung. Up to then `generate-check` and both `go build` steps passed and no package had failed in the coverage test run (`%TEMP%/xphone-spike-687/make-check.txt`). This is not a full-gate result.
- `scripts/test-xphone-spike.sh audit`, `lab` and `ims`: ran to the end (run4, run6-ims); the results are the findings above. The lab tests passed; the go-licenses check fails on g722; govulncheck found nothing.
- `go build ./...`, `go test ./internal/architecture/...`, `go vet -tags xphone_spike` on the spike package and the SPDX license-header check: passed, as reported by the session that ran them. Their output is not kept in the evidence folder.
- `scripts/dependency-licenses.ps1` with `GOROOT` set to the pinned toolchain: all dependency licenses of `./...` are on the allowed list (`deplic2.txt`). Without `GOROOT` it failed because go-licenses saw the standard library as packages without module info (`deplic.txt`).
- Root `go.mod` and `go.sum`: unchanged.
- AGENTS.md ("Commands") requires the local full gate only for changes to shared code, generated code, the Makefile or the gate itself. This change touches none of them. CI runs the full gate, but there is no CI result yet because there is no pull request. The spike sources were behind the build tag `xphone_spike` under `testdata/`, so the gate did not build or test them anyway; they have since been removed from the tree.

## Comparison with voice/phonelab

`voice/softphone` holds our SIP written by hand on `net.UDPConn`, without sipgo (`sip.go`, `phone.go`; the state on 2026-12-17, which the open PR 732 changes), and media over pion/rtp and `voice/rtp`. `voice/phonelab` is an adapter on top of it that drives two phones behind the `Telephone` interface of `lab.go`; it has the room, the assistant, recordings and the e2e runner. xphone would add decoded PCM, pacing, a jitter buffer, DTMF and call states, but it duplicates the SIP layer we already own (ours hand-written, xphone's on sipgo), and its defects above (CANCEL on the callee side, Contact without port, DTMF offer) need workarounds.

## Integration proposal (text only, nothing built)

If the owner accepts the license and the defects are fixed upstream: one test-only adapter that implements `phonelab.Telephone` (`voice/phonelab/lab.go`: `CallID`, `Dial`, `Speak`, `Hangup`) with xphone, built only under a tag and a separate module file, with the marker and capture checks of this spike taken from commit `1006b3a` and placed next to `voice/mediatest`. The concierge scenario of #640/#647/#648 (join and dismiss through public APIs) was not built.

## Limitations and follow-up tasks

1. License decision on `gotranspile/g722` (owner). Without it no adoption, also not test-only in CI.
2. Upstream issue at xphone-go: an inbound CANCEL does not end the callee's call. sipgo handles the CANCEL correctly; xphone must register `OnCancel` on the INVITE server transaction instead of only on the server.
3. Upstream issue: Contact of REGISTER and of the 200 OK without the port; no option for a fixed local SIP port.
4. Upstream issue: `WithCodecs` drops telephone-event from the offer, against xphone's own doc comment (`options.go:142-145`).
5. Upstream issue: with an outbound proxy, custom `Route` headers go before the proxy's Route (`sipua.go:318-333`), and `WithHeader` allows one value per name. The comma-joined Route header failure came from our harness, not from xphone. The outbound-proxy-only variant was not tried.
6. Upstream request: an authentication callback (challenge in, Authorization out) so an AKA adapter becomes possible without a fork.
7. If adopted: restore the spike code from commit `1006b3a` and add a path-filtered non-gating CI job modeled on `ims-signaling-spike.yml`, decided by the owner.

## Recommendation

**Reject for IMS** (no AKA hook, no fixed port, no REGISTER headers). **For ordinary SIP: do not adopt now.** The run shows working registration, calls, PCMU, two-way audio, DTMF (with a workaround), busy, BYE from both sides, concurrency and clean teardown against Asterisk, but the callee side of CANCEL and timeout fails (an xphone defect; the wire and sipgo were correct) and the license check fails on g722. "Adopt for ordinary SIP only" becomes possible only after the owner's explicit license decision and the CANCEL fix in xphone. Until then the existing phonelab with the hand-written SIP of `voice/softphone` (no sipgo, the state on 2026-12-17; the open PR 732 changes it) and SIPp stay.
