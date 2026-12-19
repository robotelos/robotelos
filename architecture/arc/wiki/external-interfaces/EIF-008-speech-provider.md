---
id: EIF-008
type: external-interface
title: Speech provider
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-007-robotelos-external-integrations-2026-12-08]]"]
related: ["[[CTX-001-robotelos-platform-scope]]", "[[BB-009-voice-gateway]]", "[[QR-010-voice-turns-answer-quickly]]", "[[QR-012-speech-is-understood-correctly]]"]
tags: [external-interface]
partner: "Speech-to-text and text-to-speech service: LiveKit Inference or Speaches; ElevenLabs for the voice catalog"
tier: supply
short-title: "Speech provider"
flows:
  - { data: "Caller audio to transcribe; agent text to speak", direction: "outbound", format: "Streaming WebSocket (LiveKit Inference) or OpenAI-compatible HTTP (Speaches)", trigger: "Each voice turn", label: "audio, text" }
  - { data: "Transcripts and synthesized audio", direction: "inbound", format: "Same", trigger: "Streaming replies", label: "transcripts, audio" }
  - { data: "Available voices", direction: "inbound", format: "ElevenLabs HTTP API", trigger: "Control plane builds its voice catalog", label: "voices" }
---

# Speech provider

**Purpose.** Turns speech into text and back for voice conversations.

**Flows.** The voice gateway chooses the provider by configuration: LiveKit Inference (default) or Speaches, a local server with OpenAI-compatible endpoints. The control plane reads the list of selectable voices from the ElevenLabs API; ElevenLabs is a voice catalog only, not a speech provider of the gateway ([[raw/sources/SRC-007-robotelos-external-integrations-2026-12-08]], closing round Q5).

**Belongs to.** [[CTX-001-robotelos-platform-scope]]

> [!note] Open points
> None.
