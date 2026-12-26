---
id: EIF-007
type: external-interface
title: LiveKit
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-007-robotelos-external-integrations-2026-12-08]]"]
related: ["[[CTX-001-robotelos-platform-scope]]", "[[BB-009-voice-gateway]]", "[[FR-007-talk-to-agents-by-voice]]", "[[DR-042-voice-barge-in-heard-state-v3b-and-turn-detection-v3c]]"]
tags: [external-interface]
partner: "LiveKit media server (WebRTC rooms and agent dispatch)"
tier: demand
short-title: "LiveKit"
flows:
  - { data: "Caller audio from the room", direction: "inbound", format: "WebRTC through the LiveKit server SDK", trigger: "A person speaks in a call", label: "audio" }
  - { data: "Agent speech and captions", direction: "outbound", format: "WebRTC audio, data channel", trigger: "The agent answers", label: "speech, captions" }
  - { data: "Job offers for new calls", direction: "inbound", format: "LiveKit agent dispatch", trigger: "A call starts", label: "dispatch" }
---

# LiveKit

**Purpose.** Connects phone and browser calls to Robotelos, so a person can talk to an agent and see captions.

**Flows.** The voice gateway ([[BB-009-voice-gateway]]) joins the call's room, turns speech into conversation messages, plays the agent's answers and records what the person actually heard ([[DR-042-voice-barge-in-heard-state-v3b-and-turn-detection-v3c]]).

**Belongs to.** [[CTX-001-robotelos-platform-scope]]

> [!note] Open points
> None.
