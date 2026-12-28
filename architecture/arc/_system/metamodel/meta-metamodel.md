---
type: metamodel
construct: meta-metamodel
name: meta-metamodel
aliases: [meta-metamodel, metamodel-language]
universal-fields:
  - {name: id,      kind: scalar, doc: "TYPE-NNN, stable, never reused"}
  - {name: type,    kind: scalar, doc: "the type page's `name`"}
  - {name: title,   kind: scalar, doc: "the page title, in the wiki's ubiquitous language"}
  - {name: status,  kind: enum,   doc: "per the type's `lifecycle`"}
  - {name: created, kind: date}
  - {name: updated, kind: date}
  - {name: sources, kind: link-list, relation: sources}
  - {name: related, kind: link-list, relation: related}
  - {name: tags,    kind: list}
  - {name: aliases, kind: list, optional: true, doc: "other names for the page (Obsidian aliases); any page may carry it, a template need not"}
  - {name: translations, kind: map, optional: true, doc: "the page's title in other languages, keyed by ISO 639-1 code, e.g. `{de: Schulungsanbieter}`; kept apart from `aliases`; any page may carry it, a template need not"}
lifecycles:
  content: [draft, review, accepted, deprecated]
  issue:   [open, in-progress, resolved, wontfix]
  source:  [ingested]
field-kinds: [scalar, enum, bool, int, date, timestamp, list, link, link-list, structured-list, map]
constructs: [type, stereotype, relation, framework, projection, anchor, rule]
---

# The meta-metamodel — the language a metamodel is written in

Everything in `_system/metamodel/` is an instance of one of **seven constructs**.
The constructs are generic: they know nothing about req42, arc42, epics or use
cases. A metamodel for a different method would reuse them unchanged. Each
construct is a markdown page whose **frontmatter is the contract** and whose body
explains. Shared frontmatter on every page: `type: metamodel`, `construct:`,
`name:`, `aliases:`.

**File names.** `<construct>.<name>.md`, and for a stereotype
`stereotype.<type>.<name>.md`, e.g. `type.goal.md`, `relation.parent.md`,
`stereotype.goal.vision.md`. The dot separates the segments; hyphens stay
inside names. File names are unique, so wikilinks such as
`[[stereotype.goal.vision]]` resolve. In frontmatter, metamodel pages refer to
each other by `name:` (`extends: goal`).

**Pages and templates.** A metamodel page holds the fields, the rules and the
explanation of the method, in English. What ends up on a wiki page is in a
template: `_system/templates/<language>/template.<type>.md` and
`template.<type>.<stereotype>.md`, one copy per language. A template's path
follows from this naming rule, so no metamodel page names one.
`robotelos-arc spec draft` assembles a new page from them; agents always
use it (see *Templates* below).

## 1. `type` — a content unit
A kind of page the wiki stores: one folder, one template, one ID prefix.

| key | meaning |
|-----|---------|
| `name` | the value instances carry in `type:` |
| `prefix` | ID prefix, e.g. `FR` |
| `old-prefixes` | optional: prefixes that pages of this type kept from an earlier type, e.g. `[ACT]` on `diagram`. New pages never use them |
| `folder` | where instances live, e.g. `wiki/functional-requirements` |
| `label` | the display name, in English |
| `translations` | optional: the label in other languages, keyed by ISO 639-1 code, e.g. `{de: Ziel}` |
| `lifecycle` | which status list applies: `content`, `issue`, `source` |
| `universal` | `true` (default) ⇒ carries the universal fields (an `optional` one, like `aliases`, may be left out of the template); `false` ⇒ lists every field itself |
| `fields` | the type-specific frontmatter fields: `{name, kind, values?, required?, relation?, stereotypes?, doc}`. A type with sub-kinds declares a field `stereotype` (`kind: enum`); its `values` are the only list of its stereotypes, and its `required` says whether a page must have one. A field with `stereotypes:` applies only to pages with one of those stereotypes |
| `default-stereotype` | optional: the stereotype a new page gets when nothing is chosen; a project may override it in `default_stereotypes:` in `wiki.yaml` |
| `stereotypes-open` | optional, `true`: a project may add its own stereotypes for this type under `custom/stereotypes/` |
| `anchors` | the `_system/anchors/` standards applied to instances |

A type names neither its section nor its projections. Its section is the
framework section whose `types` lists it, and the projections that read it are
those whose `reads` name it. How to phrase a page's title is the first line of
the type page's *Writing a page*.

A field whose `kind` is `link` or `link-list` names the `relation` it instantiates.
A `map` field maps short keys to text, as `translations: {de: Schulungsanbieter}`.
Prose wikilinks in the body are untyped edges and are not declared.

## 2. `relation` — a frontmatter field that carries wikilinks
| key | meaning |
|-----|---------|
| `field` | the frontmatter key |
| `direction` | `directed` or `symmetric` |
| `semantics` | one word: `hierarchy`, `association`, `provenance`, `serves`, `actor`, `beneficiary`, `structure`, `origin`, `revision`, `rationale`, `dependency`, `interaction`, `depicts` |
| `inverse` | the name of the reverse reading (e.g. `children`). When it names another declared relation (`sources` ↔ `ingested-pages`), the reverse is stored in that field on the target; otherwise it is a **projection** |
| `edges` | `{from, to, cardinality, note?}` — the type pairs this field may connect; `to: any` allowed. The lint checks the links on every page against them |

The rule from `_system/workflows/relations.md` follows from `direction`: only a
`symmetric` relation gets its reverse side repaired; a `directed` one never does.

