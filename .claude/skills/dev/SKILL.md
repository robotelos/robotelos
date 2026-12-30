---
name: dev
description: "The development flow for one GitHub issue in robotelos, in the order that catches problems early: check the issue's claims and dependencies, branch, read, plan with a plan check, build, verify with make check, review before calling it done, report. Invoke with /dev <issue-number> when starting work on an issue."
disable-model-invocation: true
---

# Dev flow (robotelos)

One flow for one issue. Each step already has an owner (a skill, `AGENTS.md`, a make target);
this skill sets the order and where a second opinion goes.

**Pick the weight first.**

- **Light** (docs, a typo, a one-file fix with a test): steps 2, 5 and 6 only.
- **Full** (database schema or migration, RLS, authentication, the execution engine, a
  protocol change, or more than about five files): every step.

## Order

1. **Check the issue before building.** Read it and every issue it links. Check each factual
   claim against the code ("X already happens"). Read state directly with
   `gh issue view <n> --repo robotelos/robotelos`, not a search. If the issue is blocked by an open
   one, or its text does not match the code, stop and report.
2. **Branch.** Start from an up-to-date `main` on `<type>/<issue>-<slug>`. Check `git status`
   first and preserve changes you did not make.
3. **Read.** The nearest `AGENTS.md` and the governing document of each file you will change
   (see `architecture-context`). Run independent reads in parallel.
4. **Read the canonical plan.** For a GitHub issue, use its versioned managed plan comment as the
   authority for tasks, dependencies, progress, acceptance status, evidence, blockers and
   checkpoints. Use `robotelos-arc plan show/next/validate/init` when available. `plan next` is a
   read-only recovery command for any issue reader; plan mutations still require the managed
   comment's authorized owner. Persist online state
   changes through the authenticated CLI and verify the read-back. Keep explicit offline changes
   in an untracked cache and reconcile them deliberately. Never commit an issue-specific plan or
   progress checklist by default. For work without an issue, keep a few planning notes in the
   task context. For Full weight, show the plan to the person and wait for approval before the first
   change.

   **An issue without a plan** gets one in this order (see `robotelos-issue-workflow`):
   1. Draft it outside the repository, each task with a description: approach, files and
      interfaces, tests.
   2. Have a second agent check the draft (with `agent-stack`: the advisor in mode "Plan check")
      and improve it until the verdict is OK.
   3. Show the person the draft (`robotelos-arc plan init ... --dry-run`) and wait for their OK.
      An agent's verdict does not replace it.
   4. Only then run `plan init` without `--dry-run`, then `plan publish`.

   When the plan changes materially while building, check it again, ask again and record it with
   `plan task describe` or `plan task add`.
5. **Build.** Test first when behaviour changes: write the test, watch it fail, then implement
   (see the project's test-driven rule in memory). Add focused tests for idempotency, retries,
   fencing, cancellation, failure mapping and resource cleanup where they apply.
6. **Verify.** Run `make check` from the repository root. For PostgreSQL or RLS changes also run
   `make test-integration`. For a claimed speed-up, run the benchmark pair described in
   `docs/architecture/benchmarks.md` and cite the `benchstat` result. A green build is not
   evidence that a runtime path works; exercise it when you can.
7. **Review before you say done.** Read the diff against `git merge-base origin/main HEAD`. Fix
   Critical and Major findings; list Minor ones in the report.
8. **Report.** Say what changed and why first, then the detail. Say what you did not verify.
   Follow `github-pr-workflow` to open the pull request.
