# Design: a capability that supersedes another, and the idempotency key

> Status: DRAFT for agreement | 2026-12-07 | Nothing is built. Code read at `5081f57` on main; every file:line below was read, nothing was run. Follow-up of issue 56 (double booking, first slice built in PR 85).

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

The new key adds the number of releases to the old one: `conversation/op_key/<12 hex>/<n>` with `n` as the count of superseding steps seen for that resource. A repeat of the same step after the release gets the same new key, so a retry of the second booking is still one booking. The old key shape for `n = 0` stays as it is, so stored keys do not change.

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

## 7. Open question for the owner

Is a release by a declared superseding capability the rule you want, or should the agent state in the step that a new booking is meant (an explicit "new" marker on the step)? The first needs no change in the plans; the second makes the intent visible in the ledger but asks the agent to remember it.
