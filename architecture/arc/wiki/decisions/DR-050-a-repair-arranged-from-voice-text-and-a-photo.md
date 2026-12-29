---
id: DR-050
type: decision-record
title: A repair arranged from voice, text and a photo
status: draft
created: 2026-12-27
updated: 2026-12-27
sources: ["[[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]"]
related: []
tags: [decision-record, adr-0057]
aliases: ["ADR 0057"]
kind: architecture
decided: 2026-12-23
decision-makers: []
consulted: []
informed: []
drivers: ["[[FR-135-continue-personal-work-across-modalities-and-channels]]", "[[FR-149-compare-eligible-offers-and-their-total-costs]]", "[[FR-150-prepare-owner-controlled-handoffs-for-external-tasks]]"]
amends: []
superseded-by: []
---

# A repair arranged from voice, text and a photo

> follows [[MADR]]. Mirrors robotelos [ADR 0057](https://github.com/robotelos/robotelos/blob/main/docs/adr/0057-a-repair-arranged-from-voice-text-and-a-photo.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

A household repair starts by voice and needs a photo of the type label, a comparison of services, an inquiry, the answers and an appointment, while the assistant contacts nobody but its owner.

Details: [ADR 0057](https://github.com/robotelos/robotelos/blob/main/docs/adr/0057-a-repair-arranged-from-voice-text-and-a-photo.md), section "Context".

## Considered Options

- The image goes to the interpreter model
- A photo is a message part read by a capability (chosen)
- A separate safety-advice capability
- Booking through a provider interface

The reasons for and against each are in [ADR 0057](https://github.com/robotelos/robotelos/blob/main/docs/adr/0057-a-repair-arranged-from-voice-text-and-a-photo.md).

## Decision Outcome

A photo is a referenced part of the owner's message, read by `photos.read`, which keeps facts written on it apart from guesses. Safety steps come first, from a narrator rule. Services are compared with `offers.compare`, the inquiry is a draft the owner sends, answers come back as the owner's handoff (`quotes.record`), offered times are checked against busy times of the calendar, and an appointment is entered only after the owner's yes.

- **robotelos status:** Accepted
- **Implemented:** yes (three slices; an appointment from a quote of another goal waits for robotelos#981)

## More Information

Status line of the ADR: Accepted, 2026-12-25. The owner accepted the recommendation of each of the nine decisions, one by one. How it is tested: the plan section the ADR names, in [[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]].
