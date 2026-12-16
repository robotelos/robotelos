# Design: a capability that supersedes another, and the idempotency key

> Status: AGREED (owner decision 2026-12-07: a release by a declared superseding capability) - 2026-12-15 - Built for issue 258. Section 9 (a repeat under another step key asks the person, robotelos#56 slice 1) built: `runtime/dataplane/engine/repeat.go`, tests `repeat_integration_test.go` and `runtime/internal/scenarios/repeat_create_test.go`. The file:line references below were read at `5081f57` on main. Follow-up of issue 56 (double booking, first slice built in PR 85).

## 1. Why

Since PR 85 the engine sends the provider one idempotency key for the same step with the same input in one conversation (`idemKeyFor`, `runtime/dataplane/engine/engine.go:761`): `conversation/op_key/<12 hex of the input digest>`. A retry or resume of the same step is therefore one booking. When a person asks for the same thing again in a new run, the engine asks them first whether they want it again, whatever step key the planner wrote (section 9); only a yes sends it, under a key of its own.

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
- Book X, book X again with no cancel between: one reserve effect at the key level (`createOp`, the behaviour of PR 85). Through the engine the second request is asked about first (section 9): a no keeps one reserve effect, a yes makes a second one under a new key.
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

Up to five goals of one conversation are open at once (`MaxOpenGoals`), so runs of one conversation can overlap. The decision that creates a superseding step or a superseded step takes a transaction lock of the conversation (account and conversation id; the lock id is a hash with its own prefix, in the same id space as the goal-admission lock, so only the prefix keeps them apart), so a rebooking decided at the same time as a cancel either sees the committed cancel or is keyed before the cancel exists.

## 8. Not covered

- Two runs of one conversation that overlap: a cancel dispatched after a rebooking was sent can leave the rebooking on the old key. It needs a re-check at dispatch time (`markDispatching`, `engine.go:864`). Not built.
- A rebooking that was already sent before the cancel was decided still returns the old booking, which the cancel then cancels, and the person is told "booked". A re-check at `markDispatching` covers only a cancel that commits between the rebooking's insert and its dispatch. A full fix needs the re-check under the same lock (re-key only `AUTHORIZED` steps with attempt 0, otherwise stop) and either open goals that touch a supersede pair running one after another, or a check after a successful cancel that marks a sibling rebooking on the old key `UNKNOWN`. This gates any `Supersedes` declaration in the product catalog. Today `restaurant.cancel` is offered only in the test registry.
- A refused (`FAILED`) cancel holds back every identical rebooking, and resuming meets the same block. No tool lets a person clear it. A cancel that is only `AUTHORIZED` in an overlapping run also pauses the rebooking as uncertain.

## 9. A repeat under another step key (robotelos#56, slice 1, built 2026-12-15)

The key above holds only while the planner writes the same step key. A wish said again can be planned with another step key, the same capability and the same input; its key then differs and the provider would book twice.

Rule (`createRepeatableOp`, `runtime/dataplane/engine/repeat.go`): in the decision that would write the Operation of a planned ACTION step, under the supersede lock of the lineage, the engine reads the steps of other runs of the same lineage and account, started by the same person (`Origin.Subject` of the run's request), with the same capability and requested digest.

- One of them SUCCEEDED and was not released by a done superseding step: the Operation is not written. The person is asked, in one decision, whether they want it again: a wait of kind APPROVAL on `await:<step>` with the step's `ApprovalFingerprint` and a repeat pin in its payload (`repeat_of`: the digest and the earlier steps; `OpenApprovals` takes it out), and the question as a report whose `approval.requested` fact has `repeat: true` (narrator rules 13 and 20, `narrator@26`). The narrator's fixed sentence refuses a repeat question. After a spoken yes to a question that was not heard in full, the question is asked again and says again that it was already done. A run without a starter has nobody who can answer the question: nothing is sent, and it stays open until it expires.
- Yes: the Operation is written with `/<wait id>` at the end of its key, after a released `/n` (`op.KeySuffix`), so every yes is a new booking, also with an equal step key. Only a yes of a row with the repeat pin, for the fingerprint and the input digest of the step now, counts; an ordinary Approval yes never does.
- No: the step fails (not refused, so a set of alternatives does not go on), the run stops DECLINED and ends CANCELLED; the report carries `already_done: true` when the earlier step is still SUCCEEDED and not released (narrator rule 12).
- An earlier same step AUTHORIZED, DISPATCHING, UNKNOWN or CANCELLED after it was sent: the run stops uncertain (`errRepeatUncertain`), no question, nothing written. An earlier booking with an open, unknown, failed or sent-and-cancelled cancel: the rule of section 7.1 (`errSupersedeUnknown`).
- Not asked: queries, a capability that needs approval, a step with Approval or Confirm, an earlier FAILED step, a booking whose cancel SUCCEEDED (the key is released as in section 3), repeats in the same run, another account, another lineage, another starter. A retry, a crash resume, an UNKNOWN reconcile and a step kept by a replan find their Operation or their question and ask nothing again.

Gaps left for slice 2: a no that drops the step and goes on with the rest of the plan; the `react` strategy; capabilities and steps that wait for a yes anyway; asking after an UNKNOWN earlier step (deliberately not done: the run stops uncertain); a question when no model can write it (the report fails and the run pauses `report_failed`); the starter check uses the stored request, so a run without a subject only matches runs without one.
