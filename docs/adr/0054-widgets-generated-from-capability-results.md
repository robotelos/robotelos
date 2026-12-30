# ADR 0054: Widgets generated from capability results, and buttons that act through the conversation

> [ADR 0060](0060-personal-connections-and-the-credential-broker.md) (Accepted, 2026-12-30) amends this: one new protocol message will carry the address of the page on which a person connects an account (decision 12). Its form is still to be designed.

- **Status:** Accepted, 2026-12-22. The owner accepted the recommendation of each of items 1 to 8.
- **Implemented:** slices 1 to 3 (robotelos/robotelos#597): surfaces with the report (PR robotelos/robotelos#868, plan 3.34), the widget catalog and generator (PR robotelos/robotelos#869, plan 3.34), and actions (PR robotelos/robotelos#871, plan 3.35). Not built: the `facts` widget of slice 2.
- **Date:** 2026-12-22
- **Scope:** How an app shows what a capability returned, such as a person's schedules, a comparison of offers, or bookings. The app shows it as a widget with buttons, and a press acts on it. Everything goes through the conversation and the A2UI surfaces it already carries.
  - Out of scope: the words path. It stays, and every widget has a text form.
  - Out of scope: real channels, which are epic robotelos/robotelos#862.
- **Answers:** robotelos/robotelos#597, task "… through public API/SDK and natural language". On 2026-12-22 the owner ruled out dedicated protocol endpoints per domain as unmaintainable (this replaces the first draft of this ADR, which proposed `list_schedules` and `change_schedule`, and PR 867). He asked instead for a generator that builds the UI from prefabricated widgets, decided in an ADR first.
- **Depends on:**
  - the protocol v1 proposal (`docs/architecture/protocol-v1-proposal.md`): `robotelos.surface`, the reserved command `robotelos.surface_action`, "rich content always carries a plain-text fallback", and "A2UI is a projection" (ADR-MA-006);
  - [ADR 0052](0052-unattended-work-observations-standing-goals-and-successors.md) (standing goals);
  - plan section 3.14 (goal manager, task planner, behavior tree, capability graph).
- **Evidence:** the code on `main` on 2026-12-22.

## In short

**Problem.** Results such as a list of schedules or compared offers reached the person only as words, and the only buttons were approvals and choices.

**Options.**

- The model generates the user interface
- A fixed widget catalog in code, chosen by each capability's declaration (chosen)
- Buttons that call capabilities directly, outside the conversation

**Decision.** Code holds a small catalog of widgets; a capability's owner declares which widget shows its result (`Presents`). A surface comes with the report, a press sends only the surface, revision and action id, and runs as a one-step goal through the same engine. Words stay first: every widget has a plain-text fallback, and anything a button does can be done in words.

## Context

### What exists

- **Surfaces.** A `robotelos.surface` state event holds the A2UI messages of one surface, a plain-text `fallback` and an `anchor_event_id` (`protocol/obligation.go`).
  - The protocol server builds the two kinds there are, approvals and choices, from the obligation alone (`protocol/server/approvals.go`, `choices.go`).
  - Each uses the A2UI basic catalog (`Card`, `Column`, `Row`, `Text`, `Button`).
  - A client that cannot render surfaces gets the fallback (`surface_format: none`).
- **Buttons.** A button's action carries a command name and a context. Today only `answer_obligation` exists. The console maps the action to a command and refuses others (`apps/console/hub.go`, `SurfaceAction`).
- **The SDK.** `Conversation.Projection()` already lists surfaces, and `Approve`, `Reject` and `SelectOption` answer obligations.
- **Capabilities.** A capability declares its outputs, its `Kind` (QUERY or ACTION) and other facts its owner sets, never the model (`taskplanner.CapabilityDef`). Results are recorded as facts of the goal. The narrator turns them into words, and `Internal` outputs are never shown.

### What is missing

1. Nothing turns a capability's result into a surface. A list of schedules or offers reaches the person only as words.
2. A button can only answer an obligation. Nothing lets a press start work, such as "pause this schedule".

## Decisions

1. **A fixed catalog of prefabricated widgets, in code.** New. A widget is a template with a typed data shape. Code renders it into A2UI basic-catalog components and its plain-text fallback.
   - The first widgets are:
     - `list`: items with a title, a subtitle, a status and per-item actions;
     - `facts`: labelled values;
     - `table`: rows and columns, for comparisons.
   - Choices and approvals stay as they are.
   - Labels are the data's own words or come from the locale files, never fixed English in code.
   - New widgets are added to the catalog, versioned with the catalog id.
   - *Recommended*, because every A2UI client renders them, and a widget is reviewed once and serves every capability.
   - *Alternative:* (a) a custom A2UI catalog with one native component per widget. Smaller messages, but every client (web, iOS, Android, console) must implement each widget.
   - *Alternative:* (b) the model writes component trees freely. Unbounded, hard to test, and a vector for injected content.

2. **The generator is deterministic: the capability's owner declares which widget shows its result, and how.** New. `CapabilityDef.Presents` names a widget and binds its slots to outputs by path. For example, `schedule.list` declares `list` with items from `schedules`, title from `task`, subtitle from `next`, status from `status`, and actions `pause`/`resume`/`end`. `offers.compare` declares `table`.
   - The generator fills the widget from the recorded result.
   - Values come only from outputs, never from model text, and `Internal` outputs are never shown.
   - The narrator still writes the words, and the widget is anchored to its message.
   - A capability without `Presents` gets no widget.
   - *Recommended*, because it is testable and safe, and it needs no model call.
   - *Alternative:* (a) the model chooses a widget per answer, among those the capability declares. This is a later step if one declaration per capability turns out too rigid. It is additive.
   - *Alternative:* (b) the model chooses and binds freely. Not testable, and not needed now.

3. **A surface comes with the report that tells the result, and the protocol checks it generically.** New.
   - The engine's results reach a conversation through the report it posts (`conversation.post`, `goalagent.Reporter`), not through the protocol server's agent turn. So the report's input carries finished surfaces: the A2UI messages, the fallback, the action ids and the surface id, which is also its state key.
   - The Reporter writes them in the same transaction as the message, anchored to it, each as the next revision of its id.
   - The checks are one function of the protocol module, `protocol.CheckSurface`, that every writer calls. It checks:
     - the format and the basic catalog;
     - the size;
     - that a fallback is present;
     - that every message is about this surface;
     - that every button sends only `robotelos.surface_action` with an action id that the surface declares.
   - The protocol knows no widget and no domain.
   - *Recommended*, because the generator lives in the data plane, next to the capability declarations, and the protocol stays domain-free.
   - *Alternative:* the protocol server renders widgets. It would then need the capability catalog.
   - *Note, 2026-12-22:* the first text said "with the agent's turn". The owner's decision stands; only the carrier is named correctly here.

4. **A press sends `robotelos.surface_action` with the surface, its revision and an action id, nothing else.** New. The data plane keeps what an action id means when it renders the surface: a capability and its input, such as `schedule.pause` for one standing goal.
   - The client sends no capability, no input and no free text, so a client cannot forge a call.
   - A press on an older revision, or by somebody who may not answer in the conversation, is refused with a receipt that says so.
   - The command is idempotent by its command id, like any command.
   - *Recommended.*
   - *Alternative:* the press becomes a text message ("pause the briefing") that the planner interprets. Simpler, but a model call for a known intent, and ambiguous words can pick the wrong item.

5. **A press is work like any other: it runs as a goal through the goal manager, the task planner, the behavior tree and the engine.** The stored action becomes a one-step plan, with no model call to plan it.
   - The engine admits it with the same policies, allowances and approvals as a planned step. A capability that requires approval still asks.
   - The person and conversation of the press are the run's subject and conversation. So the rules of who may change what (for schedules: only the starter, plan 3.31) apply unchanged.
   - The narrator reports the result as usual.
   - *Recommended*, because the press adds no second path around the goal manager.
   - *Alternative:* the data plane calls the capability directly. Faster, but it bypasses admission, approvals and the ledger.

6. **A surface is kept current by its state key.** A surface has a state key, for example `list:schedule.list`. When work in the conversation changes what a surface shows, the generator renders it again as a new revision of the same key. Examples are a pause done by button or by words.
   - It renders it again by reading the capability once more, as the follow-up step of the action's goal.
   - The client replaces the old surface, and older buttons stop working (decision 4).
   - *Recommended.*
   - *Alternative:* a new surface each time. Old buttons would stay pressable, and the conversation would fill up.

7. **The client SDK stays generic.** New. It adds `Conversation.Surfaces()`, the current surfaces with their actions, and `Conversation.Act(ctx, surfaceID, actionID)`, which sends the press with a command id it reuses on retry.
   - There are no schedule or offer functions in the SDK.
   - An app renders the basic catalog, or the fallback.
   - The console's `SurfaceAction` maps `robotelos.surface_action` the same way.
   - *Recommended.*

8. **Words first, a widget in addition.** Every widget has a plain-text fallback made from the same data, and the narrator's words stay. Voice and channels without surfaces lose nothing, and a person can always do by words what a button does. *Recommended.*

## Slices, in order

Each slice is tested on the real composition (gateway, protocol server, PostgreSQL, engine) with scripted models. Each feature is tested with two unrelated sources.

1. **Surfaces with the report** (decision 3):
   - `protocol.CheckSurface`;
   - `SurfaceContent.Actions`, also in the client's projection;
   - the Reporter's surfaces, with revisions by id.

   Tests in `protocol` and `goalagent`.
2. **Widget catalog and generator** (decisions 1, 2, 8): `list`, `facts`, `table`, `CapabilityDef.Presents`, and the generator. `schedule.list` and `offers.compare` declare widgets, and the narrator's message anchors them. Scenarios:
   - a person's schedules show as a list;
   - offers show as a table;
   - a client without surfaces gets the fallback.
3. **Actions** (decisions 4 to 7): `robotelos.surface_action`, stored action ids, the one-step goal, re-rendering by key, the SDK `Surfaces`/`Act`, and the console. Scenarios:
   - a schedule is paused by button, and the list shows it as paused;
   - an old button is refused;
   - another person's schedule cannot be paused by button;
   - a second, unrelated action works the same way, for example ending a watch;
   - the same change by words updates the widget.

## Consequences

- A new domain needs a capability declaration, not a protocol endpoint or SDK function. The protocol and SDK stay the same however many capabilities get widgets.
- Buttons and words share one path through the goal manager, so they cannot drift apart.
- The draft protocol operations (PR 867) are not needed and are closed once this ADR is accepted.
- The model does not choose widgets yet (decision 2a is a later, additive step).

## Open questions

None beyond decisions 1 to 8.
