---
type: metamodel
construct: type
name: source
aliases: [type-source, SRC]
prefix: SRC
folder: raw/sources
label: Source
translations: {de: Quelle}
lifecycle: source
universal: false
fields:
  - {name: id, kind: scalar}
  - {name: type, kind: scalar}
  - {name: title, kind: scalar}
  - {name: status, kind: enum, values: [ingested]}
  - {name: created, kind: date}
  - {name: updated, kind: date}
  - {name: tags, kind: list}
  - {name: source-type, kind: enum, values: [interview, transcript, document, spec, email, ticket, diagram, observation]}
  - {name: origin, kind: scalar, doc: "raw/ingested/<file> after archiving, or author / URL"}
  - {name: captured, kind: date}
  - {name: sha256, kind: scalar, doc: "body hash of the original; inspect checks for drift"}
  - {name: ingested-pages, kind: link-list, relation: ingested-pages}
anchors: []
---

# Type: source

The provenance layer, not a wiki type: lives in `raw/sources/`, belongs to no
section, has its own lifecycle and no `sources` / `related` fields. Every wiki claim
points at one through [[relation.sources]]; the source lists the pages it touched in
[[relation.ingested-pages]].

## Writing a page

- Title: the source's own title, e.g. "Interview with the training team".

Slim provenance record: frontmatter + ONE summary line, in raw/sources/. No Summary/Key-takeaways/Provenance prose. The two lists below hold what the human answered and decided during the capture (capture.md, step 6), one line each. Leave a list out when it is empty.

- `origin:` `raw/<file>` for documents, or author, system or URL
- `sha256:` the body hash for drift detection (`shasum -a 256`); `n/a` if there is no file
- `ingested-pages:` `[[...]]` wiki pages this source touched
