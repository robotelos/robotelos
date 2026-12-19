---
version: "0.7"
---

# Metamodel version

The version of this metamodel. A dashboard release lists the versions it
supports and warns when the wiki's version is not among them.

**When the version goes up.** One step whenever a dashboard or a synced
project has to react: a type, field, relation, framework section or projection
is added, removed or renamed. Wording, examples and documentation do not
change the version. Each step gets an entry in `CHANGELOG.md` that names what
changed.

**History.**
- 0.7 (2026-12-06): R4 (Resources & Teams) adds the `resource` type (`RES-NNN`,
  `wiki/resources/`) and the `members` relation. R5 (Roadmap) adds `roadmap-entry`
  (`RDM-NNN`, `wiki/roadmap/`), `roadmap-targets`, `responsible`, a `uses` edge to
  resources, and the optional `slice-format` on stereotypes. **Breaking:**
  remove the FR `release` field and derive release grouping from roadmap
  entries in both Story Map and backlog ranking. Migrate existing projects.
- 0.6 (2026-12-03): keys whose names misled, or that followed from other
  keys (meta#140). Framework `blocks:` become `sections:`; types lose
  `block`, `naming` and `projections`; frameworks lose `area`; sections lose
  `scope`; projections lose `stored` and `implemented`; relations lose
  `reciprocity`, `inverse_stored` and `inverse_field`; a rule's `source` is
  `derived-from`; `label_de` and `title_de` become `translations`; snake_case
  keys become kebab-case (`applies-to`, `old-prefixes`,
  `implementable-levels`, `delivery-states`, `universal-fields`,
  `field-kinds`, and on pages `short-title` and `context-role`); the vision's
  `tile_claim` goes. Shipped metamodel pages cite no `DR-NNN` or `FR-NNN`.
- 0.5 (2026-12-03): types and stereotypes (meta#77). Notations
  become functional-requirement stereotypes (`stereotype:` replaces
  `notation:` on FR pages); goal and domain term get stereotype pages; file
  names `<construct>.<name>.md`; templates in `_system/templates/<language>/`;
  `template:` leaves the type pages; `stereotypes:` on fields,
  `default-stereotype` and `stereotypes-open` on types.
- 0.4 (2026-12-02): the optional universal field `translations` and the field
  kind `map` (meta#143).
- 0.3 (2026-12-02): `stereotypes:` leaves the type pages (the `stereotype`
  field's values are the list), the deployment node loses `drivers:`, and the
  projection `governed-by` is renamed `concepts-applied` (meta#106).
- 0.2 (2026-12-02): sections renumbered (meta#114), `diagram` replaces
  `activity-model`, `shows` replaces `actors` (meta#102), `old_prefixes` on type
  pages, `links` and `docs` on framework pages, Q42 `dimensions` replace the
  ISO 25010 `attribute` on quality requirements (meta#35).
- 0.1: the first explicit metamodel.
