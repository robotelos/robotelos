---
name: architecture-context
description: Find the architecture documentation and decisions that govern a file before changing it in robotelos — which canonical document covers the area, which ADR settled the design, and what is still only a proposal. Use before designing or reviewing a change in an unfamiliar package, when a change looks like it contradicts an existing decision, or when asked where something is documented.
version: "1.0.0"
---

# Architecture context (robotelos)

Ask which two or three documents govern the code in front of you. Do not browse the whole
`docs/` tree.

## Where to look

| Document | Holds | Trust |
|---|---|---|
| `docs/README.md` | The index of all documents with their status class, the authority for each concept, and what is legacy | Start here |
| `docs/architecture/README.md` | Glossary, the status convention, the rules for one authority per concept | Read once |
| `docs/PRD.md` | Product invariants (sections 3, 6, 7) | Authoritative for intent |
| `docs/adr/NNNN-*.md` | Decisions and why they were taken | Authoritative when `Status: Accepted`; see below for `Proposed` |
| `docs/architecture/**/*.md` | Designs, plans and records; each has a `> Status:` banner under its title | As its banner says (below) |
| `internal/architecture/architecture_test.go` | The allowed dependency direction between top-level packages | Enforced by `go test` |
| Requirements wiki: repository robotelos/robotelos-arc, https://arc.robotelos.dev | Requirements and the reasons behind decisions | Secondary. Pages are drafts, not accepted requirements. An Accepted ADR or the code here wins when they differ |

The code is the only proof of what shipped. A plan is never evidence that something exists.

## Read the status first

Each ADR has a `Status:` line near the top and, under it, an `Implemented:` line. `Status` says whether the decision
holds; `Implemented` (`yes`, `partly`, `no`) says whether the code follows it. Check both before complying:

- `Accepted`: holds now. Comply with it, and do not propose the options it rejects. This is so even when
  `Implemented` is `partly` or `no`: the decision binds new work, the code is not there yet.
- `Proposed` with `Implemented: no`: written, not agreed. Do not treat it as a constraint.
- `Proposed` with `Implemented: yes` or `partly`: the code already follows it. Do not ignore it and do not build
  against it; treat the built part as the current design and ask before changing it. (ADR 0010, 0013, 0014, 0015 and
  0018 were in this state until they were accepted on 2026-11-25.)
- `Superseded`: read the document that replaced it, named in the ADR.

Every other document under `docs/` has a banner as the first line under its title:
`> Status: <CLASS> | <date> | <what was verified>`. The classes are defined in `docs/architecture/README.md`, section 3:

- `IMPLEMENTED`: describes what the code does; rely on it, and trust the code where they differ.
- `TARGET`: decided direction, possibly built in part; implement towards it.
- `PLAN`: an agreed sequence of work; take tasks from it. Not evidence that anything exists.
- `PROPOSED`: not agreed; not a constraint.
- `HISTORICAL`: superseded or a dated record; read the successor it names, do not implement from it.

ADR 0007 (web architecture and identity) is an earlier proposal; ADR 0008 (license strategy) is accepted:
Apache-2.0 for the whole repository.

## Dependency direction

Top-level packages may import only what `internal/architecture` allows. Run
`go test ./internal/architecture/...` after moving code or adding an import. Keep domain and
application packages free of provider-specific models (Substrate protobufs, Kubernetes types).
Those belong in adapters.

## When you make a decision

Write the ADR in `docs/adr/` on the branch where the decision is made, and add it to the table in
`docs/README.md`. Use the next free number. An ADR records a decision, not a shipment. Give it a
`Status:` line and an `Implemented:` line, the context, the decision, the options rejected with a reason, and the
consequences, negative ones included.

## Keep citations stable

Cite code by symbol or package path. Line numbers go stale as soon as the file grows: a plan or a dated
record that gives them holds only for the date it names, so search for the symbol.
