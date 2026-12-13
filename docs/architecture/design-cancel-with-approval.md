# Design: offering a cancel to the agent, with the person's yes

> Status: AGREED by the owner (the four open questions, 2026-12-09); the rest is a proposal until the build slices are reviewed | 2026-12-09 | Steps 1 to 3 of section 7 are built (3.6, 3.3 and 3.2, for the test registry only); steps 4 to 6 are not. Issue: robotelos/robotelos#300. Code read on `origin/main` at `4565ef54`; every file below was read, nothing was run. Builds on [design-superseding-capabilities.md](design-superseding-capabilities.md) (PR 259, PR 268).

## 1. Why

`restaurant.cancel` exists only for tests: it is in the test registry (`runtime/dataplane/capabilities/hold.go:27`) and not in the product catalog (`registry.go:22-32`). A person cannot ask the agent to cancel a table. Cancelling is an outside write that cannot be taken back, so the owner decided (2026-12-07) that it needs a proper design with the person's approval before any agent may cancel in the product.

Decided since: the idempotency key is released by a declared superseding capability (PR 268), and the key is kept across a conversation rollover, scoped to the conversation lineage (2026-12-09, issue 300).

## 2. What exists today (verified)

- **Approval mechanism.** A capability with `RequiresApproval` makes the engine open a wait before the step is sent (`engine/approvals.go:451-503`; flag `planning/taskplanner/plan.go:44`; example `capabilities/trip.go:32`). The payload is `{objective, what, details}`: `what` is the capability description, `details` is the raw step input (`approvals.go:460-466`). The narrator writes the words the person reads (`narrator/narrator.go:59`; rule `prompts/files/narrator.md:38`), with the fallback "May I go ahead? <what> Please answer yes or no." (`narrator.go:253-260`).
- **Answers.** A text answer goes through the interpreter (`prompts/files/interpreter.md:16-17`, `goalagent/agent.go:91-100`) and is recorded by `RequestApproval`, idempotent by message id (`approvals.go:138-183`). Time to live is 30 minutes (`approvals.go:25`). A late yes is refused.
- **After no or expiry.** The goal is abandoned, unsent steps are cancelled, the run ends as `CANCELLED`, and the person hears "I did not do it, as you said no." (`engine.go:545-552`, `stop.go:54-56`, `approvals.go:515-560`, `narrator.go:195-198`). Nothing is kept to resume.
- **Who may decide.** `ErrNotYourWork` refuses only when the run has an `Origin.Subject` that differs from the person answering. A run without a subject accepts anyone in the conversation (`engine/starter.go:18-31`).
- **Reservation id.** It is an `Internal` output of `restaurant.reserve` (`registry.go:53`). `Internal` hides it from the narrator, not from later steps: bindings pass the raw result to the next step (`engine/bindings.go:22-64`; `withoutInternal` only at `engine.go:633`). The approval `details` take the raw step input, so a cancel approval would show the reservation id to the person (`approvals.go:464-466`).
- **No ownership check.** The stub cancels any id it ever issued (`faultkit/providerstub/restaurant.go:40-59`). The reservation provider sends the conversation as an informational header only (`reservation/provider.go:80-96`). `restaurant.cancel` has a bare string input without `InputTypes` (`registry.go:58-73`), so the model writes the id as a literal. Nothing stops an invented id except the remote provider.
- **Rollover.** A rollover links two conversation ids inside the conversation event (`Predecessor` and `Successor`, `protocol/wire.go:322-328`, `protocol/server/segments.go:38-94`). There is no database column. The engine ledger is scoped by `conversation_id` (`engine/supersede.go:44,59-64`, `engine/engine.go:766-784`), so a run of the successor does not see the predecessor's ledger.
- **Approvals in surfaces.** Answered in conversation (text; voice is assumed to reach the same agent path, not traced). No CLI or MCP command answers a run approval. The approve and reject commands in the CLI are for promotions only.

## 3. Proposal

### 3.1 The cancel asks first

`restaurant.cancel` gets `RequiresApproval`. It is offered to the planner only after the gates in section 5 are met. Until then it stays test-only.

### 3.2 The person sees the booking, not the id

The approval `details` of a superseding step are built from the booking it names: the engine finds the earlier `SUCCEEDED` step that produced the id (the one the `Supersedes` declaration points at) and shows that step's input (for a table: restaurant, day, time, party size), not the raw cancel input. The narrator then asks in plain words, for example "Shall I cancel your table for two at Luigi's on Friday at 19:00? Please answer yes or no." The exact text stays the narrator's; this note only fixes what facts it gets. No fixed sentence is added (the model writes what the person reads).

