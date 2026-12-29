---
id: FR-098
type: functional-requirement
title: A real LiveKit test call keeps what the agent said
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-263]
stereotype: agile
level: story
parent: ["[[FR-007-talk-to-agents-by-voice]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# A real LiveKit test call keeps what the agent said

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **a real LiveKit test call to keep what the agent said**, so that **a failed voice test can be heard from both sides**.

Issue: [robotelos#263](https://github.com/robotelos/robotelos/issues/263).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given CALLER_RECORDING=on, a local stack with the real LiveKit person, and a call started with record: true, when the agent speaks and the call ends, then the recording lists agent: true, agent.wav and mix.wav can be fetched, and agent.wav contains the agent's speech. (Local stack run; not part of CI.)
- Given a fake track that delivers agent audio after Join, when the person's test runs under the voice_native tag, then the sink receives the samples at 16 kHz, and the arrival times never go back.
- *(negative)* Given the sink was set and Leave has returned, when the track delivers more audio, then the sink receives nothing more.
- *(negative)* Given a call started without record: true, when the agent speaks, then no sink is set, the recording is not written, and the existing voice tests pass unchanged.

## Hierarchy

- **Parent:** [[FR-007-talk-to-agents-by-voice]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
