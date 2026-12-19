# Project-specific stereotypes

A project's own stereotypes live here, one page each (FR-023, DR-044).
`custom/` holds what a project customizes, outside the product files in
`_system/`. Only a type whose page says `stereotypes-open: true` takes project
stereotypes; today that is the functional requirement.

A project stereotype has the same form as a shipped one. Start from a copy of
one in `_system/metamodel/stereotypes/` and change it:

- the page here, `stereotype.<type>.<name>.md`, with `type: metamodel`,
  `construct: stereotype`, `name`, `extends`, `fields`, and for a functional
  requirement `levels`, `anchors`, `implementable-levels`; its body explains
  how to write such a page;
- its template in `custom/templates/<language>/template.<type>.<name>.md`,
  with the keys of its fields as frontmatter and the page body, cut into
  blocks by `<!-- levels: … -->` markers.

The name must not clash with a shipped stereotype.
`python3 _system/scripts/metamodel-lint.py` checks both files, and
`python3 _system/scripts/new-page.py` assembles pages from them.

To make a stereotype the default for new pages of its type, set
`default_stereotypes: {functional-requirement: <name>}` in `_system/wiki.yaml`;
unset, the type's own default applies (`agile`).

`make sync` refreshes only this README and never overwrites, adds or deletes a
stereotype here; `make harvest` never carries these files back to Systems42.