Built (step 3, section 7), for the test registry only. The booking is resolved once, in the transaction that opens the approval and under the lineage's supersede lock; a refusal (no match, several, an open superseding step) writes no wait. The approval `details` are the booking's facts (the reference fields of the reserve step's input) with `booking: true`, never the id; narrator prompt version 19, rule 13. The id is pinned in the wait payload under `pinned_booking`, which `OpenApprovals` removes, so the narrator, the interpreter and `Descriptions` never read it. After the yes the engine binds the pinned id, and does not resolve again: the pin is read from the step's own approved wait (same fingerprint, same account), the booking must be one of the run's account and lineage and not ended by a superseding step, and its facts must equal the details of the report Operation of the same question. A missing or mismatched pin, or a booking cancelled meanwhile, stops the run with `BOOKING_CHANGED` and ends it `CANCELLED`, without binding another booking; an open superseding step stops it as an unknown outcome. The fixed fallback question states the booking's facts, or it does not ask.

Voice and text use the same facts and the same yes or no answer. The approval is never accepted from a heard half-sentence: the existing rule stays that a yes is read by the interpreter from the person's own message.

### 3.3 A cancel names a booking by reference, not by id

The planner cannot supply the reservation id of an earlier booking: it sees only the request and the catalog (`planning.go:206-208`), the id is `Internal`, and bindings only work between steps of one run (`bindings.go:40`). A cancel in a later run therefore has no way to write the id, and the model must never be asked to invent it.

Proposal: the engine resolves the booking from the ledger. The cancel step carries a booking reference chosen from the person's words (restaurant, day, time). The engine lists the bookings of the account's conversation lineage that have a `SUCCEEDED` step of the declared superseded capability and no done superseding step, matches the reference, and binds the id itself:

- exactly one match: the approval is opened (for a capability that needs one); the engine binds the id when the step is written, after the yes;
- no match: refused with a reason ("I do not know this booking"), no approval is raised;
- several matches: as built, refused like no match, with the facts of each booking and never an id, and no approval is raised; asking the person which one is a later step.

This closes the invented id and the id of another account in one place, because only ids the ledger holds for this account can be bound. The provider's own check stays on top and is not assumed.

Built (step 2, section 7), for the test registry only (`RegistryWithTest`; the product catalog does not offer the cancel):

- **Declaration.** `Supersede.Reference` lists the reference fields (`taskplanner/plan.go`). `restaurant.cancel` has four optional inputs (`date`, `time`, `party_size`, `restaurant_name`), nothing required and no `reservation_id`; the registry refuses a declaration by reference whose id field is an input the model could write, or whose reference field is not an input of both capabilities (`taskplanner/registry.go`).
- **Grounding** (`taskplanner/references.go`), after `ApplyDays`, against the request with its answers. A day is the one its label names (`NamedDay`); a number must be shown in the request; a time must be shown by the words; a text needs a quote that is in the request. A field without a label, labelled `default`, or not grounded is dropped and does not filter. Any `reservation_id` the model wrote is dropped. A semantic-v1 proposal has no labels, so every reference field is dropped. The answer schema lets the model label reference fields (with a `day` for the date) without requiring them; the planner prompt (version 13) exempts them from the day rule.
- **Resolution** (`engine/resolve.go`), scoped by account (both the run's and the operation's) and lineage root. Candidates are the `SUCCEEDED` reserve steps, one per reservation id, less those a `SUCCEEDED` superseding step ended. Only given fields filter; texts are compared trimmed and without case, against the reserve step's input. A matching booking with an open superseding step (`AUTHORIZED`, `DISPATCHING`, `UNKNOWN`, `FAILED`, or `CANCELLED` once sent) stops the run as an unknown outcome, the rule of `supersede.go`.
- **Placement.** For a capability that waits for a yes, see 3.2 as built (resolved once when the approval opens, pinned, bound unchanged after the yes). Without a yes, the id is bound in the transaction that writes the Operation, under the lineage's supersede lock; the sent input is exactly `{"reservation_id": "<id>"}`.
- **Refusal.** No match or several matches: no Operation is written, and the run stops with `BOOKING_UNKNOWN` or `BOOKING_AMBIGUOUS` and ends `CANCELLED`, so nothing holds back a later booking. For several, the narrator gets the facts of each booking (restaurant, day, time, party size, never the id) under `bookings` (narrator prompt version 18). Once a refusal is reported, the run is not resolved again, so a booking made afterwards is not cancelled by it.

Not covered by this step: the "ask which one" route for several matches (the run stops instead, and the person asks again); whether a real provider normalises restaurant names the same way (unverified). The approval details projection (3.2, step 3) is built since.

### 3.4 After a no

Unchanged engine behaviour: the cancel is not sent, the goal is abandoned, the booking stays, and the person hears that nothing was done. The agent does not re-propose in the same run. If the person asks again, a new run starts and a new approval is asked. After expiry the same.

### 3.5 Who may cancel

The person who started the run decides the approval (`ErrNotYourWork`). For a cancel the run must carry an origin subject; a run without one is refused for a superseding step, so that no bystander's yes counts. A booking made by another person of the same account in a shared conversation: only the person who started the run that made the booking may cancel it (decision 1, section 9).

### 3.6 Key and ledger across a rollover

Built (step 1, section 7). The ledger, the key and the lock are scoped by a lineage root id instead of the conversation id. For a conversation that never rolled over, the root is the conversation id, so every stored key stays as it is.

- The root is the nullable column `lineage_root` on `robotelos_engine_runs` (migration `20261210100000`). There is no backfill and no `Predecessor` walk over old rows: readers take `COALESCE(lineage_root, conversation_id)`, so a row of an older binary or from before the migration counts as its own conversation. A conversation that rolled over before the column existed therefore keeps its old keys.
- The goal agent finds a candidate root only when it submits a run for new work, and only when the conversation event has a `Predecessor`; it does so before it closes an open question, so a failed read leaves the question open. It follows the links one step at a time and adopts the root of the nearest ancestor that has runs; if none has, the first segment's id. Every ancestor must have the same home account. A cycle, more than 64 hops, a missing segment or a foreign account falls back to the conversation's own id, with a logged reason; a failed read fails the turn.
- An answer to an open question is submitted without a candidate: the question belongs to a run of the conversation, and the engine keeps that run's stored root.
- The engine stores the root under the `goals/` lock of the submit: a conversation that has a run keeps that run's root, and only its first run takes the candidate (the conversation id when empty). Two first requests that arrive together store one root.
- The supersede lock is `supersede/<account>/<root>`; the ledger queries filter on the root and the account.

### 3.7 Gap (a): a rebooking that relies on the booking during the question

An approval keeps the cancel open for up to 30 minutes, and the cancel operation exists only after the yes (`engine.go:498`). During that time a rebooking of the same table, in any goal, open or already closed, can be sent under the old key and return booking R. If the cancel then removes R, the person was told "booked" for a table that is gone.

Proposal: when the yes arrives, the dispatch of the cancel re-checks the ledger of the lineage. If any step of the superseded capability other than the original booking was created after the approval was opened and either has a result that names R or is not yet terminal (`AUTHORIZED`, `DISPATCHING`, `UNKNOWN`, whose result is not known), the cancel is not sent. The check looks at steps, not at goals, so a goal that already ended is covered, and an in-flight rebooking that has no result yet is covered too.

The run then ends instead of asking again in the same run: the cancel operation cannot be created a second time under the same key in one run (`insertOp` uses `ON CONFLICT (run_id, op_key) DO NOTHING`), and a `CANCELLED` operation counts as started in `executing()` (`engine.go:481-489`), so a re-ask inside the run would stall it. The run stops with a reason, the person is told that another request relied on the booking, and if they still want to cancel they ask again, which starts a new run with a new approval.

For this to hold, `markDispatching` (`engine.go:863`) must take the conversation lock that `supersede.go` takes, which today it does not (it only fences), and that lock must be keyed by the lineage root, not by the conversation id (`supersede.go:44`). A refused dispatch must not leave the cancel in `AUTHORIZED`, because that state blocks every rebooking (`supersede.go:135-136`): the cancel is moved to `CANCELLED` at attempt 0 (never sent), which neither blocks nor releases. A refusal costs the person one more question; a wrong cancel costs a table.

The alternative from the earlier note (serialise goals that touch a supersede pair) is not taken (decision 2, section 9).

### 3.8 Gap (b): a refused cancel holds back the rebooking

Today a `FAILED` cancel blocks every identical rebooking, because the engine writes `FAILED` both for a refusal and for a lost result (`supersede.go:137-140`). Abandoning the stopped work (robotelos/robotelos#291) ends the goal but leaves the operation `FAILED`, so the block stays. #291 alone does not clear it.

Earlier proposal, not taken: a definitive refusal by the provider is recorded as such on the operation. The `NOT_APPLIED` outcome exists already and maps to `FAILED` (`provider_outcome.go:27-32`), so the build slice adds the marker that tells a `FAILED` with this evidence from a `FAILED` without it. Such a cancel did not happen, so it neither blocks nor releases, and the booking and its old key stay valid. Only `FAILED` without that evidence keeps blocking, and it is cleared by the person abandoning the stopped work through #291; who may do that is the person who started it (the same `ErrNotYourWork` rule), within the same account. #291 is a dependency, and so is the evidence marker.

Owner decision (2026-12-11, robotelos/robotelos#300): no refusal is classed as definitive by itself, and nothing about what blocks changes. A `FAILED` superseding step blocks every identical rebooking and every second cancel of the same booking, with or without evidence, exactly as before (`supersede.go`, `resolve.go` `supersededBookings`); abandoning the stopped work leaves it `FAILED` and unblocks nothing. There is no new column, no migration, no new question and no automatic release. The stored `outcome_code` `NOT_APPLIED` (migration `20261210120000`, written by `recordOutcome`) is used only as evidence for what the person is told; the person decides.

Built (step 4): the cross-run reads of the superseding steps (`releasedKey`, `supersededBookings`) also read `outcome_code`, and the hold carries it (`supersedeHeld`, which wraps `errSupersedeUnknown`). A held rebooking or second cancel stops `REFUSED` with `cancel_refused: true` in the stop report only when every step that holds it is `FAILED` with `NOT_APPLIED`; otherwise it stops `UNCERTAIN`, as before. The run's own cancel refused with `NOT_APPLIED` stops `REFUSED` with the same mark. Only rows of the run's account and lineage are read. The narrator (prompt version 21, rule 12; `narrator.DataCancelRefused`, `StoppedFallback`) says only that the provider refused the cancellation, that it was not carried out and that the earlier booking is therefore not released; never that nothing was done or that the booking still exists (the provider stub refuses an unknown id too, `faultkit/providerstub/restaurant.go`), never an id and never an offer to retry. Without the evidence the person is told that it is unclear whether the cancellation went through.

## 4. Parity (CLI, MCP, ui)

| Capability | Conversation (text, voice) | CLI | MCP | ui and console |
|---|---|---|---|---|
| Ask for a cancel | proposed: the agent proposes it, the person answers yes or no | not applicable: the CLI does not start conversation work | open (owner): does MCP expose the conversation? | not traced: the chat should show the same question |
| Answer the approval | exists today: interpreter | open (owner): none today for run approvals | open (owner): none today | not traced: the chat uses the protocol obligation path, not confirmed for run approvals |
| Clear a held rebooking | not offered (owner decision, 3.8): nothing unblocks automatically; the stop report tells the person whether the provider refused the cancellation | not applicable | not applicable | follows the chat |

The ui rows are marked "not traced" on purpose; they are not claims.

## 5. Gates before the cancel is offered

1. The approval details show the booking, not the id (3.2), with a test. Built for the test registry (step 3); not satisfied until the cancel is offered with the other gates.
2. The cancel resolves the booking from the ledger and refuses an unknown reference and another account's booking (3.3), with a test per case. As built, several matches are refused with the facts of each booking (`BOOKING_AMBIGUOUS`); the route that asks which one is a later step.
3. Gap (a) is closed (3.7), with its failing test written first.
4. Superseded by the owner decision (3.8): a refusal does not stop blocking. Built instead: the evidence of a refusal (`NOT_APPLIED`) is told to the person (`REFUSED`, `cancel_refused`); robotelos/robotelos#291 is built in its own issue.
5. Lineage scoping of ledger, key and lock is built (3.6), so a rollover cannot hide a cancel from the ledger.
6. Before step 6 (section 7): the booking resolved when the approval is opened is pinned into the approval and bound unchanged after the yes (with step 3, 3.2), so the person says yes to the booking that is cancelled. This half is built (step 3, 3.2 as built). The bind takes the pinned path when the step waits for a yes (`Approval`, or `Confirm` for a day in doubt), when its capability needs one (`RequiresApproval`), or when the step has a question whose fingerprint is the step's own, in any state; so a change of the work that drops `Confirm` from a kept step while its question is open refuses (`BOOKING_CHANGED`) instead of resolving anew. An approval whose details are empty (`{}` or missing) is not opened (`BOOKING_UNKNOWN`) and never binds (`BOOKING_CHANGED`). Still OPEN: any change of the step's fingerprint (another input or capability version) takes the unpinned path, because the old question is not for the new step; that step resolves by reference as a step without a yes does. Still OPEN for step 6: an empty or fully ungrounded reference (every reference field dropped) must not bind on its own in the product catalog; as built, it matches every booking of the lineage and binds the only one.
7. OPEN (not addressed by step 3): who may cancel (3.5). A run without an origin subject must be refused for a superseding step, and a booking made by another person of the account may be cancelled only by the person who started the run that made it. Not built: today a run without a subject accepts a yes from anyone in the conversation.

## 6. Tests (when built)

Each is written first and seen red.

- A cancel asks first: no cancel is sent before a yes; after a no, no cancel is sent, the goal is abandoned and the booking stays.
- The approval facts for a cancel contain the booking's restaurant, day, time and party size and not the reservation id.
- A cancel naming a booking that no succeeded reserve step of this account's lineage has is refused, and no approval is raised.
- A cancel that matches two bookings refuses and shows the facts of each and no id; asking which one is a later step.
- A cancel of a booking made in another account's conversation is refused (same references, two accounts).
- Gap (a), second form: the rebooking replays R and its goal is already closed when the yes arrives: the run stops with a reason and the person can ask again; the cancel does not stay `AUTHORIZED`, and a later rebooking is not blocked by it.
- Gap (b), as decided (3.8): a cancel refused with evidence still blocks the rebooking and a second cancel, and the person is told `REFUSED` with `cancel_refused`; a `FAILED` cancel without evidence, or mixed blockers, is told `UNCERTAIN`; another account's cancel is never read. Built (`supersede_integration_test.go`, `resolve_integration_test.go`, `scenarios/refusedcancel_test.go`, narrator tests).
- A yes from another person of the conversation does not decide a cancel.
- Gap (a): two open goals, a rebooking in one and an approved cancel in the other: the cancel is not sent, and the person is never told "booked" for a booking that was then cancelled.
- Rollover: book, roll over, cancel, book again: two reserve effects and one cancel; book, roll over, book again: one reserve effect.
- The product catalog (`Registry()`) lists the cancel only after the gates; the existing test at `registry_test.go:156-159` is changed in the same change that offers it.

## 7. Order of work

1. Lineage root on the run, in the ledger query and in the lock (3.6). Built.
2. Booking reference and ledger resolution (3.3). Built, without the "ask which one" route.
3. Details projection for a superseding step's approval, with the pinned booking (3.2). Built.
4. Refusal evidence told to the person, nothing unblocked (3.8, owner decision). Built.
5. Dispatch re-check under the lineage lock, with the `CANCELLED` attempt 0 path (3.7).
6. Offer the cancel in the product catalog and update the parity table.

Robotelos#291 is built in its own issue; robotelos/robotelos#293 (revising stopped work) is not needed here.

## 8. Not verified

- How voice reaches the approval: `voice/gateway/gateway.go` has no approval match. Not traced.
- Whether the ui chat raises and answers run approvals (`ui/app/workspace`); the protocol obligation path exists, the link was not confirmed.
- Whether the narrator strips identifiers from `details`; the comment at `planning.go:389` says it does, not verified.
- How a new run starts after a cancelled one, beyond the person asking again.
- Whether the conversation store indexes the `Predecessor` link.
- The remote reservation provider's own authorization and how it answers a repeated key after a cancel.

## 9. Decisions of the owner (2026-12-09)

Taken in the issue 300 session, following the maintainer's recommendations.

1. A booking made in a shared conversation may be cancelled only by the person who started the run that made it, as for every approval. A wider role is a later, deliberate addition.
2. Gap (a): the cancel stops when another step relied on the booking during the question (3.7). Serialising goals that touch a supersede pair is not built now; it can be added if the stop turns out to be frequent.
3. The lineage root is written once on the engine run (one migration). As built (3.6): new runs get it from the nearest ancestor with runs; old rows are not backfilled and count as their own conversation, so a conversation that already rolled over keeps its old keys.
4. A cancel by voice is not part of the first release. It is added after a confirmed yes, with the narrator repeating the booking and asking "Is that right?" before the engine records the approval. That is a narrator change, not an engine change. Text is in the first release.

The refusal marker (3.8) is settled: no marker that unblocks; the stored `NOT_APPLIED` only informs the person (owner decision, 2026-12-11). How the model hands over the booking reference is settled and built (3.3, step 2).
