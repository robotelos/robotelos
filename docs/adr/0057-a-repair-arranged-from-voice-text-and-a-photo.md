# ADR 0057: A repair arranged from voice, text and a photo

- **Status:** Accepted, 2026-12-25. The owner accepted the recommendation of each of the nine decisions, one by one.
- **Implemented:** slice 1 (robotelos/robotelos#985), slice 2 (robotelos/robotelos#988), slice 3 (plan section 3.55). An appointment is entered from a quote of the same goal; one kept by an earlier goal waits for references to things (robotelos/robotelos#981).
- **Date:** 2026-12-23
- **Scope:** How the assistant helps the owner arrange a household repair: it gives safety advice, reads the photo the owner shares, compares service providers from public information, drafts an inquiry that the owner sends, keeps the answers the owner brings back, checks offered times against the owner's calendar and records the appointment the owner confirms. The work is one activity, whether it started in a voice call, continues in text or gets a photo from another client.
  - Out of scope: any call, message or e-mail to a service provider, booking through a provider's API (a later slice, if an operator offers one), a general file store, and how a client finds the owner's primary conversation (robotelos/robotelos#593).
- **Answers:** robotelos/robotelos#787 (PA-J08, arrange a household repair with voice and image handover).
- **Depends on:**
  - plan section 3.14 (goal manager, task planner, behavior tree, capability graph);
  - 3.29 (`CapabilityDef.Spans`, the overlap check);
  - 3.30 (`web.search`, `offers.compare`);
  - 3.31 (handoff: a step that is the person's own);
  - ADR 0055 (values grounded in the text a source returns), ADR 0056 (documents the owner shares).
- **Evidence:** the code on `main` on 2026-12-23.

## In short

**Problem.** A household repair starts by voice and needs a photo of the type label, a comparison of services, an inquiry, the answers and an appointment, while the assistant contacts nobody but its owner.

**Options.**

- The image goes to the interpreter model
- A photo is a message part read by a capability (chosen)
- A separate safety-advice capability
- Booking through a provider interface

**Decision.** A photo is a referenced part of the owner's message, read by `photos.read`, which keeps facts written on it apart from guesses. Safety steps come first, from a narrator rule. Services are compared with `offers.compare`, the inquiry is a draft the owner sends, answers come back as the owner's handoff (`quotes.record`), offered times are checked against busy times of the calendar, and an appointment is entered only after the owner's yes.

## Context

### What exists

- **One conversation for several clients.** A message carries parts (`protocol.Part`: text, data, URL or raw bytes with a media type). The server accepts a raw part up to the message limit of 1 MiB and journals it. A voice client of the owner and a text client of the owner can post into the same conversation, and work the owner authorized keeps running when the call ends (`TestTelephonyHangupPreservesCompanionAuthorizedWork`).
- **Research.** `web.search` returns public pages; `offers.compare` ranks offers from a structured source with evidence and computes what each costs (one-time, monthly, per unit).
- **Handoff.** A capability can declare that its inputs come from the person after they did something themselves (send a letter, wait for an answer). Only values in the person's own words count; reminders are bounded.
- **Overlaps.** A capability that declares `Spans` gives code start and end of each item; code finds the items that overlap.
- **Owner-only delivery.** Nothing in the product catalog writes to another person.

### What is missing

- **A photo reaches nothing.** The agent reads the first text part of a message (`goalagent.firstText`); an image part is journaled and ignored. No capability reads a photo.
- **A draft for the owner.** Drafts exist only as test capabilities (`claim.draft` in the handoff scenarios).
- **The owner's calendar.** No product capability reads it; PA-J01 used a scenario calendar.
- **An appointment record.** Nothing keeps an appointment the owner confirmed.

## Decisions

1. **A photo is a part of the owner's message, referenced, never copied into a prompt.** A client posts an image as a raw part (`image/jpeg`, `image/png` or `image/webp`, at most 1 MiB, the existing message limit; the client scales it down). The server checks the media type against the bytes. The agent learns only that the person shared a photo: a reference (conversation, event, part) and the media type. No model prompt contains the bytes.
   - *Recommended*, because the protocol already carries the part; only a check of the media type and a reference are added, and the journal keeps who shared what and when.
   - *Alternative:* (a) an upload store with links. Needed for large files and for retention per file; a larger change for its own issue.

2. **A photo is read by a capability.** `photos.read` (QUERY) takes the reference of a photo and the facts asked for (for example brand, model, type label, visible fault). Code resolves the reference: only a photo shared in this conversation by the person the run serves, the latest one if the planner names none; never a link from a model. A photo reader the operator wires (a vision model, simulated in tests) returns each fact with how it was obtained: `label` (text it read on the item, with the text) or `seen` (what it saw). Code keeps a label fact only with its text, and the planner treats a `seen` fact as a guess the person confirms before a draft uses it.
   - *Recommended*, because the planner proposes and code decides: what was read is a typed output in the ledger, and a model number that a draft names comes from text on the label, not from a guess.
   - *Alternative:* (a) give the image to the interpreter model. Fewer parts, but what it read would not be recorded or checked.

3. **Safety advice comes first and is general.** When the request names a hazard (water near electricity, gas, smoke, a burn), the first reply gives general safety steps (switch off the appliance at the fuse, close the water tap) before any research, and says to call the emergency number when someone is in danger. It is a rule of the narrator prompt with the hazards listed; it states no diagnosis.
   - *Recommended*, because the advice must come before anything else and is not a fact a source returns.
   - *Alternative:* (a) a capability `safety.advice` with a vetted source. Better wording control, but no such source exists.
   - *Later* (robotelos/robotelos#973): the prompt names the steps by kind of danger, no longer the household steps above.

4. **Service providers are compared with `offers.compare`.** The subject is the repair (for example "dishwasher repair, Bosch"), the place is the postal code the owner gives, and an offer's costs are a call-out fee (one-time) and an hourly rate (per unit, with the hours the source names). Whether a provider serves the brand is a condition with evidence. Providers without evidence are left out with a reason.
   - *Recommended*, because no new capability is needed and the comparison stays generic.
   - *Alternative:* (a) a new `services.search`. Duplicates `offers.compare`.

5. **The inquiry is a draft for the owner.** `drafts.write` (QUERY, sends nothing) writes a message from facts that earlier steps produced and the owner's words: what is broken, the model, the postal code, when the owner is free. It discloses nothing else: no name, street, phone or e-mail unless the owner put it in the request. The owner copies and sends it.
   - *Recommended*, because the owner-only rule forbids sending, and a typed draft can be checked for what it discloses.

6. **The answers are the owner's handoff.** "Send the inquiry and tell me what they answer" is a handoff step of `quotes.record` (ACTION): its inputs (provider, price, offered times) count only in the owner's words, or read by `photos.read` from a photo of the answer the owner shares. Reminders follow 3.31.
   - *Recommended*: the existing handoff, no new mechanism; no appointment time is ever invented.

7. **Offered times are checked against the owner's calendar.** `calendar.busy` (QUERY) returns only busy spans of the owner (start, end), no titles or people, and declares `Spans`. The offered times of the recorded quotes also declare `Spans`, so the existing overlap check says which offered times collide.
   - *Recommended*, because only busy times are disclosed and the overlap check exists.

8. **The appointment is recorded only as the owner confirms it.** `appointment.record` (ACTION, retry-safe, idempotent by its call key, `Lasting`) writes the appointment into the owner's calendar. Its time must be one of the offered times of a recorded quote, and the owner must have confirmed it in words; otherwise code refuses. Booking through a provider's API is a later slice.
   - *Recommended*, because it prevents a made-up appointment and a double entry.

9. **Tests play everything.** A scripted voice client and text client of the owner in one conversation, synthetic photos with a scripted photo reader, a simulated offer source, the scenario calendar. Mandatory: a photo from the second client read during the call's goal; the call ends and the goal goes on; a guessed model number not used in a draft; no outbound message; an invented time refused; a busy time detected; a confirmed appointment recorded once after a crash; a photo of another person refused. Two unrelated sources: a leaking dishwasher and a heating boiler that shows an error code. Slice 1 reads a dishwasher's type label and a till receipt, because a receipt shares no layout with a type label.
   - *Recommended*.

## Slices, in order

1. Photos in messages and `photos.read` (decisions 1 and 2), safety rule (3).
2. Comparison, draft and answers (4 to 6).
3. Calendar check and appointment (7 and 8), the full journey across voice and text.

## Consequences

- Engine, planner, behavior tree and goal manager are unchanged; four capabilities are added, and the protocol server checks image parts.
- The operator wires a photo reader, an offer source for services and the owner's calendar; none ships with Robotelos.
- Photos stay in the journal under its retention; deleting one photo alone is not possible yet.

## Open questions

- Which vision provider an operator uses, and whether photos are kept shorter than text.
- When a client finds the owner's conversation by itself (robotelos/robotelos#593); until then the call is opened with the conversation's id.
