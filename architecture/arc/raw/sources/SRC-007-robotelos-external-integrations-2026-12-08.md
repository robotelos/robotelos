---
id: SRC-007
type: source
title: Robotelos external integrations (2026-12-08)
status: ingested
created: 2026-12-08
updated: 2026-12-08
tags: [source]
source-type: document
origin: raw/ingested/robotelos-external-integrations-2026-12-08.md
captured: 2026-12-08
sha256: eaf0391671734378f657dc676fc6e30f0f34bfbe5b9cafd65c047f825e6543c4
ingested-pages: ["[[EIF-001-model-provider]]", "[[EIF-002-mcp-servers]]", "[[EIF-003-ai-assistant-mcp-client]]", "[[EIF-004-identity-provider]]", "[[EIF-005-secret-and-key-backend]]", "[[EIF-006-capability-provider]]", "[[EIF-007-livekit]]", "[[EIF-008-speech-provider]]", "[[EIF-009-agent-substrate]]", "[[EIF-010-telemetry-backend]]", "[[EIF-011-kubernetes-api]]", "[[EIF-012-container-registry]]", "[[CTX-001-robotelos-platform-scope]]"]
---

# Robotelos external integrations (2026-12-08)

Extract of the external systems Robotelos talks to, from its configuration variables, integration code and ADRs, at the current main.

## Closing round
1. PostgreSQL inside the boundary or external? → Inside: Robotelos owns its schema and both databases; they stay deployment nodes ([[DN-004-control-database]], [[DN-005-data-database]]).
2. Channels (WhatsApp, Teams, telephony) as planned interfaces now? → No, add them when a channel gateway exists; [[CTX-001-robotelos-platform-scope]] names them as not built.
3. Tenant backend for party identity (ADR 0036) now? → No, add it when that slice starts.
4. Capability providers: one generic page or one per service? → One generic page, [[EIF-006-capability-provider]].
5. ElevenLabs: planned speech provider or catalog only? → Catalog only until the owner says otherwise ([[EIF-008-speech-provider]]).

## Decisions while grilling
- The owner accepted all five recommendations of the closing round (2026-12-08).
