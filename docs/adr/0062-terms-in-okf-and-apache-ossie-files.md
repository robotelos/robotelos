# ADR 0062: What the types of things mean is kept in reviewed term files

- **Status:** Proposed, 2026-12-28.
- **Implemented:** the package `runtime/dataplane/terms` with the terms of the types that capabilities make. The question what a new thing is for can carry them (`ROBOTELOS_ENGINE_TERMS`, off; prompt `refer-terms`), and `robotelos-eval refer --terms` measures that. `robotelos-eval terms` asks whether meanings and relations help a model to understand at all. The product asks without them (decision 7).
- **Date:** 2026-12-28
- **Scope:** Where the assistant's knowledge of what a type such as `reservation` means is written, how the types relate, and how a model gets the part it needs.
  - Out of scope: which capability a request needs (robotelos/robotelos#962); concrete things and their links (ADR 0059); terms that a workspace or a connector brings, which need their own decision.
- **Depends on:**
  - [ADR 0019](0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md) (no stored capability graph);
  - [ADR 0027](0027-typed-ports-derivation-and-progressive-disclosure.md) (typed ports);
  - [ADR 0059](0059-a-graph-of-the-things-capabilities-return.md) (types of things and their relations).
- **Evidence:** the code on `main` at e16f410, and the pages linked under "Evidence limits". The scenarios TB1 to TB7 run with a scripted model. Nothing of this was measured with a model.

## Context

A person says "a taxi to the dinner on Friday". What is stored is a thing of the type `reservation`. That a reservation is a dinner is known from one sentence in the prompts `refer` and `ending`: "A table reserved at a restaurant is a dinner, a lunch, a meal or an evening out; a ride is a taxi or the way somewhere."

The sentence is in two prompts, it is read when no reservation is involved, and every new type makes both longer. How types relate, for example that a ride can be for a reservation, is in Go only and no model is told.

## Decisions

1. **A term is a file that a person has reviewed.** It says what a type means in one or two sentences and which words people use for it, in several languages. A term is shown to a model only when a person confirmed it as it stands. A review from before the last change does not count. Evaluations can ask for unreviewed terms.
   - *Alternative:* the model writes terms from what it sees. Rejected: in the study linked below, ontologies that agents built themselves brought no significant gain, reviewed ones did.

2. **Meaning and words are in the Open Knowledge Format 0.3, relations in an ontology of Apache Ossie.** The first has reviews, a status and an origin, but its links have no kind. The second has supertypes and named relations with a sentence for each, but no place for words. Each fact is in one of the two.
   - *Alternative:* own keys for relations in the term files. Rejected: no other tool could read them.
   - *Alternative:* RDF with OWL or SHACL. Rejected: a stack of its own for a few terms. The ontology can carry IRIs, so an export stays possible.

3. **The formats end at the reader.** Both are young and still change in breaking ways. The rest of the code sees Go types only. The version of the ontology is fixed, and a part of the format that is not supported is refused and not skipped.

4. **The graph is in memory.** It is read from the binary once. There is no table and no graph database: the terms are few and the ways between them short.

5. **Code picks the terms, the model reads the excerpt.** Code knows the types that a question is about and takes their terms. A relation to a supertype is said of the types at hand. Code never compares the words with what a person wrote, so no language is preferred.

6. **The contracts stay the source for what a capability does.** `CheckTerms` compares: each type that a capability makes, ends or refers to has a term, and the ontology allows each relation that it declares.

7. **A prompt uses terms only after a measurement.** The bars are set in code before the first run: the question for an earlier thing gets no worse, and terms or relations have to help with questions that need them. If neither helps, the package is removed.

## Consequences

- A new type of thing needs a term and a concept, or the test of the catalog fails.
- A change of a term is a change of what a model reads. It needs a review by a person, and an evaluation once a prompt uses it.
- The names of the terms are the stored types of ADR 0059, so a term is never renamed.

## Evidence limits

- [OntologyBench](https://arxiv.org/pdf/2612.10226): reviewed ontologies helped agents with questions about company data by 8 to 13 points. They were read by larger models than `qwen3:8b`.
- [Exploration modules in small language models](https://arxiv.org/html/2509.07399): models of 0.5 to 8 billion parameters gained nothing on average from walking a graph themselves, and did gain when a retriever chose what they read.
- No study was found that shows better answers because of the Open Knowledge Format or Apache Ossie themselves. They are chosen because they can be reviewed and exchanged.

Specifications: [Open Knowledge Format](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), [Apache Ossie ontology](https://github.com/apache/ossie/blob/main/ontology/ontology.md).
