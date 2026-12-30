# Design: a capability that supersedes another, and the idempotency key

> Status: AGREED (owner decision 2026-12-07: a release by a declared superseding capability) - 2026-12-07 - Built for issue 258. The file:line references below were read at `5081f57` on main. Follow-up of issue 56 (double booking, first slice built in PR 85).

> **Since robotelos/robotelos#981 (2026-12-26):** a capability no longer names the capability it supersedes. It declares the type of thing it ends (`CapabilityDef.Ends`), and the engine finds the thing in `robotelos_things`. The rules for the key hold as written: "supersedes" reads as "ends the thing that the earlier step made". See [section 3.60 of the scenarios](robotelos-agent/ROBOTELOS-AGENT-E2E-SCENARIOS.md) and [ADR 0059](../adr/0059-a-graph-of-the-things-capabilities-return.md), decision 12. Text below that names `Supersedes`, `Supersede.Reference` or `taskplanner/references.go` describes the state before.

## 1. Why

Since PR 85 the engine sends the provider one idempotency key for the same step with the same input in one conversation (`idemKeyFor`, `runtime/dataplane/engine/engine.go:761`): `conversation/op_key/<12 hex of the input digest>`. This stops a double booking when a person asks for the same thing twice.

It has a side effect. A person books a table, cancels it, and books exactly the same table again. The third step has the same step identity and the same input as the first, so it has the same key. The provider sees a key it already knows and answers with the first booking. The second booking does not happen.

Today this cannot occur. The registry and the provider stub know one capability for restaurants, `restaurant.reserve` (`runtime/dataplane/capabilities/registry.go:20`). There is no cancel and no modify capability. This design is for the day one exists. It is written now so that the key rule does not harden into something that forbids it.

## 2. Decisions already taken (owner, 2026-12-07)

1. The engine does not hard-code how a changed wish is handled. Whether a change is a modify call or a cancel followed by a new booking depends on the capabilities the provider offers. The agent chooses among the capabilities it has.
2. Every capability has its own key space. A modify call never collides with the booking, because it is another capability with another step identity.
3. A scenario spec judges the outcome (for example exactly one active booking at the new time), not the path the agent took. The same spec then fits a provider with a modify call and one without.
4. A conversation rollover gets a new conversation id and therefore a new key. This is not decided here and stays open.

## 3. Proposal

### 3.1 A capability declares what it supersedes

A capability may list other capabilities it supersedes, for example `restaurant.cancel` supersedes `restaurant.reserve`. The declaration is part of the capability's description in the catalog ([ADR 0019](../adr/0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md)), so it comes from the provider side and not from the engine.

Without a declaration nothing changes. That is the case today.

### 3.2 When a key is released

The key of a later step is released, which means the step gets a new key and is sent as a new call, only when all of these hold:

1. The later step has the same step identity and the same input digest as an earlier step, so it would get the same key.
2. Between the two, the ledger of that conversation holds a step that is done, whose capability supersedes the capability of the earlier step.
3. That step names the same resource as the earlier step. The resource is the identifier the provider returned for the earlier call, which the superseding step takes as its input. A cancel of another booking does not release the key.

A superseding step with an unknown outcome (`UNKNOWN`) does not release the key. The engine does not guess that a cancel worked. The later step then waits or fails as it does today for an ambiguous outcome, and no new booking is sent.

### 3.3 How the new key is built

The new key adds the number of releases to the old one: `conversation/op_key/<12 hex>/<n>` with `n` as the number of distinct resources that were released: a repeated cancel of the same resource does not raise it. A repeat of the same step after the release gets the same new key, so a retry of the second booking is still one booking. The old key shape for `n = 0` stays as it is, so stored keys do not change.

### 3.4 What this does not do

- It does not turn a change into a cancel and a booking, and it does not turn a cancel and a booking into a change. The agent decides.
- It does not make the second booking after a cancel safe by itself. The provider must treat the new key as a new booking, which a provider that accepts keys does.
- It does not cover a conversation rollover (decision 4).

## 4. Tests (when built)

Each is written first and seen red.

- Book X, cancel X, book X again: the provider records two reserve effects and one cancel.
- Book X, book X again with no cancel between: one reserve effect (the behaviour of PR 85, unchanged).
- A cancel of another booking does not release the key.
- A cancel whose outcome is `UNKNOWN` does not release the key.
- A retry of the second booking after the release sends the same new key, so the provider records one effect.
- The engine oracle (`runtime/internal/scenarios/engine_oracle_test.go`) accepts the new key shape and refuses any other.
- A spec that judges only the outcome passes with a provider that offers modify and with one that offers cancel and reserve.

## 5. Order of work

1. A cancel capability in the provider stub and its entry in the registry, with its own tests. Nothing else depends on the engine.
2. The declaration in the capability description and its validation.
3. The release rule in the engine, with the tests above.

