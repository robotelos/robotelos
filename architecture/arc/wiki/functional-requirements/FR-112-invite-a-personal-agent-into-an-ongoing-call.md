---
id: FR-112
type: functional-requirement
title: "Invite a personal agent into an ongoing call"
status: draft
created: 2026-12-12
updated: 2026-12-16
sources: ["[[raw/sources/SRC-010-vendor-neutral-ims-assistant-issue-449]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: feature
parent: ["[[FR-007-talk-to-agents-by-voice]]"]
building-blocks: ["[[BB-009-voice-gateway]]"]
priority: Should
lane: backbone
order:
goal: ["[[GOAL-006-voice-conversations-as-reliable-as-text]]"]
delivery:
delivery-checked:
---

# Invite a personal agent into an ongoing call

## Story

As a [[STK-002-customer-or-represented-party]] I want to bring my personal assistant into an existing telephone conversation and dismiss it when I no longer need it, so that both people can keep talking on the same telephone call.

**PROBLEM / GOAL**

A personal assistant should be available inside a normal telephone call, not only in a dedicated voice-bot call. The other caller need not have an account or app. A call may remain entirely human-to-human.

**Success metric(s).**

All mandatory end-to-end scenarios pass: ordinary call without AI; authorized join; spoken exchange; dismiss and continue; hang-up. Call continuity and latency are measured in [[QR-030-ai-failure-does-not-end-the-human-call]] and [[QR-031-ims-integration-adds-bounded-latency]].

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given an eligible established two-person call, when neither person activates an assistant, then both people can converse normally and no AI participant or AI audio-processing session is started.
- Given the same established call, when the subscriber explicitly requests their assistant and the required participation permissions are satisfied, then the assistant is identified to the participants and can hear and speak in the call.
- Given the assistant is active, when the subscriber dismisses it, then the assistant stops participating and both humans can continue the same call without redialing.
- Given the human call ends, when teardown is observed, then the assistant's participation ends; authorized durable work follows [[FR-115-continue-authorized-work-after-the-call]].

- Given activation is pending or a participation controller fails, when the subscriber retries or dismisses the assistant through an authenticated channel, then the service returns the same logical participation status or an explicit pending/unavailable result, never starts a duplicate assistant, and preserves the human call. A fresh authorized invitation after safe cleanup may start a new participation. Seamless recovery of the interrupted AI speech is not required in the initial profile.

**Scope.** One personal assistant invited into a supported two-person call; excludes arbitrary call interception, a full IMS core/MMTel replacement and multi-assistant coordination.

## Hierarchy

- **Parent:** [[FR-007-talk-to-agents-by-voice]].
- **Children:** [[FR-113-authorize-and-bind-a-personal-agent]], [[FR-114-join-and-leave-with-native-telephony-media]], [[FR-115-continue-authorized-work-after-the-call]], [[FR-116-integrate-the-ai-service-into-an-ims-network]].

> [!note] Open points
> An authenticated activation API is the proposed first mechanism; device UI, DTMF, wake word and IMS Data Channel are optional follow-ups.

## History

Proposed in [implementation epic #449](https://github.com/robotelos/robotelos/issues/449).
