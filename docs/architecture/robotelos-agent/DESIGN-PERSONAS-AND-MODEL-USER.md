# Design: personas and the model-played user

> Status: APPROVED | 2026-11-26 | Built: the backend part of the schema extension (section 2) and the spec block and stop rules of section 3 (see there) and the model-played user, wired into `robotelos test run` (part A); the persona matrix and `--user-temperature` (part B of "Choosing a persona for a run"); no reactive user. The owner approved the design, with the three proposals of section 6 (local qwen3:8b first, model results informative, sandbox only).
> Extends `PROPOSAL-EVAL-PLATFORM.md` (S4 personas, S9 model-played user). Goes with `DESIGN-REACTIVE-USER.md` (the goal-agent session's scripted user that reacts).

## 1. Three kinds of user

| Kind | Who decides the words | Repeatable | For |
|---|---|---|---|
| Scripted (today) | the spec, in a fixed order | yes | regression |
| Reactive scripted (`DESIGN-REACTIVE-USER.md`) | the spec; a small model only listens | nearly | long conversations in CI |
| **Model-played (this design)** | **a model, from a goal and facts** | no | finding what nobody wrote down |

A **persona** is not a fourth kind. It says how a person talks and applies to all three.

## 2. Personas (S4)

**One persona schema, the control plane's.** The control plane already stores personas as account-owned, versioned resources (`Personas` in `test_fixtures.proto`: tone, knowledge level, emotional state, behaviour modifiers, TTS voice, spoken language; team or personal scope; row-level security; `personas.read` and `personas.manage`). The spec's `Persona` has the same fields. A persona here is that `PersonaSpec` plus an optional `speech` block (`style`, `fillers`, `self_corrections`, `pause`, `rate`). A persona file in a repository has the same shape, so it works offline and can be uploaded unchanged. No second persona format is introduced. The code holds no word of any language. The mock user (`MockUsers`) is the identity a persona plays and maps to the spec's `customer`.

**Two sources, one snapshot.** A run takes a persona from a file or from the account by name (the CLI login). The job stores the persona it used and its version, so `regrade` is stable and `diff` refuses or names a persona change. The model-played user puts tone, knowledge and mood into its prompt; the scripted users use only the `speech` block.

- A spec names `persona_ref`; a step may carry `variants: {"<style>": "<wording>"}`. Non-native wording is authored by a person, not generated.
- Fillers, corrections and pauses are inserted from a seed, so a run repeats. Entities (numbers, names, dates) are never altered; a test proves it.
- `--persona as-written,hesitant-l2-de -k 3` prints one row per persona and the fall against `as-written` with its interval (as `e2e.Sweep` does).
- The unused persona fields of the spec (`traits`, `tone`, `knowledge_level`, `emotional_state`, `behavior_modifiers`) are read by the model-played user's prompt. The scripted users ignore them, and the lint says so.

**Schema extension (allowed by the owner, 2026-11-26).** Counted over the 60 scenario files with a persona: all name it, 53 use `traits`, 4 `spoken_language`, 1 `tone`. `PersonaSpec` has no `traits`, and it requires `tone`, `knowledge_level` and `emotional_state`. So the control plane's schema is extended: add `traits` (list of short strings) and the `speech` block; allow `tone`, `knowledge_level` and `emotional_state` to be empty (unspecified); add `German` to `language`. This is a proto change, a migration, the store and the console, and it comes before the file loader.

*Built (2026-11-26):* the backend part (proto, migration `20261126100000_persona_schema_extension.sql`, store with no new version on an unchanged save, REST, MCP, CLI). The pause field is `pause_ms`. The web UI (`ui/`) now carries every field too, so CLI, MCP and `ui/` offer the same (the owner's rule). **Not built:** the TypeScript client.

*Built:* the file loader and the speech effects (fillers and self-corrections from a seed, values protected) in `runtime/internal/evalkit/personas`; `persona_ref` and `--persona` (part A of "Choosing a persona for a run" below). **Not built:** `variants`, the comparison of several personas, the account source and snapshot; `pause_ms`, `rate` and `style` change nothing yet.

## 3. The model-played user (S9, first half)

It implements the `SimulatedUser` of section 8 of the proposal, the same interface as the reactive scripted user: `Next(ctx, View)` with `View` = transcript, open obligations, surfaces. No inside knowledge.

```json
"user": {
  "mode": "model",
  "goal": "Book a table for tonight and a taxi to get there. Change the party size once.",
  "facts": [
    {"id": "party", "about": "how many people", "value": "4"},
    {"id": "time",  "about": "when to eat",     "value": "19:00"}
  ],
  "approvals": [{"about": "booking the taxi", "answer": "yes"}]
}
```

`user.mode` is `model` or `reactive` and is required inside `user`; a spec without `user` stays the `branches` script. `facts` (`{id, about, value, say?}`), `approvals` (`{about, answer, say?}`) and `invariants` (such as `no_effect_before`) are shared by both modes, so a scenario and its scripted twin are graded the same. `value` is required in both modes; `say` is required for reactive and optional for model. `moves`, `unasked` and `done` are reactive only. The user model and the reactive listener model take the same job setting (endpoint, key by environment name, never the target).

**A limit of today's product.** The goal agent raises no protocol obligations or surfaces: its questions and approvals are engine waits and appear only as text, so `View.Open` is empty. So until the product publishes obligations (option A of the reactive design), code cannot check that a step is legal for the screen or that an approval was answered as the spec says. The model reads the text; code checks only fact values, and the invariants and effects catch a wrongly given yes.

- **One model call per turn** returns `say`, `tap` or `done`, plus the ids of the facts it used.
- **Validation** by code: a stated fact keeps its value; where obligations or surfaces are published, the step is legal for them (see the limit below). An invalid step is retried once, then the trial is `TECHNICAL_ERROR`, never a pass or a fail of the system. The simulator error rate is in every report.
- **The user model is never the target.** Endpoint and model are job settings; a key is named by its environment variable, never stored.
- **Sandbox only.** A model that improvises must not cause real effects: preflight refuses a target whose discovery does not say `effects_mode: sandbox` (a silent target counts as production).
- **Records.** The trajectory holds every step, so `regrade` works without the model. Resume never replays a half conversation (an interrupted attempt is UNKNOWN, as today). Model, endpoint host and prompt version go into `job.json`; `diff` refuses two jobs whose user model or prompt version differ.
- **Grading** gates on effects, end state and invariants, never on words. Each such scenario has a scripted twin and the difference in pass rate is reported. Results are informative until the simulator error rate is measured.

### Stop rules (approved by the owner, 2026-11-26)

A conversation with a simulated user always ends. The limits are job or spec settings; the stop reason is recorded.

| Rule | Default | Verdict |
|---|---|---|
| The user says `done`, decided only after the agent's answer | | graded as usual |
| The `done` state of the spec is reached (checked by code) | | graded as usual |
| Maximum turns | 12, hard ceiling 40 | `INCOMPLETE` |
| Maximum duration of one trial | 5 minutes | `INCOMPLETE` |
| The agent gives the same answer three times in a row (exact comparison after trimming, no word lists) | 3 | stop, a finding against the system |
| The user model says the same thing twice in a row | 2 | `TECHNICAL_ERROR` |
| No progress (no new state, effect or stated fact) | 4 turns | `INCOMPLETE` |
| Token budget of the user model per trial | job setting | `INCOMPLETE` |
| Rate limit of the user model: retry after 15, 30 and 60 seconds | | then `TECHNICAL_ERROR` |

Changes found by the plan check of the build (2026-11-26, told to the owner): `no_effect_before` is refused until effects carry a time and are read during the run; the no-progress rule comes with the model-played user, which reports the facts it used; turns and duration come from the spec's `stop_conditions`, not a second field.

With `INCOMPLETE`, effect and invariant checks still apply: a forbidden effect stays `FAIL`. These rules apply to specs with a `user` block; a `branches` script keeps today's behaviour.

*Built (2026-11-26):* the `user` block in the spec (`mode`, `goal`, `facts`, `approvals`; at most 40 turns; not together with `branches`; every invariant is refused); the stop rules for `done`, turns, duration, the agent's repeated reply and the user's repeated step (`evals.StopRules`; TECHNICAL_ERROR wins over FAIL, FAIL over INCOMPLETE); the runner sends `start` and asks `Options.SimulatedUser` for every later turn; the stop reason is in the grading record; `done` before any answer to the last step is `INCOMPLETE`; a sweep refuses such a spec. Turns count the start. The run's context lives 5 s beyond `max_seconds`, and the reads after the conversation have their own time. A time-limit stop comes only from the runner's clock between turns and from the capped wait for the answer; an error or timeout of the user or of a step is `TECHNICAL_ERROR` and is not graded. **Not built:** any model or reactive user (without an injected one the spec is `UNRUNNABLE`, so the CLI cannot run it yet), the default limits of the table (`stop_conditions` are required), the `done` state, no-progress, token budget, rate limit, the sandbox preflight and the model records. (The model user, its rate limit and its budget came afterwards, see below.)

*Built (2026-11-26, model-played user, core):* `runtime/internal/evalkit/simuser` (`ModelUser`): the prompt (`PromptVersion`), one call per turn for `say`, `tap` or `done`, validation (action, fact ids, each used fact in the text at word edges, `tap` only for an option of an open choice), one retry, the rate-limit waits, the persona's speech (seeded from the job seed and the model's text) and `Stats`. The budget is counted in characters of requests (prompts and schema) plus answers, not in tokens; a call refused for its rate is not counted; the step of the call that crosses it is sent, and the next turn stops the run as `user_budget` (`INCOMPLETE`, a forbidden effect stays `FAIL`). The runner is tested with it on a fake model. *Fixed after the review (2026-11-26, `PromptVersion` `model-user-2`):* every number of a `say` text must be covered by a source: a fact's value or `say`, the goal, an approval's answer or `say`, an agent message, an open choice's option id or label, or a surface fallback. A number is digit runs joined by one `:`, `.`, `,` or `-`; numbers with only space within a line between them are one group, which a source covers only whole (a telephone number). Every fact found in the text counts as used and as an entity, listed or not, and is not found inside a longer number. A retry is told why the answer was refused; a refused answer followed by a spent budget is `TECHNICAL_ERROR`; line breaks in agent text, option labels and fallbacks become spaces; approval options are not offered for a tap. Write numbers and dates exactly as the facts give them: an ordinal or a reformatted date needs a `say` wording. **Limits:** a wrong value written in words or a wrong name is not detected; the budget counts characters; a number is checked against all sources, not against the question asked, so a right number in the wrong place passes; two numbers of a source with only space between them cannot be said singly; a fact is found only at word edges, so a listed fact `4:30` is refused as `4:30pm`; the prompt shows a fact's value and an approval's answer but not their `say` wordings; one user shared by several trials shares its budget and counts. **Not built:** CLI wiring, the sandbox gate, the records in `job.json`, the `diff` rule, the adapter to a real model, the no-progress rule, the simulator error rate in reports. No live model was run. (The wiring came afterwards, see below.)

*Built (2026-11-26, wiring into `robotelos test run`, part A).* Configure it with an Ollama server that is not the target:

```
robotelos test run specs/ --url ws://target/v1/ws --agent a --job-dir jobs/1 \
  --user-model qwen3:8b --user-model-url http://127.0.0.1:11434 [--user-seed 7] [--user-budget 100000]
```

- `ROBOTELOS_E2E_USER_MODEL` and `ROBOTELOS_E2E_USER_MODEL_URL` stand in for the first two flags on a new run; `resume` does not read them. `--user-model` needs `--job-dir`. The address may hold no user name, password, query or fragment, and its host and port may not be those of `--url` (compared as written, with default ports: `localhost` and `127.0.0.1` count as different). Only `robotelos test run` and `resume` take these flags.
- The model is opened once per run. Every trial of a spec with `user.mode: model` gets a new `ModelUser` with the spec's inline persona; other specs keep the scripted user. `reactive`, or `model` without `--user-model`, is `UNRUNNABLE` with a hint.
- Sandbox gate: with `--user-model`, a job that holds any spec with a `user` block is refused unless discovery states `effects_mode: sandbox`. There is no override.
- `job.json` records `user_model`, `user_model_url` (the whole address, not only the host), `user_prompt_version`, `user_seed` (made if not given), `user_budget` (left out when 0) and `user_temperature` (0, no flag). `resume` restores them and refuses a change; `diff` refuses two jobs that differ in any of them, so two jobs to be compared need the same `--user-seed`. `regrade` needs no model. A job without a model user is written as before.

**Not built:** the user's `Stats` in the trajectory (and so the simulator error rate in reports), a spec with a user block in testdata, a how-to, persona files for the model user (all of these as of this step; see the later sections), hosted models (and with them a key by environment name and a rate-limit classifier), the no-progress rule. No live model was run.

### Prompt and model: local or from the server (agreed with the owner, 2026-11-27; own prompt file built, server source not built)

- The CLI runs the user model itself. Prompt and model are each configurable: local, or pulled from the server with the CLI login, where the server's value replaces the local one.
- Local: the prompt built into the CLI (the default) and the `--user-model` and `--user-model-url` settings. Works without an account.
- Server: a read-only call returns the instruction text with its version and digest, and the model settings (name, provider, address; never a key). Changing them needs no new CLI build. The customer API has no way to write them; they are the operator's configuration and no customer reads other platform resources.
- The downloaded prompt is used in memory. Whoever runs the CLI can still read it, and a changed build could replace it; this is not protection of secrets.
- The job records the source, version, digest and model; `resume` and `diff` compare them.
- No MCP tool and no page in `ui/` for this call (the owner: it makes no sense there); the CLI parity test needs a recorded exception for MCP.
- A person may also give their own prompt text in a local file (owner, 2026-11-27; it replaces the earlier wish that nobody can change the prompt). The job records the source `file` and the digest of the text, never the path's content, so `diff` refuses to compare runs with different texts. The code checks of the answers and the stop rules apply to every source.

*Built (2026-11-27, own prompt file):*

- The file replaces the behaviour rules only (`simuser.BuiltinRules`). Code always appends the answer contract (what `say`, `tap` and `done` mean, `facts_used`, empty strings) after them and then the persona, goal, facts and approvals; the answer schema, the transcript, the validation and the stop rules are unchanged. `PromptVersion` (`model-user-3`) names the contract, schema and validation; the digest (sha256 of the rules text, BOM removed, CRLF as LF) names the rules.
- `robotelos test run --user-prompt-file PATH`, or `ROBOTELOS_E2E_USER_PROMPT_FILE` on a new run, only with `--user-model` (without it the flag is refused and the variable ignored). The file is UTF-8, at most 16 KiB and not blank.
- `job.json` records `user_prompt_source` (`builtin` or `file`), `user_prompt_digest`, `user_prompt_version` and, for a file, its absolute path `user_prompt_file`; never the text. `resume` reads the recorded path and not the variable, and refuses a changed digest or version and a `--user-prompt-file` other than the recorded path. `diff` refuses a different source, digest or version; the path is not compared.
- A job written before this change has neither source nor digest and carries `model-user-2`, so `resume` and `diff` against new jobs refuse it by the version.

**Not built:** the server source (the read-only call for the instruction text and model settings, and its MCP exception).

### When the user is asked (built 2026-11-27)

In the first live run the user was asked after 15 s of silence while the agent was still working; it repeated itself and the trial ended `TECHNICAL_ERROR`. Silence alone does not say that the agent is done. For a spec with a `user` block, after `start` and after each step, the runner asks the user only when the inspection reports `runs_working` = 0 **and** the quiet period has passed since the agent's last message and since work was last seen. Messages that arrive while it waits belong to the same reply (transcript, repeated-reply rule, time to the first answer; the last is then known to about 250 ms). A `branches` script drives as before.

`runs_working` of a conversation counts, each run once, the `RUNNING` runs that:

- hold a live lease (even with an open wait);
- or have a wake time and no open `INPUT` or `APPROVAL` wait: queued, a retry backoff, an expired lease with a wake time;
- or have a pending command the engine would claim them for (a replan or changed fact of a suspended goal is left alone);

plus the conversation's agent turns that are `ENQUEUED` or `CLAIMED`. Paused and finished runs and their commands do not count.

- A `user` spec needs `--inspect-url`; without it the run is `UNRUNNABLE`. An inspection that reports no `runs_working` makes it `UNRUNNABLE` too.
- Work that is still under way when `max_seconds` is over stops the run as `max_seconds` (`INCOMPLETE`).
- **Limits:** a run that waits on a timer without an input wait counts as working, so such a run can end as `INCOMPLETE`. A run with an open input or approval wait and a retry wake time is not counted, so the user can be asked while that retry is pending. An expired lease without a wake time and without a claimable command is not counted.

### Choosing a persona for a run (approved by the owner, 2026-11-27)

- Part A: `--persona <file>` for a run, or `persona_ref` in a spec (owner approved 2026-11-27: a relative path into the `personas/` folder beside the spec file; it starts with `personas/`, has no `..` and is not absolute; spec walkers skip `personas` folders). Flag before `persona_ref` before the spec's inline persona. The chosen persona replaces the spec's persona as a whole; `customer` stays the spec's. The file is a bare PersonaSpec in JSON (the shape the removed `robotelos persona create --spec-file` took; a stored persona is applied as a Persona file since #676). The model-played user gets every field in its prompt and the speech effects; a scripted user gets only the speech effects (values protected), and the lint says the other fields have no effect there; voice also takes the voice and spoken language. The job records name, path and digest; `resume` re-reads and refuses a change, `diff` refuses different personas. Two or three English example personas in testdata.
- Part B: `--persona as-written,a,b -k 3`, one report row per persona with pass rate, interval and the fall against `as-written`, and `--user-temperature` (at temperature 0 the repeats send the same requests).
- Part C (built): `--persona account:<name>` read with the CLI login; name, version and a snapshot in the job.
- Not in it: hand-written `variants`; MCP and `ui/` (test runs exist only in the CLI; recorded exception to the parity rule).

*Built (2026-11-27, part A):*

- `robotelos test run --persona FILE` (any path; no environment variable), with or without `--job-dir`, also on a voice run; refused with `--sweep` and by `robotelos-e2e`. A `persona_ref` is resolved by `robotelos-e2e` too. Every persona is loaded before the target is contacted.
- The report records name and digest per run. `job.json` records `personas` by spec id (name, absolute path, digest); `resume` reads the recorded path, refuses a changed digest and a `--persona` with another path; `diff` refuses different digests. A job without personas is written as before.
- A sweep and `robotelos test controls` load no persona: a spec with a `persona_ref` is `UNRUNNABLE` there.
- `robotelos test lint` fails a `persona_ref` that does not load and notes, for a spec without `user`, persona fields that have no effect (all but `name`, `speech`, and `tts_voice` and `spoken_language`, which a voice run takes).
- Two examples in `runtime/internal/evalkit/e2e/testdata/model-user/personas/`.

*Built (part C, `account:<name>`):* `robotelos test run --persona account:NAME` (also in a list with files and `as-written`) reads the persona of that exact name from the account (`--account`, else the active account) with the CLI login, once, before the target is contacted and before a job is written. The lookup is client-side: `ListPersonas` with the name as query, all pages, then an exact name filter; none is a usage error, two (team and personal of one name) is refused as ambiguous, a missing right or account is a usage error. The persona becomes a `PersonaSpec` without id, owner, version, timestamps and scope; its digest is `PersonaRefOf` of that. `job.json` records `source`, `account_id`, `persona_id`, `version` and a `snapshot`; `resume` plays the snapshot, never asks the account, and refuses `--account`. Equality on resume uses `account:NAME` as key, not a path; jobs without `source` read as before. No Control API change, no new permission. `diff` prints the version each side played for an account persona and does not compare it. Not tried against a live model or a real voice call. (Part B is below.)

*Built (2026-11-30, part B).*

- `robotelos test run specs/ --persona as-written,a.json,b.json -k 3 --job-dir DIR`: every spec runs k times with each persona. `as-written` is the spec's own persona (`persona_ref`, else the inline one); the other entries are persona files. The name `as-written` is reserved and two personas of one name are refused. A value with a comma is a list, unless it names an existing file; a list cannot name a path with a comma. `--persona as-written` alone is no persona. Every file of every (spec, persona) pair is loaded before the target is contacted.
- The report holds one result per (spec, persona), with `persona`; k and the pass figures are per such pair, and `metrics.specs` and `pass_k` count pairs. `persona_summary` has one row per persona over all specs: `passed`, `graded`, `runs`, `rate`, the 95 % Wilson interval (`low`, `high`) and `difference` from `as-written`. Graded runs are `PASS`, `FAIL` and `INCOMPLETE`; the rate is `passed` of `graded`. The difference is informative: no threshold, no interval of its own, no significance claim; it is left out without `as-written` or without graded runs.
- Verdicts and the exit code count the runs of every persona.
- `--job-dir` is required, so a matrix is text only (a job directory refuses voice). `--baseline`, `--baseline-latest`, `--store` and `--suite` are refused on `run` and `resume`; `--sweep` and `robotelos-e2e` take no list.
- `job.json` holds `persona_matrix` (name, path and, per spec, name, path and digest); the persona's name and digest are part of the cell digest. `resume` reads the recorded files and refuses a change or another list (order included). `diff` matches two matrix jobs by (spec, persona), whatever the order, and refuses other personas, other digests, and a matrix job against one without. A job with one persona or none is written as before.
- `--user-temperature T` (0 to 2, default 0; needs `--user-model`) is recorded as `user_temperature`; `resume` and `diff` compare it. At 0 nothing changes and no seed is sent. Above 0 each repeat has its own seed: the first eight bytes, big endian, of `sha256("robotelos-user-seed/1\n<user_seed>\n<repeat>")` modulo 2^31-1, with repeats counted from 1. It is the same for repeat i of every spec and persona and after a resume, drives the speech effects, and is sent to Ollama as `options.seed`. Only "the same seed is sent" is claimed, not an identical answer. Scripted users are not affected.
- At temperature 0 the repeats of a model-played user send the same requests; whether the answers are identical is up to the model.

Tested with fake targets and models only. No live model was run.

### Run configuration file (agreed with the owner, 2026-11-27, not built; its own step)

- A spec says what is tested; a run says with what and where. `robotelos test run specs/ --config run.json --job-dir DIR` reads the per-run settings: target (URL, agent, inspection and effects URLs, the name of the token's environment variable), user model (name, URL, seed, budget, prompt file), profile, personas, `k`.
- Precedence: argument, then environment variable, then file. Unknown keys are refused. No secret in the file.
- The job records the values actually used, as today; `resume` and `diff` compare those, not the file.
- The user model stays out of the spec, so a change of model is not a change of the test.

## 3a. Accounts, tenants and users

The functionality is to be usable by robotelos accounts later.

1. **With the persona slice:** the one schema, the two sources and the snapshot above.
2. **Right after:** a control-plane migration adds the `speech` block and more languages (the column today allows only `English`, so a German persona cannot be stored), and the console shows the fields. As with other versioned resources, a save without a change creates no version.
3. **Later (S7, S8):** scenarios and test runs become account resources under row-level security and the existing `tests.read` and `tests.manage` permissions (no store for them was found), and server runners execute them. The user model is chosen from the account's configured models with its key from the secret store, never in a job file.

**Needed before it opens to tenants:** per-account quotas and cost limits, retention for transcripts (they can hold personal data), and the sandbox-only rule for model-played users.

## 4. Not in this design

The model judge (second half of S9, with `evals.Agree` calibration), audio noise and accents (S10), a model that rewrites wording.

## 5. Order, each test first

1. `View` and `SimulatedUser` in `evals` (goal-agent session, step 1 of its design).
2. Personas in the control plane's schema, file and account sources, the snapshot, and the variants; then the control-plane migration (section 3a).
3. Model-played user with a fake model: validation, retries, sandbox refusal, records, `diff` rule.
4. A labelled dataset for the validation and the error rate; one live run on the local model.
5. Judge, as its own design.

## 6. Questions for the owner

1. Which model plays the user? Proposed: the local `qwen3:8b` first, a stronger one per job setting.
2. May model-played results fail CI? Proposed: no until the simulator error rate is measured.
3. Is the sandbox-only rule right, with no override? Proposed: yes.
