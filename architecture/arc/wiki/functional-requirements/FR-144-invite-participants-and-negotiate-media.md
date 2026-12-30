---
id: FR-144
type: functional-requirement
title: "Invite participants and negotiate media"
status: draft
created: 2026-12-17
updated: 2026-12-17
sources: ["[[raw/sources/SRC-016-carrier-multimedia-communications]]"]
related: ["[[SOL-014-standards-based-ims-assistant-with-external-media]]"]
tags: [functional-requirement]
stereotype: agile
level: story
parent: ["[[FR-142-provide-programmable-multimedia-communication]]"]
building-blocks: ["[[BB-009-voice-gateway]]","[[BB-002-data-plane]]"]
priority: Should
lane: platform
order:
goal: ["[[GOAL-023-programmable-carrier-multimedia-access]]"]
delivery:
delivery-checked:
---

# Invite participants and negotiate media

## Story
As a [[STK-002-customer-or-represented-party]] I want to invite authorized humans or agents into a communication session and use supported audio, video, screensharing or data.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Admit or remove the identified participant only with current permission and provider capability. Confirm actual media/lifecycle state, not just request acceptance.
- In a qualified conference profile, multiple native and web participants exchange negotiated media. Publish and subscribe only to permitted tracks; distinguish a mixed feed from independent streams.
- Reject or visibly negotiate an allowed downgrade for unsupported codecs, tracks or access types.
- Detaching AI does not release unrelated human legs. Native call participation follows [[FR-114-join-and-leave-with-native-telephony-media]].

## Hierarchy
- **Parent:** [[FR-142-provide-programmable-multimedia-communication]].
- **Children:** none.

## History
[Product proposal #697](https://github.com/robotelos/robotelos/pull/697).
