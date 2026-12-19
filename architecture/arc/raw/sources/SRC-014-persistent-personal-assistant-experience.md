---
id: SRC-014
type: source
title: "Persistent personal assistant experience research and owner direction"
status: ingested
created: 2026-12-16
updated: 2026-12-16
tags: [source]
source-type: ticket
origin: https://github.com/robotelos/robotelos/issues/592
captured: 2026-12-16
sha256: n/a
ingested-pages: ["[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]","[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]","[[FR-127-discover-and-resume-the-primary-assistant-conversation]]","[[FR-128-manage-independent-activities-while-conversing]]","[[FR-129-receive-durable-agent-initiated-messages]]","[[FR-130-receive-and-manage-authorized-offline-notifications]]","[[FR-131-manage-ongoing-responsibilities-and-scheduled-work]]","[[FR-132-inspect-and-control-persistent-assistant-memory]]","[[FR-133-control-assistant-autonomy-and-lifecycle]]","[[FR-134-upgrade-an-assistant-without-losing-identity-or-work]]","[[FR-135-continue-personal-work-across-modalities-and-channels]]","[[FR-136-use-a-reference-personal-assistant-through-public-interfaces]]","[[QR-041-responsive-conversations-during-background-work]]","[[QR-042-reliable-offline-updates-and-activity-attribution]]","[[QR-043-long-lived-assistants-remain-efficient-and-portable]]","[[QR-044-personal-context-and-notifications-respect-user-control]]","[[QR-045-assistant-upgrades-preserve-accepted-work]]","[[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]]","[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]","[[GOAL-010-agents-proactively-fulfill-ongoing-responsibilities]]","[[GOAL-018-persistent-agent-identity-memory-and-context]]","[[FR-002-converse-with-agents-from-any-client]]"]
---

# Persistent personal assistant experience research and owner direction

Owner requested capture of the persistent personal-agent interaction review, tracked in [#592](https://github.com/robotelos/robotelos/issues/592) and [#593–598](https://github.com/robotelos/robotelos/issues/593). Research inputs: [Meta Muse](https://ai.meta.com/muse/), [OpenAI Dots](https://help.openai.com/en/articles/20001530-getting-started-with-your-dot/), [Google Gemini Agent](https://support.google.com/gemini/answer/19051148?hl=en), and source inspection of robotelos [7ef8fe2](https://github.com/robotelos/robotelos/tree/7ef8fe2ae10d8e04b7e49bd530ec011f0971a61a). Product behavior is inspiration, not proof of proprietary implementations. No verbatim source file is mirrored.

## Closing round

Owner requested issues, goals, functional requirements and solution strategy. Specific identity schema, upgrade semantics, S34 activation, notification/memory policies and numerical targets remain proposals; #294 and #450 authority gates remain intact.

## Decisions while grilling

- Reuse current engine, journal and existing goal/concern work; opt-in personal profile does not replace other modes.
- Keep user-facing requirements distinct from proposed realization; no new ADR accepted by this capture.
