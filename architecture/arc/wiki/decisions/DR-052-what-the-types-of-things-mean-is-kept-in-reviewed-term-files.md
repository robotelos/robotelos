---
id: DR-052
type: decision-record
title: "What the types of things mean is kept in reviewed term files"
status: draft
local-authoring: true
created: 2026-12-29
updated: 2026-12-29
sources: ["[[raw/sources/SRC-019-terms-things-and-their-relations-design-review-2026-12-29]]"]
related: []
tags: [decision-record, adr-0062]
aliases: ["ADR 0062"]
kind: architecture
decided: 2026-12-28
decision-makers: []
consulted: []
informed: []
drivers: ["[[FR-151-explain-the-words-of-an-organization-to-its-agent]]"]
amends: []
superseded-by: []
---

# What the types of things mean is kept in reviewed term files

> follows [[MADR]]. Mirrors robotelos [ADR 0062](https://github.com/robotelos/robotelos/blob/main/docs/adr/0062-terms-in-okf-and-apache-ossie-files.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

A person says "a taxi to the dinner", and stored is a thing of the type `reservation`. What a type means was written in prompts, which grow with each type. An organization also has words that no model can know.

Details: [ADR 0062](https://github.com/robotelos/robotelos/blob/main/docs/adr/0062-terms-in-okf-and-apache-ossie-files.md), section "Context".

## Considered Options

- Meanings stay in the prompts, or a model writes them
- Reviewed files for the terms of the platform, read into memory (chosen)
- A graph database, or RDF with OWL or SHACL
- For the words of an organization: a glossary resource with a block of its own in the prompt, or text in the instructions of the agent (chosen)

The reasons for and against each are in [ADR 0062](https://github.com/robotelos/robotelos/blob/main/docs/adr/0062-terms-in-okf-and-apache-ossie-files.md).

## Decision Outcome

The terms of the platform are files in the Open Knowledge Format, their relations an Apache Ossie ontology. Both are read into memory, because they are few and change only with a release. A prompt uses them only after a measurement showed that they help. The words of an organization are text in the instructions of its agent: a block of its own brought no better answers. Concrete things of a person are not terms; they are in PostgreSQL ([[DR-051-a-graph-of-the-things-that-capabilities-return]]).

- **robotelos status:** Proposed; decision 8 (words of an organization) taken by the owner on 2026-12-29
- **Implemented:** the package `runtime/dataplane/terms`; no prompt of the product uses it

## More Information

Measurements: section "Measurements" of the ADR, and section 3.63 of the scenario document.
