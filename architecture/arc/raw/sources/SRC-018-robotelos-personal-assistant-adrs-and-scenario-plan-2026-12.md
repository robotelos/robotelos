---
id: SRC-018
type: source
title: "Robotelos personal assistant ADRs and scenario plan 2026-12-26"
status: ingested
created: 2026-12-27
updated: 2026-12-27
tags: [source]
source-type: document
origin: raw/ingested/robotelos-personal-assistant-adrs-and-scenario-plan-2026-12-26.md
captured: 2026-12-27
sha256: 779add6572b7614679f86044e8722bb83cfd00b4402a0b1c04eb3fe7e6d7ad1b
ingested-pages: ["[[DR-045-unattended-work-observations-wake-standing-goals-repeat-an-u]]","[[DR-046-read-state-per-person-shared-by-their-devices-and-notificati]]","[[DR-047-widgets-generated-from-capability-results-and-buttons-that-a]]","[[DR-048-offers-read-by-a-browser-agent-where-a-source-has-no-interfa]]","[[DR-049-dates-read-from-documents-the-owner-shares]]","[[DR-050-a-repair-arranged-from-voice-text-and-a-photo]]","[[DR-051-a-graph-of-the-things-that-capabilities-return]]","[[FR-128-manage-independent-activities-while-conversing]]","[[FR-129-receive-durable-agent-initiated-messages]]","[[FR-130-receive-and-manage-authorized-offline-notifications]]","[[FR-131-manage-ongoing-responsibilities-and-scheduled-work]]","[[FR-135-continue-personal-work-across-modalities-and-channels]]","[[FR-136-use-a-reference-personal-assistant-through-public-interfaces]]","[[FR-148-research-current-information-with-verifiable-sources]]","[[FR-149-compare-eligible-offers-and-their-total-costs]]","[[FR-150-prepare-owner-controlled-handoffs-for-external-tasks]]","[[ISS-003-mirror-adrs-0041-to-0051-and-0058]]","[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]","[[GOAL-017-continuous-evidence-based-agent-improvement]]"]
---

# Robotelos personal assistant ADRs and scenario plan 2026-12-26

Copies of the accepted ADRs of epic [robotelos#592](https://github.com/robotelos/robotelos/issues/592) (0052 to 0057, 0059) and of the E2E scenario plan from robotelos main, for [robotelos#976](https://github.com/robotelos/robotelos/issues/976). Genericity findings in GitHub: [robotelos#990](https://github.com/robotelos/robotelos/issues/990) to [robotelos#995](https://github.com/robotelos/robotelos/issues/995).

## Closing round

1. Copy the "Acceptance evidence" table of robotelos#592 into FR-126, or link it? → Link it; GitHub stays the source (owner, 2026-12-27).
2. File the genericity findings robotelos#990 to #995 as wiki Issues, or keep them in GitHub? → Keep them in GitHub, linked from FR-149 and here (owner, 2026-12-27).
3. Link GOAL-017 to the live evaluation and the baselines (plan 3.57, 3.58), with targets later? → Yes (owner, 2026-12-27).

## Decisions while grilling

1. Mirror only the ADRs of the epic, 0052 to 0057 and 0059; the gap of ADRs 0041 to 0051 is recorded, not filled now (owner, 2026-12-26).
2. The plan sections 3.20 to 3.58 are a source that the functional requirements link, with the tests that show them; no page per scenario (owner, 2026-12-27).
3. No new stories for the new capabilities (photo, dates from documents, appointment after a yes, widgets): they are added as acceptance criteria and links to the existing requirements (owner, 2026-12-27).
4. No delivery state on the story requirements now: only evidence is linked; a delivery state needs an Implement run with a criterion table (owner, 2026-12-27).
