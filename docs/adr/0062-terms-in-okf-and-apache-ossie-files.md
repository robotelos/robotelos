# ADR 0062: What the types of things mean is kept in reviewed term files

- **Status:** Proposed, 2026-12-28. Decision 8 was taken by the owner on 2026-12-29.
- **Implemented:** the package `runtime/dataplane/terms` with the terms of the types that capabilities make. The question what a new thing is for can carry them (`ROBOTELOS_ENGINE_TERMS`, off; prompt `refer-terms`), and `robotelos-eval refer --terms` measures that. `robotelos-eval terms` asks whether meanings and relations help a model to understand at all. `robotelos-eval glossary` asks whether an agent answers better with the words of its company: it does, and as text in its instructions as well as in a block of its own (section 3.63 of the scenarios). The product asks without them (decision 7).
- **Date:** 2026-12-28
- **Scope:** Where the assistant's knowledge of what a type such as `reservation` means is written, how the types relate, and how a model gets the part it needs.
  - Out of scope: which capability a request needs (robotelos/robotelos#962); concrete things and their links (ADR 0059); terms that a connector brings, which need their own decision.
- **Depends on:**
  - [ADR 0019](0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md) (no stored capability graph);
  - [ADR 0027](0027-typed-ports-derivation-and-progressive-disclosure.md) (typed ports);
  - [ADR 0059](0059-a-graph-of-the-things-capabilities-return.md) (types of things and their relations).
- **Evidence:** the code on `main` at e16f410, and the pages linked under "Evidence limits". The scenarios TB1 to TB7 run with a scripted model. What was measured with a model is under "Measurements".

## In short

**Problem.** A person says "a taxi to the dinner", and stored is a thing of the type `reservation`. What a type means was written in prompts, which grow with each type. An organization also has words that no model can know.

**Options.**

- Meanings stay in the prompts, or a model writes them
- Reviewed files for the terms of the platform, read into memory (chosen)
- A graph database, or RDF with OWL or SHACL
- For the words of an organization: a glossary resource with a block of its own in the prompt, or text in the instructions of the agent (chosen)

**Decision.** The terms of the platform are files in the Open Knowledge Format, their relations an Apache Ossie ontology. Both are read into memory, because they are few and change only with a release. A prompt uses them only after a measurement showed that they help. The words of an organization are text in the instructions of its agent: a block of its own brought no better answers. Concrete things of a person are not terms; they are in PostgreSQL ([ADR 0059](0059-a-graph-of-the-things-capabilities-return.md)).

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
   - Measured on 2026-12-29 with invented terms and three relations each: an excerpt over two relations takes 0.3 ms with 4,000 terms. Loading takes 0.5 s for 1,000 terms and 8.4 s for 4,000, because each term is compared with each other. An index in the code would remove that; a database is not needed for it.
   - The prompt is full long before the memory is: all terms are given up to about 50 of them (an estimate, at 35 to 40 tokens each).

5. **Code picks the terms, the model reads the excerpt.** Code knows the types that a question is about and takes their terms. A relation to a supertype is said of the types at hand. Code never compares the words with what a person wrote, so no language is preferred.

6. **The contracts stay the source for what a capability does.** `CheckTerms` compares: each type that a capability makes, ends or refers to has a term, and the ontology allows each relation that it declares.

7. **A prompt uses terms only after a measurement.** The bars are set in code before the first run: the question for an earlier thing gets no worse, and terms or relations have to help with questions that need them. If neither helps, the package is removed.

8. **The words of a company are text in the instructions of its agent.** An operator writes them at the end of the prompt, one line for each word, with its meaning and its relations as sentences.
   - Reason: with `qwen3:8b` a glossary as text brought 66 of 90 right answers, a block of its own 69, and none 18 (section 3.63 of the scenarios). The difference between text and block is one question of 30.
   - *Alternative:* a glossary as a resource of the control plane, with a block in the prompt and a page in the console. Not built: it brings no better answers.
   - It is looked at again when many agents have to share one glossary, or when a glossary is too long to be given as a whole. Neither was measured.
   - A glossary explains and does not enforce. What needs a yes is declared by the capability (robotelos/robotelos#874).

## Consequences

- A new type of thing needs a term and a concept, or the test of the catalog fails.
- A change of a term is a change of what a model reads. It needs a review by a person, and an evaluation once a prompt uses it.
- The names of the terms are the stored types of ADR 0059, so a term is never renamed.

## Measurements

2026-12-29, `qwen3:8b` with a context of 16384 tokens, held-out cases, k=3, no failed call.

**Do terms help to understand?** `robotelos-eval terms`, prompt `terms-eval@1`, 45 questions:

| The question carries | Right, of 135 | Right with two relations, of 72 | Input tokens, median |
| --- | --- | --- | --- |
| `names` | 49 | 23 | 524 |
| `excerpt` (meanings) | 76 | 21 | 726 |
| `related` (meanings and relations) | 125 | 62 | 797 |
| `all` (every term) | 124 | 61 | 1511 |

Both bars are met: the meanings bring 20.0 points, and the relations 56.9 points on the questions that need two of them. The gain is largest for words with a meaning of the house (14, 27 and 45 right of 45), smallest for words that the model knows (29, 30 and 35 of 45).

**Do they help the question for an earlier thing?** `robotelos-eval refer`, 40 requests: no. Without terms 108 of 120 answers are right, with them 93 (`names`), 98 (`excerpt`), 96 (`related`) and 96 (`all`). The model says more often that nothing is meant. Six changes of the prompt and of the place of the terms were tried on the 34 dev requests: none had more of them right every time than the unchanged prompt with terms (32, against 33 without terms), so none was run on the held-out ones.

What follows: the package stays, and `ROBOTELOS_ENGINE_TERMS` stays off, because the question for an earlier thing got worse (decision 7). Terms are worth their tokens where a word means something that the model cannot know. Decision 8 says how the words of a company reach an agent.

Limits: one author wrote the terms and the questions. The relations reach the model as sentences, so the numbers show that the knowledge helps, and not that a graph is better than a well-chosen text.

## Evidence limits

- [OntologyBench](https://arxiv.org/pdf/2612.10226): reviewed ontologies helped agents with questions about company data by 8 to 13 points. They were read by larger models than `qwen3:8b`.
- [Exploration modules in small language models](https://arxiv.org/html/2509.07399): models of 0.5 to 8 billion parameters gained nothing on average from walking a graph themselves, and did gain when a retriever chose what they read.
- No study was found that shows better answers because of the Open Knowledge Format or Apache Ossie themselves. They are chosen because they can be reviewed and exchanged.

Specifications: [Open Knowledge Format](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), [Apache Ossie ontology](https://github.com/apache/ossie/blob/main/ontology/ontology.md).
