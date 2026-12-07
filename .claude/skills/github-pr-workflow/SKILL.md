---
name: github-pr-workflow
description: "Open or update a pull request in robotelos — the branch and commit shape, the description a reviewer can land without questions, the checks to run and report, and replying to review comments. The repository is on GitHub (robotelos/robotelos, base main), so use gh and bind the PR to the session."
version: "1.0.0"
---

# Pull requests (robotelos)

Ship a pull request a reviewer can land without follow-up questions.

## Branch and commits

- Branch: `<type>/<issue>-<slug>` with `feat/`, `fix/`, `chore/` or `docs/`.
- Rebase on `main` before review so the diff is current.
- One commit per logical change. Add the co-author lines the session asks for.
- Sign off every commit with `git commit -s`, matching the commit author (DCO, see `AGENTS.md`, "Commits"). Re-sign after a rebase with `git rebase --signoff origin/main`.
- Review your own diff against `$(git merge-base origin/main HEAD)`. A two-dot diff shows
  `main`'s commits as reversions.
- Never commit a credential, token, key or local `.env` file (see `credentials`).
- Commit only when asked to.

## Before opening

Run `make check` from the repository root and report the result. For PostgreSQL, RLS or migration
changes, also run `make test-integration` (it needs a container engine or
`ROBOTELOS_TEST_DATABASE_URL`). For a speed-up claim, cite the `benchstat` result.

Migrations: never edit an applied migration. Add a new file in the chain whose tables change: `db/migrations/`, `db/control/migrations/` or `db/data/migrations/` (see `db/README.md`).
Any new table with an `account_id` needs an RLS policy, and the pgTAP suite in `db/tests/` fails
without one.

## Opening it

```bash
gh pr create --repo robotelos/robotelos --base main --head "$(git rev-parse --abbrev-ref HEAD)" \
  --title "…" --body-file /path/to/body.md
```

Then bind it to the session (`get_status`, then `bind_pr`) so CI and review events reach it.

Write links to issues and pull requests in full (the URL under `https://github.com/robotelos/robotelos/`,
or `robotelos/robotelos#<number>`), never as a bare `#<number>`.

### Title

Imperative, under 70 characters, no trailing period. Lead with the user-visible change.

### Description

Open with a plain-language section, before any identifiers or file paths:

- **What changes:** what someone can now do, or what stops happening.
- **Why:** what was missing or broken.
- **How:** the idea, not the implementation.

Then, under their own headings: the mechanism, the failure modes, the verification with the exact
commands and their results, and the risks and rollback. Say what you did not verify.

## Required checks

CI on the pull request runs: `test` (formatting, vet, race tests), `golangci-lint`, `govulncheck`,
`integration (PostgreSQL via Testcontainers)`, `protobuf generation`, `reuse lint`,
`source headers`, and `dependency licenses`. Report each one; do not describe a check as passing
until it has.

## Review comments

- Reply to every comment, even with "fixed in `<sha>`".
- Push fixes as new commits while review is active; do not amend mid-review.
- If you disagree, give one sentence of reasoning and let the reviewer decide.
- Check `main` before saying something is absent.

## Anti-patterns

- A description that says "see commits".
- Reporting a green pipeline you did not look at.
- Mixing a refactor and a behaviour change without saying so.
- A bare `#12` in a reply or description.
