## In plain words

<!-- At most about 200 words, no identifiers or file paths.
What changes: what someone can now do, or what stops happening.
Why: what was missing or broken.
How: the idea, not the implementation. -->

## What changed

<!-- The mechanism and the failure modes, by area. -->

## How it was verified

<!-- The exact commands and their results. Say what you did not verify.
`make check` from the repository root, or `./scripts/check.ps1` on Windows without make.
For PostgreSQL, RLS or migration changes also `make test-integration`.
For a speed-up claim, cite the `benchstat` result. -->

## Risk and rollback

<!-- What could go wrong, and how to undo the change. -->

## Related issue

<!-- Write "Closes <issue URL>" only when this pull request finishes the issue; otherwise "Refs <issue URL>".
Link in full (https://github.com/robotelos/robotelos/issues/<number>), not as a bare number. -->

## Checklist

- [ ] Tests assert behaviour (not only execute code) and cover the failure path
- [ ] Docs or `site/` updated where architecture, behaviour, commands or known gaps changed
- [ ] New Go and proto files carry the SPDX header
- [ ] Migrations only as described in `db/AGENTS.md`; no applied migration edited
- [ ] No credentials, tokens or local files committed
