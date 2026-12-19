---
id: SRC-015
type: source
title: "Principal-aware shared agent definitions and owner direction"
status: ingested
created: 2026-12-16
updated: 2026-12-16
tags: [source]
source-type: ticket
origin: https://github.com/robotelos/robotelos/issues/640
captured: 2026-12-16
sha256: n/a
ingested-pages: ["[[GOAL-022-personalize-shared-agent-definitions-at-scale]]","[[FR-137-serve-personalized-instances-from-shared-agent-definitions]]","[[FR-138-resolve-typed-personalization-and-conditional-capabilities]]","[[FR-139-preserve-represented-principal-through-execution]]","[[FR-140-resolve-principal-bound-resources-with-current-authority]]","[[FR-141-manage-personal-assistant-preferences]]","[[QR-046-personalization-is-isolated-and-reproducible]]","[[QR-047-personalization-does-not-multiply-deployments]]","[[SOL-017-principal-aware-agent-instance-resolution]]","[[GOAL-018-persistent-agent-identity-memory-and-context]]","[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]","[[GOAL-015-economical-operation-at-scale]]","[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]","[[FR-127-discover-and-resume-the-primary-assistant-conversation]]","[[FR-134-upgrade-an-assistant-without-losing-identity-or-work]]","[[FR-113-authorize-and-bind-a-personal-agent]]","[[FR-135-continue-personal-work-across-modalities-and-channels]]","[[QR-043-long-lived-assistants-remain-efficient-and-portable]]","[[QR-044-personal-context-and-notifications-respect-user-control]]","[[SOL-014-standards-based-ims-assistant-with-external-media]]","[[SOL-015-dependency-aware-agent-progressive-delivery]]","[[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]]"]
---

# Principal-aware shared agent definitions and owner direction

Owner requires one shared concierge definition with verified principal-specific identity, name, personalization and resource resolution. Source inspection at robotelos [9de33017](https://github.com/robotelos/robotelos/tree/9de3301792a8c4dd0c524aa3509fcc6a8567b2ba) covers ADRs 0023/0025/0029, configuration provider, engine types, MCP connection lookup and account identity; read, not run.

## Decisions while grilling
- One shared definition rather than per-person definitions; principal identity is propagated, personalization is dynamic.
- Preserve identity/release contracts and separate personalization from authority. The schema, snapshot boundary, broker and rollout exception remain proposed in [#642](https://github.com/robotelos/robotelos/issues/642).
- Source review exposes [#521](https://github.com/robotelos/robotelos/issues/521) gateway identity prerequisite and [#410](https://github.com/robotelos/robotelos/issues/410) isolation work.

## Closing round
Open for ADR review: exact instance key and environment continuity, allowed parameter schema and refresh boundaries, personal credential source and compatibility with #450, operator call identity contract. No unreviewed decision recorded as accepted.
