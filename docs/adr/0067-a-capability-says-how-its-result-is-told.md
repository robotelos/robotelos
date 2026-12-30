# ADR 0067: A capability says how its result is told

- **Status:** Accepted, 2026-12-30 (robotelos/robotelos#990). The owner chose the own text of each capability after the comparison below.
- **Implemented:** `taskplanner.Result.Telling`, the texts of the product capabilities (`runtime/dataplane/capabilities/telling.go`), the engine that gives them to the narrator with the outputs, narrator prompt 66.
- **Date:** 2026-12-30
- **Scope:** How the narrator learns what the outputs of a capability mean and how they are told.
  - Out of scope: forged instructions in texts that others wrote. A text does not stop them reliably; code has to (see Consequences).

## In short

**Problem.** The narrator's prompt had a rule for each kind of result it knew: web pages, offers, places, dates from documents, photos. A new capability got no rule until someone changed the prompt, and its results were then mostly told wrongly: a guess as a fact, or private entries not mentioned.

**Options.**

- Keep the rules in the prompt
- A closed set of roles for parts of the outputs (guess, unconfirmed, foreign text, and so on) with a rule for each role, and a short note
- A text of each capability that says how its outputs are told (chosen)

**Decision.** A capability declares a text beside its outputs. The engine gives the narrator the texts of the capabilities whose outputs a message tells, and the prompt has no rule about any single capability.

## Context

Measured with `qwen3:8b`, three runs for each case, held-out set, no failed call, at commit 443aea05. The new sources are capabilities the prompt had no rule for; the cases and their texts have one author.

| What the narrator got | Right for new sources (of 33 runs) | Right for known sources (of 39 runs) |
|---|---|---|
| The rules in the prompt | 3 | 24 |
| Roles and a short note | 6 | 27 |
| A text of the capability | 20 | 26 |

The bars were set before the first run: a way had to tell new sources at least 15 points better than the prompt, and keep the known ones. Own texts did (+51.5 points), roles did not (+9.1).

## Decision

1. **The text is a member of the declaration.** `CapabilityDef.Telling`, written by the owner of the capability and trusted like its description. A stored catalog without it is read as before.
2. **The engine adds it, not the model.** A fact with outputs carries `telling`, with the texts of the steps whose outputs it holds, each once and in the order of the plan.
3. **The prompt has one general rule** for outputs and says that `telling` is to be followed. It names no capability.
4. **The texts of the product capabilities are the former rules, unchanged.**

## Consequences

- A new capability needs no change of the prompt.
- The text is sent with each message that tells outputs, so a long text costs input every time. The prompt itself got shorter.
- The roles of option 2 would have let code check what was said. Free text does not.
- With their own texts, forged instructions in an advertisement or a page still reached the person in some runs. A check in code is a separate piece of work.
- Measured with one small local model. The product prompt differs from the measured one in that it does not explain roles; it was not measured again when this was written.
