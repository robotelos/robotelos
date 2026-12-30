# ADR 0040: Test-call audio is recorded only at the simulated caller and never stored in the product

- **Status:** Accepted, 2026-12-06. The owner approved the design and the limits (120 s per call, 7 days, 50 MB per CI run, `--environment local` only until a DPIA exists) in chat on 2026-12-06.
- **Implemented:** no. Nothing of this is built.
- **Date:** 2026-12-06
- **Scope:** Where audio of an end-to-end test call may be recorded, where the files may live, and who may switch it on. Not real customer calls, not the choice of speech services, not the format of the report.
- **Depends on:** [ADR 0004](0004-retention-erasure-and-gdpr.md), decisions 12 and 13. Builds on [design-one-e2e-runner.md](../architecture/design-one-e2e-runner.md).
- **Evidence:** ADR 0004 and the paths named in [design-e2e-audio-recording.md](../architecture/design-e2e-audio-recording.md) were read on 2026-12-06. Nothing was run.
- **Design:** [design-e2e-audio-recording.md](../architecture/design-e2e-audio-recording.md).

## In short

**Problem.** A failed voice test run leaves a transcript, but nobody can listen to it, and [ADR 0004](0004-retention-erasure-and-gdpr.md) says the product stores no audio.

**Options.**

- Record in the gateway
- Record in the product and store it
- Record only at the simulated caller

**Decision.** Only the simulated caller in the test runner records, because it is the only place with both directions on one clock. Recording needs two switches, an environment variable and a request flag, and the product itself never stores audio.

## Context

A failed voice run in the scenario runner leaves a timeline and a transcript, but nobody can listen to it. ADR 0004, decision 12, says that no audio frames are stored by the product: "Only durable turns, decisions and Operations are stored; no audio frames, partial transcripts or token deltas". Decision 13 says that the telephony recording case "will need" a data protection impact assessment (DPIA). A recording feature must not widen either.

In a test call both directions meet in one place: the simulated caller (`voice/caller`) hears the agent (16 kHz) and speaks as the person (24 kHz), and it sees the arrival time of every sample. The gateway sees the same audio but also serves real calls.

## Decision

1. **Only the simulated caller process records.** It is the only place with both directions on one clock. The gateway, PostgreSQL and the report store never receive audio.
2. **Two switches, both needed.** The caller process allows recording with the environment variable `CALLER_RECORDING=on`, and the request that starts the call asks for it with a field. A deployed caller cannot be switched into recording by a request alone.
3. **Limits.** 120 seconds of audio per call (the recorder stops and reports truncation), 7 days retention of CI artifacts, 50 MB per CI run.
4. **No recording against shared environments until a DPIA exists.** `robotelos test run --record-audio` is refused unless `--environment local`. This follows ADR 0004, decision 13.
5. **The files are fetched over the caller's API with the caller token.** They are not written to a shared volume by the caller and not sent to the product.
6. **CI uploads recordings only when the job failed.** A green run uploads nothing.
7. **What is recorded is test audio.** The fake speech services say a 440 Hz tone, so a recording of a chain run proves timing and not content. A later step may use real synthetic speech from the local speech profile; it still records only at the caller.

## Consequences

- Decision 12 of ADR 0004 holds: the product stores no audio. The recorder is test tooling.
- A recording of a real person's call is not possible with this feature. If it is ever wanted, that needs a new decision after a DPIA.
- The runner and the caller gain one flag and one request field each.

## Not decided here

- Recording of the gateway side or of real calls.
- Storing recordings in a durable report store.
- An HTML viewer (task B6) and real speech (task B7) in the design document.

## Risks

- Agent audio times are arrival times at the caller, so network jitter shows as gaps. The recording is evidence of what the caller heard, not of what the gateway sent.
- Size: 32 KB per second for the agent (16 kHz) and 48 KB per second for the person (24 kHz); with the stereo mix a full 120 s call is about 17 MB. The 120 s cap bounds it.
- A person could point the caller at a shared environment by hand. The runner flag refuses it; the caller itself cannot tell, so decision 2 is a process-level allow.
