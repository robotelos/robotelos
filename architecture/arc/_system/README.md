# _system

Internal machinery for the wiki. Not requirements content — this is *about* the wiki.

- `writing-style.md` — writing guidance for new and changed text.
- `workflows/` — the operating procedures the agent follows: **capture** (formerly ingest), **inspect**
  (formerly audit; content lint), **resolve** (formerly clarify), **implement**, **recover** (alias archeology), **relations** (graph/link lint), **report**. `AGENTS.md` points here.
- `metamodel/` — the explicit metamodel: `meta-metamodel.md` is the
  framework-agnostic language (type, relation, framework, projection, anchor,
  stereotype, rule); `types/`, `stereotypes/`, `relations/`, `frameworks/`,
  `projections/`, `rules/` are the req42 instances. `robotelos-arc lint`
  keeps templates, wiki folders and anchors in agreement with it.
- `templates/<language>/` — what ends up on a new page, one file per type and
  per stereotype that brings fields or a body. `robotelos-arc spec draft`
  assembles a page from them; agents always use it.
- `anchors/` — reusable methodological standards (SMART, PAM, user-story-format,
  INVEST, MoSCoW) cited across content types. Method, not domain knowledge; see its
  own README.
- `wiki.yaml` — project identity (system name, tagline). Filled in during
  bootstrap; the dashboard reads it live.
- The tools are the Go command `robotelos-arc` in `cmd/robotelos-arc` of this
  repository, run from the repository root with `go run ./cmd/robotelos-arc`:
  `lint` (metamodel, templates, pages and links), `spec draft` (new pages),
  `delivery drift` (changed requirements) and `concepts` (deterministic support
  for `workflows/relations.md`). Hugo renders the pages in `site/`.