## 6. Not verified

- Whether the capability description in the catalog can carry the declaration without a change of the control-plane protos. Not read.
- Whether the step that cancels always has the provider's booking identifier as an input in the plans the agent makes today.
- How a real provider answers a repeated key after a cancel. The stub dedupes by key; a real one may differ.

## 7. Decision (owner, 2026-12-07)

A release by a declared superseding capability is the rule. The agent does not state a new booking in the step; the plans do not change. The declaration is `Supersedes` on the capability definition (the superseding capability, the input field that carries the resource id, no change of the protos). A superseding step whose outcome is not known neither releases the key nor lets the later step go out under the old key: the run stops as for any outcome that is not known.

`restaurant.cancel` exists for tests only (the catalog for tests, offered when the operator asks for test capabilities). It is not offered in the product catalog until a separate design with the person's approval exists.

### 7.1 States of a superseding step

Only a step that SUCCEEDED releases the key. A step that is AUTHORIZED, DISPATCHING or UNKNOWN blocks the later identical step. A FAILED step also blocks, as the conservative choice: the engine writes FAILED both when the provider refused and when a result was lost or settled without evidence, and a FAILED row keeps no result that tells them apart. A refused cancel therefore holds a rebooking back until a person looks. A CANCELLED step blocks when it was ever sent (attempt above zero) and neither blocks nor releases when it never was (attempt zero). A state the rule does not know is an error, not a default.

The later step is held back by stopping its run (`unknown_outcome`, reported to the person as uncertain), not by sending it under the old key.

### 7.2 Admission and locking

Up to five goals of one conversation are open at once (`MaxOpenGoals`), so runs of one conversation can overlap. *Note (2026-12-29, [ADR 0065](../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decisions 4 and 6): the limit of five goes, and the supersede ledger and its lock are scoped by owner, not by conversation. Until built, the code still has the limit and the conversation lock.* The decision that creates a superseding step or a superseded step takes a transaction lock of the conversation (account and conversation id; the lock id is a hash with its own prefix, in the same id space as the goal-admission lock, so only the prefix keeps them apart), so a rebooking decided at the same time as a cancel either sees the committed cancel or is keyed before the cancel exists.

## 8. Not covered

- Two runs of one conversation that overlap: a cancel dispatched after a rebooking was sent can leave the rebooking on the old key. It needs a re-check at dispatch time (`markDispatching`, `engine.go:864`). Not built.
- A rebooking that was already sent before the cancel was decided still returns the old booking, which the cancel then cancels, and the person is told "booked". A re-check at `markDispatching` covers only a cancel that commits between the rebooking's insert and its dispatch. A full fix needs the re-check under the same lock (re-key only `AUTHORIZED` steps with attempt 0, otherwise stop) and either open goals that touch a supersede pair running one after another, or a check after a successful cancel that marks a sibling rebooking on the old key `UNKNOWN`. This gates any `Supersedes` declaration in the product catalog. Today `restaurant.cancel` is offered only in the test registry.
- A refused (`FAILED`) cancel holds back every identical rebooking, and resuming meets the same block. No tool lets a person clear it. A cancel that is only `AUTHORIZED` in an overlapping run also pauses the rebooking as uncertain.

## 9. The same wish again (robotelos/robotelos#56, built 2026-12-30)

The key of section 1 holds only while the planner writes the same step key, and since robotelos/robotelos#874 every booking waits for a yes. Two things went wrong when a person asked for the same table twice and said yes twice: with the same step key the provider answered the second request with the first booking, and the person was told that it was done; with another step key there were two bookings and no question had said so.

The rule (`runtime/dataplane/engine/donebefore.go`): when a question for a yes is opened, the engine reads whether another run of the conversation's lineage, started by the same person, did the same: the same capability with the same input (without the ids that earlier steps of a run made and the person is not shown), succeeded with its promise kept, and neither ended by a later step nor undone by the world. Then the question carries `done_before`, and the narrator says that it was done already (rules 13, 20 and 25, prompt version 66; its fixed sentence says it too).

- **Yes**: the step is sent under the key of section 3 with the id of the question at its end, so each such yes is one new request, and a retry of it is not.
- **Somebody else in the conversation has it**: the person is not told, since it is not theirs to know, but a yes is a new request too, so that nobody is given the booking of another.
- **No**: nothing is sent, and what is there stays.
- **A step that asks nothing** (a reminder, a pause of a schedule, a step an allowance covers) is as it was: no question is added for it, and the same step keeps its key.

Not covered:

- An earlier same step whose outcome is not known, that is only requested, or that still waits for its own yes when the question is opened. The question then says nothing about it, and the key is the one of section 3: with the same step key there is one booking although both requests are told as done, with another step key there are two.
- An earlier booking whose cancel was refused or is unclear: with the same step key, a yes to booking once more stops as section 7.1 says.
