---
id: DT-005
type: domain-term
title: Conversation
status: draft
created: 2026-12-08
updated: 2026-12-29
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]"]
related: []
tags: [domain-term]
aliases: []
translations: {}
bounded-context: Data plane engine
agreed: false
stereotype: 
---

# Conversation

**Definition.** The durable exchange between people and agents: an ordered journal of events with members, outliving any single piece of work.

**In context.** Accepted work is independent of any client or protocol session (PRD invariant 3).

**Distinguish from.** A channel or protocol session, which only attaches to it, and a Goal, which belongs to its owner and not to the conversation it was asked in.
