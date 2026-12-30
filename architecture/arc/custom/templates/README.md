# The project's own page templates

A file here replaces the template of the same name in `_system/templates/`.
`go run ./cmd/robotelos-arc templates export page/<type>[.<stereotype>]` copies
one here, `templates list` shows which applies, and `lint` checks it.

## Templates of project-specific stereotypes

The templates of the stereotypes in `custom/stereotypes/`, one folder per
language: `custom/templates/<language>/template.<type>.<name>.md`. The
language is `language:` in `_system/wiki.yaml`, else `en`. See
`custom/stereotypes/README.md`.

`make sync` refreshes only this README and never touches a template here.
