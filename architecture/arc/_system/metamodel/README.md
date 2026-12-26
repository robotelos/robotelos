# metamodel

The wiki's **metamodel, made explicit**: one page per content type, relation,
framework, projection, stereotype and rule, each with machine-readable frontmatter and a short
human explanation. Before this folder existed the same facts were restated in
`CLAUDE.md`, the templates, the dashboard catalog, three dictionaries in the
dashboard app, two req42 docs and the workflows — and drifted.

The decisions behind this metamodel are the decision records of
[Systems42 meta](https://github.com/systems42-org/meta/tree/main/wiki/decisions).
The pages here cite none of them: a project numbers its own decisions.

Two levels, deliberately separated:

| Level | Where | Stability | Content |
|-------|-------|-----------|---------|
| **Meta-meta** — the *language* | `meta-metamodel.md` | stable, framework-agnostic | the seven constructs a metamodel is written in: `type`, `stereotype`, `relation`, `framework`, `projection`, `anchor`, `rule` — and the frontmatter each one carries |
| **Meta** — the *instances* | `types/`, `stereotypes/`, `relations/`, `frameworks/`, `projections/`, `rules/` | specific, grows with the method | the content types, their stereotypes, fields and relations, the functional-requirement levels, the req42 / arc42 / commons blocks, and the projections the dashboard renders |

Reuse in another project: copy the whole folder with `make new` (it is a product
path). Adding arc42 means adding `types/` and a `frameworks/framework.arc42.md`
section list — the meta-meta level does not change.

## Reading order
1. `meta-metamodel.md` — the language. Its version, and when the version goes up, are in `metamodel-version.md`.
2. `frameworks/framework.req42.md` — which drawers exist and which types live in each.
3. `types/type.*.md` — one page per content type; links to its relations and anchors.
4. `relations/relation.*.md` — one page per frontmatter field that carries wikilinks.
5. `projections/projection.*.md` — the derived views; what they read, never what they store.
6. `stereotypes/stereotype.<type>.*.md` — one page per stereotype that brings fields, rules, guidance or a template: the goal's vision and objective, the domain term's entity, value-object and sum-type, and the functional-requirement stereotypes with their levels. A project's own live in `custom/stereotypes/`. The templates are in `_system/templates/<language>/`.
7. `rules/` — inspect / relations checks as data (first three extracted; more to follow).

## Consumers
- **Humans and the agent**: this is the explanation of the schema. `AGENTS.md`
  keeps its one-line-per-type table and points here for the rest; `CLAUDE.md`
  imports `AGENTS.md` for Claude Code.
- **`_system/scripts/metamodel-lint.py`**: checks every type and stereotype page against its
  templates (field sets must match exactly), every relation against the types it
  names, every framework section against the wiki folders, every projection against
  the fields it reads, and the links on every page against the relations' `edges`.
  Run from the repo root: `python3 _system/scripts/metamodel-lint.py`.
- **Dashboard**: `/metamodel` (≡ menu → Metamodel) renders this folder — the
  types as a network grouped by section, the relations as arrows, and tables with
  each construct's definition, fields and a live example page. Follow-up:
  `catalog.py` and the prefix/folder/label dictionaries
  in `app.py` are to be derived from `frameworks/` and `types/`; today they are
  still hand-maintained and the lint compares them.

## Conventions
- File names are `<construct>.<name>.md` (`type.goal.md`, `relation.parent.md`,
  `stereotype.goal.vision.md`), so Obsidian basenames never collide with each
  other, the templates or `_system/anchors/`.
- Frontmatter keys are the contract (`meta-metamodel.md` lists them); the body is
  explanation and may cite anchors with wikilinks, never decision records (a derived project has its own).
- Universal fields (`id, type, title, status, created, updated, sources, related, tags`,
  and the optional `aliases`) are declared once in `meta-metamodel.md`, not repeated
  on every type page. An `optional: true` universal field may sit on any page; a
  template need not carry it.
- English throughout, like the rest of `_system/`.
