# Workflow: Implement

Turn one directly implementable functional requirement, or one bounded use-case
slice, into a reviewed product change. The functional requirement remains the
source of intent; the implementation PR records the plan and evidence.

## The loop

1. **Select.** The human names one FR, or one use-case slice. Read that page,
   its parent/related pages, applicable constraints and quality requirements,
   and every open Issue linked to the selected scope.
2. **Check readiness.** List selected criteria, open Issues, and applicable
   quality requirements and constraints. Mark each blocking or non-blocking for
   this slice. A blocking question goes to [[ACT-003-resolve|Resolve]]; do not
   implement around it. A maturity value (`draft`, `review`, `accepted`) is not
   a gate. The human's explicit approval of the concrete plan is the gate.
3. **Plan.** Present a short summary first. For every selected criterion, name
   the intended files, implementation approach and check. State exclusions and
   non-blocking open points. Wait for the human's approval before changing any
   deliverable.
4. **Build.** Work on `implement/<id>-<slug>`. Every commit carries
   `Implements: FR-NNN` (for a use-case slice, include the slice name). Ask for
   renewed approval if the outcome changes: selected criteria, behaviour,
   dependencies, or removed behaviour. A different file list alone does not
   change the outcome; list the actual files in the PR. When the build changes
   a wiki page, update the diagrams that show it (`shows:`) in the same commit,
   as in `capture.md` step 5.
5. **Check.** Walk each selected criterion and record `pass`, `fail`, or
   `not verified`, with specific evidence (test, command, or code review).
   A code review names the place in the code that meets this criterion. An
   impression of the whole feature is not evidence. Passing a test suite
   alone does not prove each criterion. Check prose,
   templates, workflows and other deliverables as deliberately as code.
6. **Record delivery.** Directly implementable pages may carry `delivery` and
   `delivery-checked`: those whose `level:` is in their stereotype's
   `implementable-levels` (Agile `story`, use-case `sea`/`fish`, EARS and prose
   `requirement`; the lint enforces it). Omit both fields on other levels, such
   as epics and features, and derive their progress from children. The values
   allowed are the stereotype's `delivery-states`. An Agile story is
   `implemented` when all acceptance criteria pass, or when none fails and the
   human explicitly accepts the `not verified` ones, for example criteria that
   are hard to measure. Name those criteria in the PR. A single `fail` rules
   out `implemented`, and there is no `partial` story state. A use case is built in slices: set `partial` while any slice of
   the **whole use case** is still unbuilt, even when the selected slice is
   complete, and `implemented` only once every slice is (FR-031). Name the
   slice in commit trailers. Agile features and stories that refine a use case
   are part of its behaviour: the use case is `implemented` only when every
   refining story (also those under a refining feature) is `implemented`, so a
   run on the use case checks and records those stories too. The reverse does
   not hold: all stories done does not make the use case done. Use `outdated` when requirement content
   changed since its last checked baseline. Use `removed` only after its
   implementation has actually been removed. The timestamp is ISO 8601 with
   timezone. Git identifies the baseline as the latest committed change to a
   delivery field whose resulting state is `implemented` or `partial`; an
   `outdated` transition does not replace that baseline. A human-confirmed
   recheck that keeps the same active state updates the timestamp and creates a
   new baseline commit.
7. **Prepare one PR.** Commit subjects start with
   `Implement: FR-NNN <title>`. The PR title names the requirement. Its description contains the approved plan and a
   criterion-by-criterion table with result and evidence, including anything
   not verified. Keep the human's review and merge as the final gate; this repo
   does not have branch protection enforcing that gate.
8. **Recheck before merge.** Update the branch from `main`, run
   `go run ./cmd/robotelos-arc delivery drift FR-NNN` for every selected requirement,
   and recheck affected criteria if a requirement page changed on `main`.
   Resolve drift before asking for merge.

## Verify run

A lighter run for Agile stories that are already built (FR-039). It checks
criteria and records delivery, with no plan, no build branch and no change to
any deliverable. If something must be built or fixed, run the normal loop.
Use-case slices always go through the normal loop, where `partial` is defined.

1. **Select.** The human names the stories, one or several. Never select
   them yourself. A story qualifies when it has acceptance criteria and no
   delivery record, or `delivery: outdated` while its code has not changed.
   Report a selected feature without stories and write no stories for it.
   They come through [[ACT-001-capture|Capture]] or [[ACT-003-resolve|Resolve]]
   first.
2. **Check readiness.** As step 2 above: list open Issues, constraints and
   quality requirements that apply. A blocking question goes to
   [[ACT-003-resolve|Resolve]], and that story gets no delivery in this run.
3. **Check.** As step 5 above: every criterion `pass`, `fail` or
   `not verified`, with evidence. Note the commit you checked against. Show
   the result table per story.
4. **Ask.** For a `fail`, ask the human whether the code or the criterion is
   wrong. Only an unanswered question becomes an Issue. For `not verified`
   without a `fail`, ask whether the human accepts the story anyway. A story
   that fails, or that the human does not accept, keeps its delivery fields
   as they are: absent after a first check, `outdated` with its timestamp and
   previous baseline after a recheck. Never delete them.
5. **Confirm.** The human confirms the result tables in the conversation.
   This confirmation is the gate, instead of a PR review.
6. **Commit.** Fetch `main` and fast-forward your local `main` to it. If a
   selected page or the checked code changed since the check, recheck the
   affected criteria on that state and ask for a new confirmation. Then set `delivery: implemented` and `delivery-checked` on
   each story that passed or was accepted, and commit directly to `main`. The
   commit message names the commit of the last confirmed check, each selected story
   with its outcome, and the result tables, including any accepted
   `not verified` criteria. This commit is the new baseline, also for a
   recheck of an `outdated` story. Its subject is
   `Implement: verify run (<IDs>)`. If no selected story receives
   `delivery: implemented` in this run, create no commit.

## Delivery fields and drift

- `delivery` is absent until a requirement has been checked by this loop.
- `delivery-checked` stores when the last successful human-confirmed check
  happened. Git history identifies the latest committed baseline that records
  `implemented` or `partial`; do not store a second commit hash on the
  requirement page. Automatically marking a page `outdated` preserves the
  previous active baseline.
- `robotelos-arc delivery drift` compares the current requirement with the baseline version,
  ignoring those two metadata lines. It reports requirement-content drift with
  the command that shows the diff; `--write` also sets `delivery: outdated`.
- A typo-only change still requires human review. Do not restore the previous
  delivery state or refresh the baseline until the human explicitly confirms
  that the change has no functional meaning.
- A repeated, successful check that reconfirms `implemented` or `partial` must
  update `delivery-checked`, so Git records a new baseline. For a story whose
  code has not changed, that check is a verify run.

## Stop conditions

- Do not edit deliverables before the plan is approved.
- Do not implement around a blocking Issue.
- Do not claim a criterion passed without evidence; report `not verified`.
- Do not let the agent merge its own PR.
- In a verify run, do not commit before the human has confirmed the result
  table, and do not change a deliverable.
