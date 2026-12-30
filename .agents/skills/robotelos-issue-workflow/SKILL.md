---
name: robotelos-issue-workflow
description: "Plan, implement, verify and resume issue work in the Robotelos repository using its canonical GitHub plan and deterministic CLI."
---

# Robotelos issue workflow

Use the development-only `robotelos-arc` CLI for architecture and issue work. When it is not on `PATH`, run `go run ./cmd/robotelos-arc` in a checkout of the repository instead. First read the applicable `AGENTS.md` and the live issue. For issue work, read the managed plan with `robotelos-arc plan show`, inspect `robotelos-arc plan next`, and validate it with `robotelos-arc plan validate`. The managed issue comment is the source of truth for task state, evidence and acceptance checks; do not create a committed per-issue plan file.

## Authoring and traceability

- Discover existing architecture entities and links with `robotelos-arc lint`, the generated Hugo views, and the typed trace output. Do not invent IDs or promote a draft to accepted.
- Preview a GOAL, FR, QR, CON or SOL with `robotelos-arc spec draft --type <kind> --title <title> --json`; write only after reviewing the exact validated result and passing `--write` explicitly.
- Preview a GitHub issue with `robotelos-arc issue draft --type <epic|feature|story|task|bug|spike|e2e-scenario> --title <title> --section <name>=<text> --json`; `issue draft --help` lists the required sections of each type. Use explicit `issue create --dry-run` with stable `--request-id` and repository scope before an authorized create. Preserve requirement and acceptance links in typed trace data.
- Issue and page templates come with the CLI, and a file in the repository wins: `robotelos-arc templates list`, `templates show <name>`, `templates export <name>`. In a repository without a specification, issues need no trace references, and `robotelos-arc spec init --name <system> --write` sets one up.
- For a bounded trace query, use `robotelos-arc issue trace --snapshot <path> --issue <number>` or `--spec-id <ID>`. Treat incomplete or stale snapshots as partial evidence and refresh them when online access is available.
- Keep product requirements in durable specifications, delivery work in GitHub Issues, and verification evidence tied to real test or CI results. Do not mirror the same editable backlog in a repository checklist.

Before editing, identify one vertical slice and its acceptance checks. Reproduce correctness findings with deterministic tests, run the checks required by the issue and repository, and ask an independent reviewer to inspect concurrency, correctness, security and resource use. Do not claim checks that were not run.

Start a plan for an issue that has none with `robotelos-arc plan init --repo <owner/name> --issue <number> --input draft.json --dry-run`, review the comment, then run it without `--dry-run`. Keep the draft outside the repository. It has this form:

```json
{
  "objective": "What is true when the issue is done.",
  "acceptanceCriteria": [
    {"id": "AC-001", "text": "The criterion.", "issueText": "Exact text that occurs once in the issue body.", "state": "not_verified", "taskIds": ["T-001"], "checks": ["name-of-check"]}
  ],
  "tasks": [
    {"id": "T-001", "title": "First step", "state": "pending", "acceptanceIds": ["AC-001"]}
  ],
  "checkpoint": {"commitRemotelyAccessible": false}
}
```

`taskIds` and `acceptanceIds` must agree in both directions. A task can name earlier tasks in `dependsOn`; it can start once they are in progress and be done once they are done. Finish the issue text first: a later change of its scope makes the plan stale. Several criteria may map to the same sentence. Name the `checks` in the draft; for a criterion without checks, add them later with `plan apply` and `{"operationId":"checks-ac-001","kind":"acceptance.checks","targetId":"AC-001","checks":["name-of-check"]}`.

The plan is the implementation plan, so no plan file goes into the repository. Before a task starts, give it a description with `robotelos-arc plan task describe --repo <owner/name> --issue <number> --task T-001 --file <draft.md>`: the approach, the files and interfaces it changes, and the tests that show it works. Update the description when implementation shows otherwise. `plan task add` takes `--description-file`. An epic keeps a coarse plan whose tasks are its sub-issues; each sub-issue holds its own detailed plan. A decision that must outlast the issue goes into an ADR. One plan comment holds at most 63 KiB.

Report progress with `robotelos-arc plan task start|done|block|add|describe --repo <owner/name> --issue <number>`. It reads the current plan and writes one checked change. It works the same for a sub-issue with its own plan. Run `robotelos-arc plan publish` once to show the plan with check marks at the top of the issue; later `plan task` changes refresh it. After other plan changes, run `plan publish` again. Never tick a box or edit the status block by hand. Make an existing issue a sub-issue with `robotelos-arc issue link`.

Persist all other online plan changes with `robotelos-arc plan apply` using the expected revision and digest from `plan show`. For schema v5 and later, also include the current `receiptEpoch` shown by `plan show` or `plan next`; preserve the original epoch for retries. Treat a stale revision or expired epoch as a conflict and reread the plan. Receipt rotation is an explicit online-only `operations.rotate` mutation with a bounded `keepReceipts` value. Offline work must be explicitly snapshotted and queued; queued receipt epochs are immutable and it remains unpublished until `plan reconcile --apply` succeeds and reads back the canonical state.

Use `robotelos-arc plan next --repo <owner/name> --issue <number> --require-ready --json` to verify readiness. Record passing evidence for each declared check against the current code checkpoint before setting its acceptance criterion to passed.

Record branch, commit and PR checkpoints separately from plan persistence. A pushed commit is remotely accessible code; it does not prove that the issue plan or acceptance evidence was persisted. Do not close issues, merge PRs, publish releases or change migration cutover state without explicit authorization.
