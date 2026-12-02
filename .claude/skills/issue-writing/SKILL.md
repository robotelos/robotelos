---
name: issue-writing
description: "Write a GitHub issue for robotelos the way a product owner would: the value first, one thin slice, acceptance criteria someone else can run, dependencies and size stated. Use when filing or rewriting an issue, or when an issue is too big, too vague, or prescribes a solution."
---

# Writing issues (robotelos)

The issue forms in `.github/ISSUE_TEMPLATE/` (bug_report.yml, feature_request.yml) follow this shape; blank issues are off, questions go to Discussions and security reports to the private advisory form (see SECURITY.md). Pull requests use `.github/PULL_REQUEST_TEMPLATE.md`. This skill sets the shape and the checks before an issue is filed.

## Before writing

1. **Is it already filed?** `gh issue list --repo robotelos/robotelos --state all --search "<words>"`.
   Link instead of duplicating.
2. **Check every fact you will state.** Read the code on `main` and the state of linked issues and
   pull requests directly. An issue with a false premise sends the builder the wrong way. Say what
   you did not check.
3. **One outcome per issue.** If the title needs "and", or the text runs past a page, it is two
   issues. Cut by outcome, not by layer.

## Shape

**Title:** `<area>: <what is true afterwards>`, for example `runtime: admitted executions survive a
worker restart`. State the result, not the task.

**Body, in this order:**

- `## In plain words`: what changes (what someone can now do, or what stops), why (what goes wrong
  today), and the idea, without identifiers. About 200 words.
- `## Detail`: for the builder. Packages and paths, what exists and what is missing, decisions
  already taken, and what is **out of scope**.
- `## Acceptance`: Given / When / Then, each runnable by someone who did not write it. At least one
  negative case, marked *(negative)*.
- Last lines: related issues and their current state (open or closed). Blockers are facts with
  today's state.

## Product checks

- **Value.** Who benefits, and how would we notice it works?
- **Outcome over solution.** Prescribe a mechanism only when it is a constraint.
- **Ready.** Someone could start without asking anything. Open questions are written as questions,
  with who can answer them.
- **Honest size.** If you cannot call it small or medium, split it first.
- **Risk.** Security, data loss, migrations, rollback. One line each where it applies.
- **Invariants.** Check the issue against `docs/PRD.md` section 3 (for example, idempotency and the
  `UNKNOWN` outcome for external effects, and tenant ownership of every row).

## Labels

Copy labels from a related issue. Do not invent them.

## Filing

Filing writes under the user's name. Create the issue only when they asked for it or allowed it;
otherwise return the draft.

```bash
gh issue create --repo robotelos/robotelos --title "…" --body-file issue.md
```

Report the URL.

## Anti-patterns

- A premise stated without reading the code.
- Acceptance that says "works" or "is correct".
- A solution disguised as a requirement.
- A second outcome hidden in the detail.
