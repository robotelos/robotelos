# ADR 0056: Dates read from documents the owner shares

- **Status:** Accepted, 2026-12-23. The owner accepted the recommendation of each of items 1 to 8, one by one.
- **Implemented:** 2026-12-23, in three slices: `documents.dates` (plan 3.41), `documents.correct` (3.42), and the weekly view told once with private items counted where others read along (3.43). For decision 5 the engine keeps per standing goal what it told (`taskplanner.News`, `robotelos_standing_told`), and, as the owner chose on 2026-12-23, one standing goal has a calendar and event keys together.
- **Date:** 2026-12-23
- **Scope:** How the assistant reads dates, deadlines and things to bring from documents the owner shares (school letters, club schedules, appointment letters), finds conflicts with the owner's calendar, prepares a weekly view, keeps a correction the owner makes, and tells only the owner.
  - Out of scope: attachments in the chat protocol, a general file store, long-term memory (#596), and any message to the school, a club, a practice or a family member.
- **Answers:** robotelos/robotelos#785 (PA-J06, coordinate everyday family life). Nothing in Robotelos reads a document today.
- **Depends on:**
  - plan section 3.14 (goal manager, task planner, behavior tree, capability graph);
  - 3.29 (`CapabilityDef.Spans` and the overlap check of a briefing);
  - ADR 0052 (standing goals on a calendar, rounds woken by an observation);
  - ADR 0055 (values grounded in the text a source returns).
- **Evidence:** the code on `main` on 2026-12-23.

## In short

**Problem.** School letters and club notices hold dates a family must plan around, but nothing read documents, and an owner's correction was not kept.

**Options.**

- Documents uploaded into the conversation
- A document source capability reading folders the owner shared (chosen)

**Decision.** `documents.dates` reads only folders the owner shared and keeps a value only if it is written in the document text. Conflicts come from the existing overlap check. A weekly view is a standing goal that tells only what is new; `documents.correct` keeps the owner's correction. Items from private documents are not told where others read along.

## Context

### What exists

- **Briefings with overlaps.** A standing goal on a calendar (07:00 on weekdays) plans a round that reads capabilities. A capability that declares `Spans` gives code the start, end and holder of each item, and code lists the items that hold the same person at the same time (`engine/spans.go`). PA-J01 runs this over a calendar and a task list.
- **Rounds woken by an event.** A standing goal can fall due when its observation key changes (ADR 0052 decision 7, signed ingress).
- **Grounding.** The page agent (ADR 0055) keeps a value only when it is written in the text the source returned, near what it belongs to.
- **Owner-only delivery.** Notifications go to the principal of the goal; nothing in the product catalog writes to another person.

### What is missing

- A source of documents: nothing reads a PDF or a letter.
- A way to keep the owner's correction ("the trip is on the 14th, not the 12th") so that the next weekly view uses it.
- A rule for what of a family document may be said where others read along.

## Decisions

1. **Documents are read through a source capability, not uploaded into the conversation.** `documents.dates` (QUERY) reads the folders the owner shared with the assistant through a document source the operator wires, as `offers.compare` reads a source of offers. The planner calls it with a span of days and, if the person names them, words that narrow it ("school", "football"). It returns dated items: title, kind (`event`, `deadline`, `holiday`, `bring`), day, start and end time when stated, who it concerns, things to bring, and where it came from (document, page, the quote it was read from).
   - *Recommended*, because it needs no change to the protocol, the SDK or the engine, and the capability graph holds: one more QUERY with typed outputs.
   - *Alternative:* (a) attachments on a chat message, stored by Robotelos. A larger change to protocol, SDK and storage; it belongs in its own epic if wanted.

2. **The owner decides what may be read.** The source reads only folders the owner shared (an allow-list kept by the source, changed by the owner, never by the model). An item from a document the owner marked private is returned only to a run the owner started; any other run learns nothing of it, not even a count. A run that no person started reads nothing. The source never writes, sends or shares a document.
   - *Recommended*, because family documents hold other people's data; the owner's choice is the only basis for reading them.

3. **Every value is grounded in the document text.** Extraction is done by the source's provider (a document model, simulated in tests). Code then keeps a day, a time, the person it concerns or a thing to bring only if it is written in the quote, and the quote only if it occurs in the text of that page, names the item with a word of its title and writes no other day (a quote of two days is a part of a schedule, whose day or time may belong to the other line). A day without a year is read after the document's date, from a month before it on, so that a December letter that names 14 January means the January after it; a day that cannot be read is dropped, never guessed. An item that loses its day is left out with a reason. The names of months, weekdays and hours come from the Unicode CLDR, for every language it holds complete data for, not from word lists in code (owner decision of 2026-12-24, robotelos/robotelos#928).
   - *Recommended*, because a misread date sends a child to the wrong place; only a check that does not trust the model holds. It is ADR 0055 decision 5 applied to documents.

4. **Conflicts come from the existing overlap check.** `documents.dates` declares `Spans` (start and end) like the calendar does, without a holder: an item names whom it concerns (a child, a team), not whose time it takes up, so its events are compared with every time of the person's own. A round that reads both gets the conflicts (pickup at 15:30 and the dentist at 15:15 for the same parent) from code, with both sources.
   - *Recommended*: no new mechanism.

5. **The weekly view and change alerts are standing goals.** The weekly view is a standing goal on a calendar (Sunday 18:00, for example) whose round reads `documents.dates` for the next week and the calendar. A new or changed document in a shared folder is an observation of the folder's key, which brings a round forward (ADR 0052). The round tells only what is new or changed since the last view; the same item is never told twice.
   - *Recommended*, because both exist and are tested for "no trigger twice or lost".
   - *Alternative:* (a) a watch over a digest of the folder. Possible, but it polls a source that can tell when it changes.

6. **A correction is kept by the source, as the owner's own note.** "The trip is on the 14th" becomes one step of `documents.correct` (ACTION, retry-safe): it stores the owner's correction next to the item (the item, the field, the new value, the owner's words). Later reads return the corrected value with the source "owner" next to the document's quote. A goal that is running is revised as any change in words is.
   - *Recommended*, because the correction must outlive the run, and memory with provenance (#596, #773) does not exist yet. The note writes only into the owner's own source.
   - *Alternative:* (a) wait for #596. The weekly view would repeat the wrong date until then.

7. **What is said where others read along.** In a conversation where only the owner is, everything is told. Where other people are present, items from private documents are not told, only that there are private items; the existing rule of #597 (told only when the person is alone) is applied per item.
   - *Recommended*.

8. **Tests play everything.** Synthetic school letters as page text, a scripted document provider, the calendar of PA-J01. Mandatory: a date read correctly with its quote; a date the provider reports that is not in the text (dropped); a letter without a year; the pickup and dentist conflict; a private document in a shared conversation; the owner's correction used by the next weekly view; a new letter that brings a round forward and is told once; a crash during a round; nothing sent to anyone but the owner. Two unrelated sources: school letters and a sports club schedule.
   - *Recommended*.

## Slices, in order

1. `documents.dates` with the provider contract, grounding and `Spans`; scenarios over school letters and a club schedule, conflicts with the calendar.
2. `documents.correct` and the corrected value on later reads.
3. Weekly view and change alerts as standing goals; private items where others read along.

## Consequences

- The engine, the planner, the behavior tree and the goal manager are unchanged; two capabilities are added.
- The operator wires a document source (and its provider) and carries the legal basis; none ships with Robotelos.
- Corrections live in the owner's source until memory with provenance exists.

## Open questions

- Which document provider an operator uses, and how scanned letters (OCR) are handled.
- Whether a correction should later move into the memory of #596.
