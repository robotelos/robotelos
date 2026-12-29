---
id: CON-013
type: constraint
title: "Personal assistant communicates only with its owner in this release scope"
status: draft
created: 2026-12-19
updated: 2026-12-29
sources: ["[[raw/sources/SRC-017-personal-assistant-product-epic-and-daily-life-journeys]]"]
related: ["[[FR-150-prepare-owner-controlled-handoffs-for-external-tasks]]","[[FR-130-receive-and-manage-authorized-offline-notifications]]","[[FR-135-continue-personal-work-across-modalities-and-channels]]"]
tags: [constraint]
category: organizational
---

# Personal assistant communicates only with its owner in this release scope

**Constraint.** In the first personal assistant journeys, communication is restricted to the authenticated owner. No outbound messages, emails, invitations or calls to friends, companies or other third parties. Drafts are handed to the owner, who can supply replies; authorized read-only sources and separately permitted structured service actions are not prohibited. Research-only journeys do not purchase or switch contracts. Mandatory E2E tests use simulated services. One exception: the owner may bring the assistant into a call or a group conversation. The others there hear its answers, and only the owner instructs it or approves ([ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decisions 3 and 5, [#1075](https://github.com/robotelos/robotelos/issues/1075)). Outbound contact stays excluded.

**Rationale / origin.** Owner's explicit scope clarification for [#592](https://github.com/robotelos/robotelos/issues/592), 2026-12-19. This limits the personal-assistant epic, not the platform's separate carrier communication or collaborative-agent goals.

**Impact.** [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]], [[FR-130-receive-and-manage-authorized-offline-notifications]], [[FR-135-continue-personal-work-across-modalities-and-channels]], [[FR-148-research-current-information-with-verifiable-sources]], [[FR-149-compare-eligible-offers-and-their-total-costs]], [[FR-150-prepare-owner-controlled-handoffs-for-external-tasks]], [[QR-044-personal-context-and-notifications-respect-user-control]].
