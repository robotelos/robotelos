# ADR 0059: A graph of the things that capabilities return

- **Status:** Accepted, 2026-12-25. The owner took every recommendation of decisions 1 to 13 and answered the four open questions (see "The owner's answers"). Decisions 14 to 17 are an amendment of 2026-12-29, Proposed.
- **Implemented:** slice 1 (robotelos/robotelos#980), for one thing for each result, with a time from its inputs; off by default, `local` and `dev` only (decision 11). Of slice 2 (robotelos/robotelos#981) the reference to an earlier thing and its dataset are built; `qwen3:8b` missed the bar of the dataset on 2026-12-26 (3 of 120 held-out runs named a wrong thing, 1 allowed), so the person confirms each reference. The action that follows from the type (decision 12) is built as well: a capability declares the type it ends (`CapabilityDef.Ends`), `Supersedes` with its `Reference` is gone, and a cancellation always waits for a yes. `qwen3:8b` missed the bar of its dataset too (12 of 120 held-out runs named a wrong thing, 2 allowed), so it is offered to tests only. Slice 3 (robotelos/robotelos#982) is built for an effect that a provider reports as undone and for a thing that the person ends themselves; a new reading of a thing that differs is part of slice 4. Slice 4 is not built.
- **Date:** 2026-12-25
- **Scope:** How the `goal_task` strategy keeps what capabilities return as things with an identity, how those things relate, and how a change to one is traced to the others, across goals.
  - Out of scope: the capability graph (ADR 0019, ADR 0027), which stays derived in memory; the `react` strategy, which never sees either graph; preferences and other memory about a person (robotelos/robotelos#596); search over free text.
- **Depends on:**
  - [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md) (the ledger is the record of what happened);
  - [ADR 0027](0027-typed-ports-derivation-and-progressive-disclosure.md) (typed ports);
  - [ADR 0052](0052-unattended-work-observations-standing-goals-and-successors.md) (observations, lasting effects, successors);
  - robotelos/robotelos#773 (the origin of a stored fact, not decided), before the slices named below;
  - [ADR 0004](0004-retention-erasure-and-gdpr.md) (Proposed) for erasure;
  - ADR 0058 ([pull request 968](https://github.com/robotelos/robotelos/pull/968), Accepted), whose provider-neutral types this ADR reuses.
- **Evidence:** the code on `main` at 9b1b238, read on 2026-12-25, not run. Published results are from the pages linked under "Evidence limits".

## In short

**Problem.** A table booked on Monday, a taxi to it on Tuesday and a reminder on Wednesday are three goals; when the restaurant cancels, nothing linked them, because facts belonged to one goal.

**Options.**

- Facts stay per goal
- Things with identity that capabilities declare they make, linked across goals (chosen)

**Decision.** A capability declares the thing it makes (`Makes`); the engine keeps it with its identity and time, so later goals can refer to it and a cancellation can reach every goal that depends on it. Slice 1 keeps one thing per result and is off by default.

An amendment of 2026-12-29 (Proposed, decisions 14 to 17) adds: after a cancellation the person is asked about what went with it in the same request; to undo something is a new goal with a yes of its own; a thing from a document is kept only for a reason and as a reference; a graph database needs a measured reason.

## Context

A person books a table on Monday. On Tuesday they ask for a taxi to it, and on Wednesday for a reminder. These are three goals. On Friday the restaurant cancels.

### What exists

- **Facts belong to one goal.** The engine writes `robotelos_facts` with the scope `goal` only. The table also allows the scope `resource`, which nothing writes. `source` names the operation that produced a value.
- **An undone effect is noticed.** A capability that declares `Lasting` leaves a row in `robotelos_goal_effects`. When its provider reports the cancellation, the engine starts a successor of that goal (`undoEffects`). It looks at that goal alone.
- **Single relations have their own mechanisms.** `Spans` finds overlapping times within a goal, `Supersedes` pairs a cancellation with its booking, and `Presentation.Refs` carries the identifiers behind a button.
- **`dependsOn` in a plan is an order**, not a statement that one thing is about another.

### What is missing

1. A returned thing has no type and no identity outside its goal. The taxi's goal cannot name the table.
2. Nothing records that the taxi was ordered for the table. `taxi.book` takes a date and a time. The relation is only in what the person said.
3. So after the cancellation the person is asked about the table and still has a taxi and a reminder for it.

Section 14 of the [target architecture](../architecture/robotelos-agent/ROBOTELOS-AGENT-ARCHITECTURE.md) left "goal relations and shared facts across goals" out of the target. This ADR changes that for the things described here, and for nothing else.

## Decisions

1. **Two graphs, kept apart.** The *capability graph* says which kinds of capability fit together. It is derived from the contracts and is not stored (ADR 0019 decision 6 stands). The *thing graph* holds concrete things: this booking, this ride, this letter. It is stored, because the world cannot be derived from code. The two share their type names and nothing else.
   - *Alternative:* one stored graph for both. Rejected: it would bring back the second source of truth for contracts that ADR 0019 removed.

2. **The owner of a capability declares its things; no model extracts them.** `CapabilityDef` gets a declaration, for each output that holds a thing or a list of things: the type (`reservation`), the member that holds the provider's identifier, the times that matter, and the relations to other things of the same result ("this deadline was read from that document").
   - The declaration is checked when the capability is registered, as `Spans` and `Lasting` are.
   - Type and relation names are fixed identifiers, never words of a language that code compares with text.
   - Only results worth keeping are declared: what an action made, and items of the person's own sources. Search hits and offers are not things. They go stale and nothing depends on them.
   - *Alternative:* a model reads results and writes entities and relations. Rejected: see "Evidence limits".

3. **Identity is exact.** A thing is identified by account, owner, source, type and the provider's identifier. The source is the provider or connection, because two restaurants may both use `R-1`. `Lasting.Key` has no source today, so slice 1 joins the two by the operation that produced them, not by comparing keys.
   - Things that may be the same in two systems stay two things. Nothing is merged by similar names or times.
   - *Alternative:* matching by similarity. Rejected for now: a wrong merge moves the wrong appointment, and nobody sees why.

4. **A small, closed set of relations.** Direction is from the thing that would be affected to the thing it rests on.

   | Relation | Meaning | Example |
   |---|---|---|
   | `for` | it exists because of the other | ride `for` reservation |
   | `part_of` | it belongs to the other | leg `part_of` trip |
   | `read_from` | its values were taken from the other | deadline `read_from` letter |

   A new relation needs a case that these three cannot express, and an amendment here.

5. **A relation between goals comes from a reference that code can check.** This is the part that no declaration alone can give.
   - A capability may declare an optional input that refers to a thing: `taxi.book` and `reminder.create` may say what they are `for`.
   - Code offers the person's current things of the fitting types as a short numbered list. The model answers with one of them, with none, or with "unclear". It never writes an identifier.
   - "Unclear" asks the person when the answer changes what is done. Otherwise the thing is kept without the relation.
   - Each relation records how it came about: `declared` by the capability, `chosen` by the model from the list, or `confirmed` by the person.
   - A `chosen` relation may lead to a question or a notice. It never makes an action happen without a yes.
   - *Alternative:* derive the relation from `dependsOn`, or from times that lie close together. Rejected: an order is no meaning, and two things on one evening need not belong together.

6. **PostgreSQL, two tables, no graph extension.** The engine chain gets `robotelos_things` (identity, type, owner, times, the operation that produced it) and `robotelos_thing_links` (from, relation, to, how it came about, the operation, when it began and ended).
   - The values that are kept (decision 13) are facts in `robotelos_facts` with the scope `resource` and the thing's id. No second store of values is made.
   - Things and links are written in the transaction that records the operation's result. A repeated result changes nothing. A result that is `UNKNOWN` or unreadable writes nothing.
   - The ledger stays the record of what happened. If a table disagrees with the ledger, the ledger wins.
   - A link is ended, not overwritten, so that "what did this rest on when it was decided" can be answered.
   - "What rests on this?" is one recursive query, with a depth of three, a limit of 50 things and a guard against cycles. A result that hits a limit says so. (As built, a message names at most ten of them, because it may have 1000 characters.)
   - *Alternative:* Apache AGE or a graph database. Rejected: another system to run for queries of depth three. Property graph queries (SQL/PGQ) were removed from PostgreSQL 19 before its release.

7. **A change to a thing leads to a question, not to an action.** When an effect is undone, or a new reading of a thing differs, code finds the things that rest on it and that still matter by their time.
   - An undone effect already starts a successor. The things that rest on it go into that run as facts, so the person gets one message: the table is gone, and a taxi and a reminder were made for it.
   - Cancelling the taxi is a step like any other, with its approval. An observation still decides nothing (ADR 0052 decision 2).
   - Each change is handled once for each thing and version.
   - *Alternative:* undo the dependent things automatically. Rejected: the person may still want the taxi.

8. **A thing belongs to one person, and an agent sees only what it made.** The owner is the principal of the run. Row-level security separates accounts, and the engine adds the owner to every read.
   - A run without a principal writes no things.
   - At first an agent reads only things made by its own runs for the same person. Sharing between agents is a later decision.
   - Where others read along, the rule of robotelos/robotelos#597 applies: private things are not told.
   - A thing grants no right. Knowing about a booking does not allow changing it.

9. **The prompt gets a few lines, never the graph.** The planner sees things only as the short list of decision 5, or as the facts of a change (decision 7). At most ten are offered: still current by their time, of a type that the chosen capability accepts, newest first. If more fit, the list says so and "unclear" asks the person.

10. **The origin of facts comes first.** Slice 1 stores only what a capability of the catalog returned about its own action. Before anything read from mail, documents or the web becomes a thing, robotelos/robotelos#773 has to say how the origin of a fact is stored and what an untrusted origin may lead to.

11. **No real personal data before erasure is decided.** Things last longer than the conversation in which they were made. ADR 0004 is Proposed, and `db/AGENTS.md` permits no deletion of engine data. The slices run on simulated data until the owner has accepted a rule for retention and erasure that covers both tables and the facts of scope `resource`. *Replaced (2026-12-29):* [ADR 0066](0066-retention-and-erasure-of-things.md) is that rule.

12. **What can be done with a thing follows from its type.** This is where the two graphs meet. A capability that acts on a thing declares the input that names it, with the type it accepts, as in decision 5. A capability that cancels a table would declare that its `reservation_id` names a `reservation`.
    - A first form exists: with `Supersede.Reference` the test capability `restaurant.cancel` names a booking by day, time and restaurant, and the engine binds the identifier from the ledger. That pairs two capabilities by id. The type replaces the pair, so that a table booked by any capability can be cancelled by any capability of the same source that accepts a reservation. There must not be two mechanisms afterwards: slice 2 moves the existing one over, and its tests stay (done: `Supersedes` is removed, `CapabilityDef.Ends` replaces it).
    - From these declarations code derives, in memory, which capabilities of the agent's release accept a thing of a type. Nothing is stored, and no list is written by hand.
    - When the person means a thing, the planner gets the contracts of those capabilities. It needs no description that explains what a reservation is or what can be done with it.
    - Code fills the identifier from the thing, as a binding does (ADR 0027 decision 3). The model never writes it.
    - The identifier goes only to the source that the thing came from. A reservation of one provider is never cancelled at another.
    - If nothing accepts the type, the person is told that it cannot be done here. A plan does not replace a missing "move" by a cancellation and a new booking without saying so.
    - What a type allows is no permission. The policy, the approval and the ownership of decision 8 apply as before.
    - *Alternative:* list the possible actions on each stored thing. Rejected: the list would be out of date with the next release.

13. **Little is copied; the source stays the authority.**

    | What | Kept in Robotelos | Read from the source |
    |---|---|---|
    | Identity, type, owner, times, relations | yes, to find and trace things without a call | a change is taken over with the next reading |
    | Result of an action of our own | yes, it is in the ledger already | the current state, if the source can be read |
    | Content of the person's own items, such as a mail or a letter | no; only the members the capability declares as needed to recognise the item, such as its title | yes, each time it is used |

    - Before a step relies on a value that may have changed, the plan reads it again if the catalog has a capability that reads such a thing. The derivation of ADR 0027 adds that step, as it does for versions today.
    - If nothing can read it, the stored value is used, and the person is told from when it is.
    - A source that cannot be reached is not the same as a thing that is gone. The thing stays, and nothing is concluded from the failure.
    - A thing that the source reports as gone is ended, not deleted.
    - *Alternative:* copy everything, so that answers are fast and work offline. Rejected: it goes stale, and it multiplies the personal data that decision 11 has to erase.
    - *Alternative:* copy nothing but the identifier. Rejected: "the dinner on Friday" could be found only by asking every source.

## Amendment of 2026-12-29 (Proposed)

The four decisions come from a review of the design with the owner. Decision 14 was changed on 2026-12-30, when the owner chose the question instead of a stored relation. It is built: the first part everywhere, the question in `local` and `dev` only (robotelos/robotelos#1123).

14. **What went with a cancelled thing is asked about, not concluded.** "A table and a taxi" in one request is the most common case, and no relation is stored for it: the engine looks for *earlier* things only.
    - When a provider undoes one thing, the run that follows does only that thing again. Code takes the step, or its whole set of alternatives, from the stored plan, and no model plans it. When code cannot rebuild it, the person is told and nothing is booked. The message names what else of the same goal still stands, from the ledger, so this needs no relation and no kept things. Decision 4 of ADR 0052 is amended for it.
    - When the person says no to having it again, or it cannot be arranged again, the engine asks whether to cancel what went with it. That is a thing that is related to the undone one, or one of the same request whose capability declares that it can be for a thing of that type (`CapabilityDef.Refers`). It must still stand and be cancellable.
    - Decision 5 stands: a taxi *can* be for a table without being for this one. So nothing is stored as a relation, the person decides, and no answer keeps the taxi. When another thing of the undone type stands from the same request, nothing is asked.
    - Each question is a goal of its own (decision 15), for one thing that code has pinned.
    - *Alternative:* store the relation `for` with the basis `declared` when a step depends on the other one in the plan. This was the first version of this decision. Rejected: `qwen3:8b` wrote that dependency in 0 of 16 runs of the cases that want it (`evalkit/testdata/baselines/planner-qwen3-8b.json`, planner prompt 21), so the relation would never be stored.
    - *Alternative:* the model says which steps belong together. Rejected for now: `qwen3:8b` missed the bar for such picks (decision 5).
    - *Alternative:* cancel the taxi with the table. Rejected: the person may want to keep it (decision 7).

15. **To undo is new work, with a plan of its own.** The relations say what a change concerns. When the person wants something cancelled, that is a new goal, planned and carried out by the behavior tree as any other, with a yes for each cancellation.
    - The plan of an achieved goal is not opened again. It does not know what was ordered later or in another conversation, and it holds an order and no reasons.
    - *Alternative:* each plan carries the steps that would undo it. Rejected for achieved goals, for these reasons and because the person may want to keep the taxi (decision 7).
    - Taking back earlier steps while a plan still runs, because a later one failed, is another question. The behavior tree is the place for it. It is not designed (docs/PRD.md: compensation is not built).

16. **A thing that is read from a source is kept only for a reason.** Examples are a device, a contract and the invoice for it.
    - A reason is that the person asks for it to be remembered, or that a task has just found it. Nothing is collected in advance: no reading of all invoices, no inventory of a household.
    - Kept are what it is called, the dates that matter, the name of the other party, and a reference to the document: its source and its identifier there. Not kept are the content, prices and contact details (decision 13).
    - The graph answers "which document?", and a capability answers "what does it say?". The capability loads the document each time and checks that the person may see it. A relation gives no right.
    - A document is foreign text. An address or a number in it is used only after the person confirmed it.
    - The person can see, correct and delete what is kept. Two things come first: the origin of facts (decision 10), and retention and erasure as [ADR 0066](0066-retention-and-erasure-of-things.md) decides them. Until both are built, this runs on simulated data only. ADR 0066 counts the period of a thing without a time from the day it was kept. For a device or a contract that is too early, so this has to be settled when the first such thing is built.
    - Open: `for`, `part_of` and `read_from` do not say that a device was bought with an invoice. The first case that needs it decides whether a relation is added (decision 4).

17. **A graph database needs a measured reason.** Decision 6 stays. It is looked at again when a query over the relations, with its indexes, misses the time that a person can wait for, or when questions need paths whose length is not known beforehand. The number of things alone is no reason.

## Slices, in order

Each slice is tested on the real composition with PostgreSQL and scripted models, and with two unrelated sources.

1. **Things and their identity** (decisions 2, 3, 6, 8, 13). Reservation, ride and reminder become things. Tests: a repeated result makes one thing; two providers with the same identifier make two; another account and another person of the account see nothing; an `UNKNOWN` result makes none.
2. **References between goals** (decisions 4, 5, 9, 12). A taxi "to the dinner" refers to the table of an earlier goal. Tests: one fitting thing, several, none; an invented number is refused. "Cancel the dinner" finds the capability by the type of the thing and gets the identifier from code; a thing of another source is refused; a type that nothing accepts is told as not possible.
3. **Tracing a change** (decision 7). The table is cancelled, and the ride and the reminder are named in the one message. Tests: an unrelated ride on the same evening is not named; a ride that is over is not named; the same report twice tells once; nothing is cancelled without a yes. The second source is a machine reservation with a technician's visit.
4. **Things from documents** (decisions 10 and 13, after robotelos/robotelos#773). A letter moves a date, and what was read from it is brought up again. Tests: the content is not stored; a source that cannot be reached ends nothing; a value that changed since it was stored is read again before a step uses it.

## How the benefit is measured

- **Tracing** is code and is tested, not sampled: every affected thing is named, and no other.
- **References** depend on the model. evalkit gets a dataset of requests with a list of things: German, English and at least one more language, with near misses and requests that refer to nothing. A wrong reference counts as worse than a question. The bar is set before the first run.
- **Stop rule:** if the product's small model does not reach the bar, slice 2 always asks the person when a thing could be meant. If that makes too many questions, the graph stops after slice 1.

## Consequences

- A change in the world reaches everything that was made because of it, across goals and conversations.
- "How do you know that?" can be answered from the operation behind a thing.
- Capabilities gain one more declaration that can be wrong. A wrong identifier member splits or joins things, which only tests with two things of a kind catch.
- The graph is only as complete as the references. A taxi ordered without saying what for stays unrelated.
- An agent learns what it can do with a thing from the type, not from longer descriptions. That this makes the product's small model better is an expectation, to be measured with the references.
- Reading again costs a call to the source, and an answer can fail because the source does.
- Some requests need one more model question or one more question to the person.
- Two more tables hold personal data and must follow every rule for retention, export and erasure.
- Relations of connectors (ADR 0058) use the same types and relation names. Their declaration must be one mechanism, not two.

## Alternatives considered

- **Do nothing and let the model read the history.** The taxi may be in another conversation, and code could not test the outcome.
- **One goal for the whole evening.** It works when the person asks for everything at once, as in the dinner scenario. It does not when the wishes come on different days.
- **More single mechanisms like `Lasting`.** Each new pair of capabilities would need its own code.
- **A memory product with a knowledge graph.** It would be a second store beside the facts, which robotelos/robotelos#596 rules out, and its relations are extracted by a model.

## Evidence limits

- Products use the same pattern: Palantir's [Ontology](https://www.palantir.com/docs/foundry/ontology/why-ontology) ties actions to typed objects, and Microsoft's [Fabric IQ ontology](https://learn.microsoft.com/en-us/fabric/iq/ontology/overview) (preview) binds types to data that stays in its source. The pages read give no measured benefit.
- Reviewed ontologies raised the accuracy of agents by 8.2 to 13.2 points; ontologies that agents built themselves gave no significant gain ([OntologyBench](https://arxiv.org/pdf/2612.10226)). It tests questions over enterprise data, not a personal assistant.
- With an 8B model, a graph extracted from conversations changed the accuracy of answers from 0.614 to 0.620. With a stronger model it rose from 0.760 to 0.892. With another way of storing the values the graph was worse in both cases ([Does Memory Need Graphs?](https://arxiv.org/html/2601.01280)).
- No source was found that measures tracing a change through declared relations in an assistant. The benefit claimed here is reasoned from the code and the scenarios, not measured.

## The owner's answers

On 2026-12-25 the owner accepted decisions 1 to 13 as recommended and answered the four questions that were open:

1. The thing graph is part of the target. Section 14 of the target architecture is changed for it, and section 8.5 describes it.
2. A relation that the model chose from the list may be stored without asking the person, because it can only lead to a question or a notice (decision 5).
3. At first only the agent that made a thing sees it (decision 8). Sharing between the agents of a person needs a new decision.
4. A thing has a retention period of its own, not that of its conversation. How long it is, and how things are erased, is not decided. Until then only simulated data is stored (decision 11).
