<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Design: end-to-end and load tests for the IMS Application Server

> Status: PROPOSED (2026-12-16, robotelos/robotelos#449). Of this design, the cases of robotelos/robotelos#542, robotelos/robotelos#539, robotelos/robotelos#540 and robotelos/robotelos#603 in [section 4.3](#43-cases-of-ims-ordinary-calls) run in the lab (2026-12-17). The grader knows the profile `ims-ordinary-calls` and the block `ims_run` (robotelos/robotelos#587), but the lab does not write a result file yet. The rest is not built. The owner took the five decisions in section 3 on 2026-12-16. Facts about the code were read from `main` at 5833a840. Items marked UNKNOWN were not verified.

The [compatibility kit](design-ims-as-compatibility-kit.md) owns the list of cases, the profiles and the evidence format. This document describes the cases on the real core and the load tests.

## State and recovery verification refinement

Separate stateless AS replica failover from stateful controller/voice recovery and shared-media/DB fault envelopes. Use the planned fault suite of robotelos/robotelos#606 and robotelos/robotelos#622 contract tests; two controller replicas, deterministic concurrent claims, delayed provider effects, stale epochs, event replay, independent expiry of authorization/ownership, DB/control partitions and restart sweep. Verify actual media and provider inventory, not just durable writes. Report safe detachment and fresh authorized reattachment, not seamless speech migration. Test no per-call DB/model dependency in ordinary setup and no per-packet DB operation; measure active-session capacity, ownership renewal/reconciliation overhead, jitter/loss and separate control/media/AI timing. Existing robotelos-load, TCK and grader remain common entry points. See robotelos/robotelos#533, robotelos/robotelos#534, robotelos/robotelos#601, robotelos/robotelos#614 and robotelos/robotelos#622.

## RTPengine fixture refinement — 2026-12-16

robotelos/robotelos#619 will use the common robotelos/robotelos#622 media compatibility cases with a pinned userspace RTPengine fixture and independent audio probes, without changing the existing Asterisk baseline or standalone AS tests. robotelos/robotelos#623 will record backend/version/digest, capability profile, anchor/signalling owner and trusted lifecycle event source. Distinguish base media participation from optional selective injection and attributable streams, AI-only failures from shared-anchor faults, and media portability from IMS-core portability. Gate B uses an actually qualified backend; RTPengine promotion requires PoC and maintained adapter evidence. Reuse existing runner and grader.

## 1. Why

The [IMS Application Server](design-ims-application-server.md) (AS) is on the path of every call setup of a subscriber. Before anyone relies on it, two questions need an answer from a test:

1. **Does it handle a real call correctly?** That is an end-to-end test with a real IMS core.
2. **How many calls can it take, and what happens when there are too many?** That is a load test.

Neither `robotelos-e2e` nor `robotelos-load` can answer them today.

**What this design does not give:** no assistant joins a call. That needs the participation controller (robotelos/robotelos#532) and the mixer.

## 2. What exists

| Part | Today | What is missing |
| --- | --- | --- |
| IMS lab ([Compose lab](../../deploy/ims-lab/README.md), [call driver](../../scripts/test-ims-cx-profiles.py)) | Runs a pinned open-source core and real call setups with SIPp, one call at a time. Calls end with "busy", are answered and hung up by either side, or are cancelled while they ring. | A result that a program can read: the lab keeps traces, counters and logs of every run, but no result file. |
| `robotelos-e2e` | Runs conversations by text and by voice. `robotelos-e2e telephony FILE` grades a result file. | A way to make a phone call. A producer of IMS result files. |
| Result format ([evidence.go](../../protocol/protocoltest/telephony/evidence.go)) | Named checks, each passed, failed or missing. `ims` is one of the profiles, and only `sip-lab` can pass the native criteria. | Where the result came from (robotelos/robotelos#546). |
| [Pull request 487](https://github.com/robotelos/robotelos/pull/487) | Draft. A grader for an IMS run with an assistant, and for two cores. | It asks for less than Gate B: for example, it has no check for a failed AS. Nothing produces its input. |
| `robotelos-load` ([measurement design](measurement-design.md), part G) | Sends on a fixed schedule, measures from the intended time, counts losses, writes a record with a verdict. Four scenarios, all for conversations. | Any SIP traffic. The step mode of section 3.1 there, which finds the highest rate, is designed and not built. |

No workflow runs `robotelos-load`. No test puts SIP load on anything.

## 3. Decisions of the owner

Robert Winkler accepted the five recommendations T1 to T5 together on 2026-12-16, in conversation, after seeing a table with question and recommendation. The other options and the detail in the later sections were not reviewed one by one.

| | Question | Decision | Effect |
| --- | --- | --- | --- |
| T1 | Who makes the phone calls in the end-to-end test? | The lab. It writes one result file per run, and `robotelos-e2e telephony` grades it. | One place decides passed or failed, so there is still one e2e solution. No SIP steps in the conversation specs. |
| T2 | What sends the SIP load? | A new scenario in `robotelos-load`, with its own small SIP message code. | One load tool, one result format. The load tool does not share a parser with the AS, so a parser error cannot hide on both sides. |
| T3 | Which call rate must the AS reach? | No pass or fail on a rate yet. The first runs report the highest rate that held. | A target needs a number from an operator or from the owner. A guessed number would look like a requirement. |
| T4 | Where do load numbers come from? | A dedicated Linux host, as the measurement design says. A pull request runs only a short correctness check. | Numbers from a shared CI machine or from Windows are indicative. The host does not exist yet. |
| T5 | Which issue brings which lab case? | robotelos/robotelos#542 only swaps the relay for the product and adds the 500 answer. The new call types move to robotelos/robotelos#539 and #540. | The second pull request of #542 gets small. The case list of the IMS design stays, spread over three issues. |

**Other options for T2.** SIPp can send many calls and is already pinned in the lab. It has its own statistics, so its results would need a second format and a second set of pass rules. It also cannot easily play the core, because the AS sends requests and answers back to one configured address. Using sipgo in the load tool would need a new dependency rule and would share the parser with the AS.

## 4. End-to-end: the lab writes a result, the runner grades it

### 4.1 Flow

1. The workflow builds `cmd/robotelos-ims-as` and starts the lab.
2. The lab driver runs the cases. For each case it looks at three places: what the caller saw, what the person called saw, and how the counters of the AS changed (`/metrics`).
3. It writes one JSON file, also when a case failed. A case that did not run is missing, not passed.
4. `robotelos-e2e telephony --profile ims-ordinary-calls FILE` grades the file. The verdict decides the workflow.

The file holds check names, counts and versions. It holds no phone numbers, SIP addresses, Call-IDs or messages.

### 4.2 A new profile: ordinary calls through the AS

The criterion in pull request 487 needs the assistant, audio and consent. No run can meet it before #532. So there are two. The new one is a profile of the [compatibility kit](design-ims-as-compatibility-kit.md#4-profiles):

| Name | Says | When possible |
| --- | --- | --- |
| `ims-ordinary-calls` (new) | Calls of subscribers work with our AS on the path, and also when it fails | After #542, #539 and #540 |
| `ims-participation-qualification` (from pull request 487) | The assistant joins and leaves a call on this core | After #532 and the mixer |

**Gate B needs both**, and also Gate A+ and the audio and assistant profiles of the [compatibility kit](design-ims-as-compatibility-kit.md). A pass of the first one is not a Gate B result, and the verdict says so. How often a case has to run for Gate B is decided with the first Gate B run; until then each case runs once.

### 4.3 Cases of `ims-ordinary-calls`

**Every case proves that the situation it tests really happened.** Otherwise a test of a failed AS passes when the AS was never asked. The proof comes from the counters of the AS and from the INVITE that the phone received:

- **Passed on:** the counter `forwarded_request` for INVITE goes up in the right direction, and the INVITE at the phone has the `Via` entry of the AS.
- **Not passed on:** neither of the two.
- **Asked, but no answer:** a packet capture in the container of the AS shows the INVITE with the Call-ID of this call. Only yes or no goes into the result file. The capture is deleted with the lab.

The phone sees the `Via` entry in this lab (tested on 2026-12-16).

| Case | ID in the catalog | Must be true | Issue |
| --- | --- | --- | --- |
| Call by a subscriber | `call-busy-originating` | Reaches the phone. Passed on as originating. | #542 |
| Call to a subscriber | `call-busy-terminating` | Reaches the phone. Passed on as terminating. | #542 |
| No rule matches | `call-busy-no-rule` | Reaches the phone. Not passed on, and the AS was not asked. | #542 |
| AS answers 500, call by a subscriber | `call-as-refusing-originating` | Reaches the phone. `answered_500` goes up. Not passed on. | #542 |
| AS stopped, call by a subscriber | `call-as-stopped-originating` | Reaches the phone. The AS was asked. | #542 |
| AS runs but does not react, call by a subscriber | `call-as-paused-originating` | Reaches the phone. The AS was asked. The test pauses the process, so its port stays open, and then kills it. It never resumes it, because the AS would then pass on the old INVITE late. To the core, an overloaded AS looks like this. | #540 |
| The last three, for a call to a subscriber | `call-as-refusing-terminating`, `call-as-stopped-terminating`, `call-as-paused-terminating` | The same. | #540 |
| Answered, then the caller hangs up | `call-answered-originating-caller-hangs-up`, `call-answered-terminating-caller-hangs-up` | Passed on as expected for the caller's rule. Both sides see 200, ACK and BYE. ACK and BYE do **not** reach the AS (decision D2), and no `dropped_*` counter goes up. | #539 |
| Answered, then the person called hangs up | `call-answered-originating-callee-hangs-up`, `call-answered-terminating-callee-hangs-up` | The same. | #539 |
| Both are subscribers | `call-answered-both-subscribers-caller-hangs-up` | The phone gets one call. The AS passed it on once in each direction. | #539 |
| The caller hangs up while the phone rings | `call-cancelled-while-ringing` | Passed on. The phone stops ringing. The caller gets 487. | #539 |
| The phone answers 5xx | `call-callee-answers-503` | **Open:** how often the phone is called. Recorded on 2026-12-17 with 503: twice, the second time without the AS, and the caller got 500. By 3GPP TS 24.229 (5.4.3.2) the core should not ask again, because the AS had sent the call back. | #539 |
| AS restarted while the phone rings | `call-as-restarted-while-ringing` | **Open:** whether the call is still connected. Recorded on 2026-12-17: yes, when the new process is ready at the same address before the phone answers. It passed the 200 on, and the caller got it. | #540 |
| A second service after the AS in the filter rules, call by and call to a subscriber | `call-next-service-originating`, `call-next-service-terminating` | Reaches the phone once. Passed on as for the AS alone. The second service got the call once, and after the AS. | #603 |
| A rule for the second service only | `call-next-service-only` | Reaches the phone through the second service. The AS was not asked. | #603 |

**Sources.** These are 20 cases, one for each call of the lab except its control: 18 that the lab judges and two open ones. The catalog names one clause for each. Filter rules, their order, and what the core does when the AS fails: 3GPP TS 24.229, 5.4.3.2 for a call by a subscriber and 5.4.3.3 for a call to one. Answered calls: RFC 3261, 16.6 item 4. It says that a proxy stays on the way of a call only with a `Record-Route` entry. That our AS adds none is our own decision (D2) and no duty from a standard. The cancelled call and the restarted AS: RFC 3261, 16.11, the stateless proxy. It says that such a proxy passes on a CANCEL like any other request, and an answer by its `Via` entry. No clause says what must become of a call when an AS restarts.

**Open cases.** Two cases are recorded and not judged yet. The lab records what the core does, and then the owner sets the rule. Until then the lab may record them only as open or failed, never as passed. A pull request can pass with an open case. The grade of a file with an open case is `incomplete`, never `pass` and never `failed`. If another case failed, the grade is `failed`. The verdict says in `incomplete_because` why it is incomplete, so a workflow can allow `open` alone.

The cases with a failed AS are not open: the filter rules in the lab say that the call continues, and decision D5 expects the same. The pinned configuration of the lab core did not do it for a call to a subscriber: the phone never rang, and the caller got 500 (2026-12-17). The lab now [changes that configuration](../../deploy/ims-lab/README.md#what-the-lab-changes-in-the-core), as it did before for a call by a subscriber, and the cases pass. Another core needs its own test.

### 4.4 Changes to the result format

- A state `open` next to `pass` and `fail`, with a short reason.
- A block `ims_run`, after an idea from pull request 487. It is required for the environment `ims-lab`, optional for `operator` and refused elsewhere. The verdict repeats it under `declared`. It has three fields, all required:
  - `core`: the name of the core;
  - `core_commit`: the full commit of the core, 40 digits. A tag, a version or `latest` is refused;
  - `lab_sources_sha256`: the digest of the sources that the lab was built from.
- The digest of the AS program stays in `run.program_sha256`.
- The version goes to 2. Version 1 files are still read for the SIP lab.
- A file with the profile `sip-lab` can never pass an IMS criterion, and the other way round (#545).

The part of pull request 487 that compares two cores moves to robotelos/robotelos#543. Two different names do not prove two independent cores.

### 4.5 Later: the assistant on a phone call

`robotelos-e2e` types into the conversation, or speaks through an interface called `Channel`. When the assistant can join a call (#532 and the mixer), a second channel makes a phone call through the lab. The same conversation specs then run by text, by voice and by phone. It gets its own design; this one does not plan it further.

## 5. Load test

### 5.1 Shape

`robotelos-load` plays the core server. It starts the AS program as its own process, so it can read its CPU time and peak memory, stop it with a signal and see its exit status.

```text
robotelos-load  --- INVITE, 100, 180, 200 --->  robotelos-ims-as
(plays the core) <--- the same, forwarded ---
                 --- GET /healthz, /metrics --->
```

The basic call setup is four messages through the AS: the INVITE, and the answers 100, 180 and 200. An operator's calls can have more, for example 183 from IMS phones, and ACK or CANCEL for a call that is busy or cancelled. So the result gives messages per second as well as calls per second. The tool builds its answers from the INVITE it got back, as a core would, including the `Via` entry that the AS added.

- **Schedule:** a fixed number of call setups per second, whatever the AS does. Delay counts from the intended send time.
- **Messages:** templates with the headers the lab core sends, with invented addresses.
- **Result:** delay per message type (p50, p95, p99, maximum), rates, lost and doubled messages, CPU time and peak memory of the AS.

**A call counts as correct** only if:

- each message comes back at the right address;
- no more copies come back than were sent, and at least one does. The AS has no memory, so it passes on every repeat;
- the message equals the expected one. For each template, the expected message is stored in the repository. Only the fields that differ per call are filled in. The `branch` of the AS is taken from the message that came back: it must have the right form, and a repeated message must come back with the same one. A test of the AS reads the same stored messages, so the two cannot drift apart.

**Losses need care.** A packet can also get lost in the tool's own receive buffer. The tool compares its count with the counters of the AS. If the AS sent more than the tool received, or the tool fell more than 5 ms behind its schedule, the result is marked as limited by the tool. Such a run is not used as a result for the AS.

**The tool must show that it can fail.** Its own tests put a faulty server in place of the AS: one that loses, doubles, delays or changes messages. Each fault must make the run fail.

### 5.2 Scenarios

| # | Scenario | Question | Passes if |
| --- | --- | --- | --- |
| L1 | Fixed rate | Is every call correct, and how much delay does the AS add? | No message is lost, doubled or wrong |
| L2 | Rate in steps | What is the highest rate that holds? | Reports a number. A step holds if nothing is lost, p99 stays below a limit given on the command line, and the tool was not the limit. |
| L3 | Too much load, then the normal rate again | Does the AS recover, and how fast? | It still passes on messages during the overload. Afterwards nothing is lost at the normal rate. The time until then and the peak memory are reported. The tool repeats unanswered INVITEs as a core does, because repeats make an overload worse. |
| L4 | Packets from an untrusted address beside normal calls | How many real calls get lost? | No answer goes to the untrusted address, and nothing from it is passed on. The loss of real calls is reported for each rate. |
| L5 | Planned stop under load | Does a planned stop lose calls that are being set up? | `/readyz` fails at once. Nothing is lost between the stop signal and the end of the waiting time. The exit status is 0. Calls still ringing at the end are counted and reported. |

- `/healthz` is no proof during an overload. It is served next to the SIP loop, so it can answer while SIP stands still.
- L4 and L5 come last. The tests of the AS already check the sender rule and the planned stop without load, so these two only add numbers.
- L4 needs a second sender address on one machine. On Linux, any address in 127.0.0.0/8 works. A packet that forges the address of the core cannot be told apart (decision D4), so L4 does not test that.

### 5.3 With and without the AS

QR-031 asks for at most 50 ms more setup time at the 95th percentile, with at least 100 attempts. Both are proposed values. This needs the real core, so the lab measures it, not `robotelos-load`:

- Two callers are the same except for the filter rule: one has the rule for the AS, the other has none. A second run does the same for two people called.
- Calls alternate between the two, so a slow moment of the machine hits both alike.
- Time from INVITE to 200 is compared. 180 is reported separately, because the lab phone decides when it rings.
- 100 answered calls for each caller. p50, p95 and p99 for each, the difference of the two p95 values, the number of failed calls and the hardware go into a report next to the result file.
- SIPp can write one response time per call (`-trace_rtt`). Its documentation does not state the unit or the columns, so the first step is to check them against a known delay.
- It runs on request, not for every pull request. Before the first run, the same two callers without any rule must show no difference; otherwise the measurement itself is wrong.

### 5.4 Limits of the result

- **QR-034** (phone calls stay available under overload and stop) is only partly covered: L3 and L5 for the AS alone, and the case "runs but does not react" for one call on the real core. That no call between people is lost under load needs load through the real core, and the limits per tenant need the assistant. Both stay open in plan item 6.3.
- A load test on one machine measures the AS, not a network or an operator's core.
- L1 to L5 do not show how the core behaves under load.
- Two servers behind one address, and one server failing while calls come in, stay part of the test with two servers that the IMS design asks for before an operator pilot.
- The current result format has fields for conversations (events, deliveries, reordered). The order of messages has no meaning across calls, so the SIP scenarios must report it as "not checked", never as zero.

### 5.5 Where the code goes

| Part | Place |
| --- | --- |
| SIP templates, expected messages and checks | a new package under `protocol/loadtest` |
| Command | `robotelos-load sip`, its own subcommand, because it needs no conversation server, token or agent |
| Schedule, histogram, record, verdict | reused from `protocol/loadtest` |
| Step mode | for SIP only |

No new dependency, and no change to the rule that only `ims/isc` imports sipgo. CLI, MCP and UI: no change, because these are tools for developers and CI.

## 6. Order

| Step | Content | Needs |
| --- | --- | --- |
| 1 | The lab runs the product instead of the relay; AS answers 500 (#542, second pull request) | the AS on `main` |
| 2 | The grade respects the profile (#545) | nothing |
| 3 | The lab writes the result file (not built) and the runner grades it (built); takes over the reusable part of pull request 487 (robotelos/robotelos#587) | 1, 2 |
| 4 | Answered calls, both subscribers, CANCEL, 5xx (#539). The other failure cases (#540). A second service in the chain (#603). Built before step 3, so their results are only in the output of the proof | 3 |
| 5 | L1 with the correctness check in CI (robotelos/robotelos#588) | the AS on `main` |
| 6 | L2 and L3 (robotelos/robotelos#589) | 5 |
| 7 | L4 and L5 (robotelos/robotelos#590) | 5 |
| 8 | With and without the AS (robotelos/robotelos#591) | 4 |

Steps 2 and 5 can start in parallel with the others. Each step writes its failing test first.

## 7. Changes to existing issues and documents

Done on 2026-12-16 in the issue texts:

- **robotelos/robotelos#542** said that the lab call "is answered". Answered calls moved to #539 (decision T5).
- **robotelos/robotelos#539** asked that ACK, BYE and later changes of a call pass the AS. Decision D2 says the opposite: they must not reach the AS.
- **robotelos/robotelos#540** got the AS that does not react, the 500 answer for calls to a subscriber, and the restart while the phone rings.
- **robotelos/robotelos#545 and #546** named pull request 458 as open. It is closed; its content reached `main` with pull request 486.

Still to do:

- **Pull request 487** stays a draft until step 3, which takes over its reusable part. Then it is closed.
- The [IMS design](design-ims-application-server.md), section 7, gets the new division of the lab cases with the first pull request of #542. The [measurement design](measurement-design.md) gets the SIP scenarios with step 5.

## 8. Risks

- **A green lab on one core says nothing about another core.** The verdict names the core and its version.
- **The lab is slow.** It builds the core for each run. The issue robotelos/robotelos#541 covers part of this.
- **UNKNOWN:** whether the load tool can send faster than the AS can read on one machine. If it cannot, the result is a lower bound, and the record must say so.