## 3. `framework` — a cabinet of sections
A method's drawers (req42, arc42, or the commons they share). Each section names the
types that live in it. A section with no types is not captured.

| key | meaning |
|-----|---------|
| `links` | optional map of name → `https://` URL for the method itself: `site`, `docs`, `examples`, `template` and others such as `faq` |
| `sections` | `{id, number?, title, translations?, types, projections?, note?, docs?}`. `projections` names the projections shown in the section itself. `docs` lists `https://` URLs that explain this section in the method's own documentation; omit it where no page exists |

Every wiki folder belongs to exactly one section across all frameworks.

An agent that needs more than the template says looks up a section's `docs` first,
then the framework's `links`.

## 4. `projection` — a derived view
Something rendered from pages and never stored (context diagram, story map, goal
coverage). Declaring what it **reads** is what makes "no drift by construction" checkable.

| key | meaning |
|-----|---------|
| `reads` | `{type, fields}` — the fields the projection depends on |
| `output` | the shape of what it shows: `list`, `nested-list`, `table`, `matrix`, `tree`, `graph` or `diagram`. Never a format such as Mermaid: how a tool draws the shape is the tool's business |
| `anchor` | method reference |

A projection is never stored: one that gets persisted has become a type.
Where a tool shows a projection is the tool's business, not the metamodel's.

## 5. `anchor` — a standard applied to instances
Already exists as `_system/anchors/` (frontmatter `type: anchor`, `applies-to`).
The metamodel does not duplicate anchors; type pages reference them by alias.

## 6. `stereotype` — a kind of page within a type
A stereotype extends one type and adds its own fields, rules, guidance and
template. One level only: a stereotype never extends another. A page chooses
its stereotype in the `stereotype:` field. A stereotype gets a page only when
it brings fields, rules, guidance or a template; a value that only classifies
(the deployment node's `host`) stays a value of the `stereotype` field,
explained in the field's `doc:`. Product stereotypes live in
`_system/metamodel/stereotypes/`; on an open type, a project's own in
`custom/stereotypes/`, in the same form, which sync never overwrites and
harvest never carries back.

| key | meaning |
|-----|---------|
| `name` | the value pages carry in `stereotype:`; one of the type's `stereotype` values, or a project's own on an open type |
| `extends` | the type it specializes, e.g. `goal` |
| `fields` | extra frontmatter fields, same shape as a type's `fields`; never one the type already declares. A field several stereotypes share stays on the type with `stereotypes:` |
| `rules` | optional: checks in words that hold for pages of this stereotype |
| `levels` | optional: ordered list, coarse → fine; the values pages carry in `level:`; not the depth in the `parent:` graph. Today only the functional-requirement stereotypes have them |
| `anchors` | checklists: a name for every level, or `{name, levels}` for some |
| `implementable-levels` | the levels that are implemented directly and may carry `delivery` |
| `slice-format` | optional identifier for resolving roadmap slice names, currently `cockburn` (main flow or a directly numbered extension) |
| `delivery-states` | the `delivery` values this stereotype allows; `partial` only where a requirement is built in slices (use case) |
| `summary` | optional: one line for the `/metamodel` page |

`default_stereotypes:` in `_system/wiki.yaml` names, per type, the stereotype
new pages get, e.g. `{functional-requirement: use-case}`; unset, the type's
`default-stereotype` applies.

### Templates

A type's template holds the frontmatter keys of all its fields and the page
body. A stereotype's template holds only its own fields' keys and its body;
a stereotype that declares fields needs one, and on a type without a body of
its own (functional-requirement) every stereotype needs one, in every
language. `robotelos-arc spec draft` assembles a page:

- **Frontmatter:** the type template's keys, without fields whose
  `stereotypes:` leave this stereotype out, then the stereotype template's
  keys. `stereotype:`, `level:`, `id`, `title` and the dates are filled in.
- **Body:** the stereotype template replaces the type template's body. Where
  it writes `<!-- super -->`, the type's body is inserted. Without a
  stereotype template the type template applies alone.
- **Levels:** text before the first `<!-- levels: … -->` marker appears on
  every page; a block runs to the next marker or the end, and a page keeps
  only the blocks naming its level. `super` stands before the first marker.
- **Placeholders and variables:** `{…}` is a placeholder the agent replaces
  or deletes, only in the body and never nested. `{{id}}`, `{{title}}` and
  `{{date}}` are variables the script fills. A template has no comments other
  than the two markers.

## 7. `rule` — a check as data
What `inspect.md` and `relations.md` describe in prose: where it applies, what it
tests, how sure the check is, and what the agent may do about it.

| key | meaning |
|-----|---------|
| `applies-to` | `{type, stereotype?, level?}` |
| `check` | the condition, in words precise enough to implement |
| `confidence` | `high`, `medium`, `low` |
| `action` | `auto-fix`, `ask`, `issue` — advisory enforcement, the human decides |
| `derived-from` | what the rule was extracted from, and ships with a project: a workflow, an anchor checklist or an external standard |

## Citations
Shipped metamodel pages cite no decision records and no requirements of
Systems42 meta: a derived project numbers its own `DR-NNN` and `FR-NNN`, so
such an ID would point to the wrong page. A page states the rule and, where it
helps, the reason in words. The lint fails on a bare `DR-NNN` or `FR-NNN`.

## What the meta-meta level deliberately leaves out
Routes, colours, nav labels, tile layouts, dashboard areas: those are the dashboard's presentation
of the metamodel and stay in the dashboard (systems42-org/systems42-dashboard),
which reads `frameworks/`; the metamodel never depends on it.
