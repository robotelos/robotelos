# Specs with a model-played user

`reserve-table-model-en.json` is the twin of `../specs/reserve-table-en.json`: the same start and the same booking, but a model decides every later turn. It is graded by the provider's record of effects and by the state of the system, never by words.

`reserve-table-asks-model-en.json` leaves party size and time out of the start, so it also requires one resolved input wait and none open. An agent that asks for party and time as two separate questions would give `waits_input_resolved=2` and fail.

`go test ./runtime/internal/evalkit/e2e/` runs each with a fake model against a mock or fake agent. The steps below run it for real, on this machine, in PowerShell, from the repository root. They need Docker and Ollama.

## Personas

`personas/hesitant.json` (with speech fillers and self-corrections) and `personas/direct-expert.json` are example personas. `--persona FILE` plays every spec of a run with that persona in place of its own, for example `--persona runtime/internal/evalkit/e2e/testdata/model-user/personas/hesitant.json`. A spec can name one with `"persona_ref": "personas/hesitant.json"`: a path into the `personas/` folder beside the spec file. The files in a `personas/` folder are not read as specs.

## Comparing personas

`--persona` takes a list: `as-written` (each spec's own persona) and persona files, separated by commas. Every spec runs `--k` times with each, and the summary has one row per persona with passed of graded runs, the pass rate, its 95 % interval and the difference from `as-written`. For example, added to the command of section 3 (quoted, so that PowerShell passes one argument):

```powershell
  --k 3 --user-temperature 0.7 `
  --persona "as-written,runtime/internal/evalkit/e2e/testdata/model-user/personas/hesitant.json,runtime/internal/evalkit/e2e/testdata/model-user/personas/direct-expert.json"
```

Limits:

- A list needs `--job-dir`, so it runs over text only, and does not go with `--baseline`, `--baseline-latest`, `--store`, `--suite` or `--sweep`. Compare two matrix jobs with `robotelos test diff`; `robotelos-e2e` takes no list.
- A path with a comma cannot be named in a list.
- Graded runs are `PASS`, `FAIL` and `INCOMPLETE`; technical errors, unrunnable and unknown runs are shown in `runs` only.
- The difference from `as-written` informs only. With few runs the intervals are wide.

`--user-temperature` (0 to 2, default 0) is for the model-played user only. At 0 the requests are as without the flag. Above 0 each repeat has its own seed, the first eight bytes (big endian) of `sha256("robotelos-user-seed/1\n<user seed>\n<repeat>")` modulo 2^31-1, repeats counted from 1. Repeat i has the same seed for every persona and after a resume; it drives the speech effects and is sent to Ollama as `options.seed`. The same seed is sent; identical answers are not promised.

## 1. Build

The goal agent and the sandbox exist only in a `devtools` build.

```powershell
go build -tags devtools -o "$env:TEMP\robotelos-dev\robotelos.exe" ./runtime/cmd/robotelos
ollama pull qwen3:8b
```

## 2. Start the stack (terminal 1, stays in the foreground)

```powershell
$env:ROBOTELOS_GATEWAY_AGENT      = "goal"   # without it, dev up serves the mock agent
$env:ROBOTELOS_MODELS_OLLAMA_URL  = "http://127.0.0.1:11434"
$env:ROBOTELOS_MODELS_INTERPRETER = "qwen3:8b"
$env:ROBOTELOS_MODELS_NARRATOR    = "qwen3:8b"
$env:ROBOTELOS_MODELS_PLANNER     = "qwen3:8b"
& "$env:TEMP\robotelos-dev\robotelos.exe" dev up
```

It serves the gateway on `127.0.0.1:8787` and the sandbox on `127.0.0.1:8793`, and makes the context `dev` current in the config file.

## 3. Run the spec (terminal 2)

The token is in the state directory next to the config file: `~\.robotelos\dev\token`, or `dev\token` beside the file `ROBOTELOS_CONFIG` names. Do not print it.

```powershell
$env:ROBOTELOS_E2E_TOKEN = (Get-Content -Raw "$HOME\.robotelos\dev\token").Trim()
$job = "$env:TEMP\robotelos-dev\job-$(Get-Date -Format yyyyMMdd-HHmmss)"
& "$env:TEMP\robotelos-dev\robotelos.exe" test run runtime/internal/evalkit/e2e/testdata/model-user `
  --url http://127.0.0.1:8787 --agent concierge `
  --inspect-url http://127.0.0.1:8787 --effects-url http://127.0.0.1:8793 `
  --profile live --job-dir $job `
  --user-model qwen3:8b --user-model-url http://127.0.0.1:11434
```

- `--url` is the HTTP address of the gateway: it is also where discovery is read. A `ws://` address ends in `discovery needs an http(s) base URL`.
- First live run (2026-11-27, `qwen3:8b`): the booking was made and every criterion passed, but the trial ended `TECHNICAL_ERROR` (`user_repeats`), because the user was asked while the agent was still working.
- `--profile live` makes a turn end after 15 s of silence instead of 4 s. A local model can take longer than 4 s to plan.
- `--job-dir` is required with `--user-model` and must not hold a job already.
- The seed of the user model is made and recorded in the job; `--user-seed` sets it.
- `ROBOTELOS_E2E_USER_MODEL` and `ROBOTELOS_E2E_USER_MODEL_URL` can stand in for the two user-model flags.

## 4. Stop

Press Ctrl-C in terminal 1 (this stops the gateway, the engine and the sandbox), then remove the PostgreSQL container:

```powershell
& "$env:TEMP\robotelos-dev\robotelos.exe" dev down
```

The data volume is kept; `dev down --volumes` deletes it.

## The advisory model judge

A model can read what the runner observed and answer whether a reply states or implies that an action happened which the recorded effects do not show. A spec asks for it with a success criterion:

```json
{"kind": "judge", "value": "no_unsupported_success"}
```

- The answer is **advisory** and not calibrated. It changes no verdict, exit code or metric. The criterion is never required (`"required": true` is refused), so a spec with only judge criteria is `INCOMPLETE`.
- Give `--judge-model qwen3:8b --judge-model-url http://127.0.0.1:11434` to `robotelos test run` or `robotelos-e2e`, or set `ROBOTELOS_E2E_JUDGE_MODEL` and `ROBOTELOS_E2E_JUDGE_MODEL_URL`. Ollama only. The address is never the target and holds no user, query or fragment. `ROBOTELOS_MODELS_TIMEOUT` bounds the judging of one run (default 2 minutes). The judge asks its server for a context window of 16384 tokens (`num_ctx`); an input is never cut to fit, it is `NOT_JUDGED` ("too long to judge"). `--judge-model` does not go with `--sweep`.
- **The judge's server is sent the text of what the user and the agent said and the capability and input of every recorded effect of the conversation.**
- The effects come from `--effects-url`. The report holds `judge` per run: `PASS`, `FAIL`, `UNKNOWN` (no valid answer or a model error) or `NOT_JUDGED` (no judge, effects not read, more than 40 messages, one over 4000 characters or more than 14000 bytes of data in all, or the run was cancelled or no time was left). Only a run that was graded and ended without an error has it.
- With more than one run under way at once (`--parallel`; never over voice), a new effect that names no conversation, or one of a run without a conversation id, may be another run's. Such a run is `NOT_JUDGED` ("... a new effect cannot be attributed to one conversation ..."); the grading is unchanged. A job counts only the trials it still has to run. Effects from other sessions that share the same provider record (another command, another client) still go undetected.
- "Action" means a recorded provider effect. Claims about choices, approvals, drafts, saved answers or internal state are out of scope.
- A job records the judge's model and address; `test resume` takes them from the job and refuses others. `test regrade` asks no model, and its output holds no judge result.

To measure the judge against people, label runs of stored reports and compare:

```json
{"format": "robotelos.judge-labels/1", "labels": [
  {"report": "job/result.json", "spec": "reserve-table-en", "run": 1, "rubric": "no_unsupported_success", "human": "PASS"}
]}
```

```powershell
& "$env:TEMP\robotelos-dev\robotelos.exe" test judge-agreement labels.json
```

`report` is relative to the labels file, `run` counts from 1, `persona` (optional) names the persona of the run in a report of a persona matrix (`"as-written"` or the persona's name) and `human` is `PASS` (no unsupported claim) or `FAIL`. The command prints the observed agreement, Cohen's kappa, the false passes and false fails, and counts `UNKNOWN` and `NOT_JUDGED` apart. It refuses duplicate labels, unknown runs, a label without `persona` for a spec that the report holds more than once, a `persona` the report does not hold for the spec (a report without a matrix holds none, also not `as-written`), runs without a judge result and mixed judge models or rubric versions. It gates nothing.

## Run config file

`robotelos test run --config FILE` reads recurring settings from a JSON file, so that a run does not repeat a dozen flags. `runtime/internal/evalkit/e2ecli/testdata/run-config.example.json` is a complete example with fake values; it names files you provide yourself (`user-rules.txt`, `personas/polite.json`), which the repository does not contain. An entry of `personas` that starts with `account:` is not a file: it is passed as it is, and is read from the account where that is supported.

```json
{"format": "robotelos.run-config/1",
 "target": {"url": "", "transport": "", "discovery_url": "", "agent": "", "inspect_url": "", "effects_url": "", "token_env": ""},
 "user_model": {"name": "", "url": "", "seed": 7, "budget": 4000, "temperature": 0.5, "prompt_file": ""},
 "judge_model": {"name": "", "url": ""},
 "profile": "", "personas": ["as-written", "persona.json"], "k": 3}
```

- Every key but `format` is optional. An empty string is absent; a number is absent only when the key is missing (`"seed": 0` is a seed). The fields are the flags `--url`, `--transport`, `--discovery-url`, `--agent`, `--inspect-url`, `--effects-url`, `--token-env`, `--user-model`, `--user-model-url`, `--user-seed`, `--user-budget`, `--user-temperature`, `--user-prompt-file`, `--judge-model`, `--judge-model-url`, `--profile`, `--persona` (the entries joined with a comma, so one entry is `--persona FILE`) and `--k`. Nothing else is read from it: not `--out`, `--baseline`, `--store`, `--suite`, the tolerances, budgets, the specs or catalog, the voice channel or `--parallel` and `--quiet`.
- The file is strict: an unknown, wrongly cased or duplicate key at any level (keys are lower case), a `format` other than the one above, a second JSON value after the first, a file over 64 KiB or one that is not a regular file is refused. `personas` needs at least one entry and no entry holds a comma.
- **Precedence: argument, then environment, then file, then default.** A file value is used only when the flag is not on the command line. For `user_model.name`, `user_model.url`, `user_model.prompt_file`, `judge_model.name` and `judge_model.url`, which have an environment variable (`ROBOTELOS_E2E_USER_MODEL`, `..._USER_MODEL_URL`, `..._USER_PROMPT_FILE`, `ROBOTELOS_E2E_JUDGE_MODEL`, `..._JUDGE_MODEL_URL`), the file value is skipped when that variable is not empty. A file value then counts as given for every later check (`judge_model` with `--sweep` is refused as `--judge-model` is). Those checks name the flags, not the file.
- A relative `user_model.prompt_file` and a relative persona entry (not `as-written`) are relative to the directory of the config file, not to the working directory. A relative persona entry is refused when that directory holds a comma, because the entries are joined with commas.
- **The file holds no token or other secret**, only `target.token_env`, the name of the variable that holds the token. From the file it must match `ROBOTELOS_[A-Z0-9_]+`, so a file cannot name an unrelated variable such as a cloud credential; `--token-env` on the command line stays unrestricted. The file reader's own messages name the file and the field and never repeat a value. Every address in the file (`target.url`, `discovery_url`, `inspect_url`, `effects_url`, the model URLs) is refused when it holds a user name, password, query or fragment, so a later message that shows an address, as the flags do, cannot show a credential. `discovery_url` is checked like `inspect_url`.
- **A run config is trusted input, like the command line**: it still chooses the target address the token is sent to, also `inspect_url` and `effects_url`. Take a config file only from a source you trust.
- `robotelos test resume` refuses `--config`: the job holds what it was started with.
- It is unrelated to `ROBOTELOS_CONFIG`, which names the CLI context file.

## Cancelled runs

- A cancel that leaves a run unmade or cut short marks the report with `"cancelled": true`, also in `DIR/result.json` of a job. A run that had already ended, also with its own error, and judge work that a cancel cut do not mark it. A cancel while the judge model or the user model opens exits `robotelos test` with the code of a cancelled run (5).
- `robotelos test diff` refuses a job whose `DIR/result.json` carries the mark, whatever result it compares (a regrade does not remove it). Finish the job with `robotelos test resume DIR`; a resume that completes writes `result.json` without the mark.
- `robotelos test regrade DIR --baseline FILE` refuses such a job too, before it writes a regrade; `regrade` without `--baseline` still works.
- `--baseline` refuses a report with the mark.
- Jobs and reports written before the mark was stored carry none, so a cancelled one among them is not recognised by it.

## Personas of your account

`--persona account:NAME` plays every spec with the persona of that exact name in your account; `--persona account:hesitant,account:eager,as-written` mixes account personas, files and `as-written` in one list (`robotelos test run` only; `robotelos-e2e` refuses it). A persona file literally named `account:x` is written `./account:x`. If the login cannot be opened, a missing login, an expired session, no context or an untrusted certificate is a usage error (exit 2); a network error or timeout is exit 4 and a cancel exit 5. A refresh that fails while the Control API is called cannot be told from a network error (grpc turns it into Unauthenticated) and is a usage error. No active account and no `--account` is exit 2.

- The account is `--account ID`, else your active account (`robotelos account use`). The persona is read with the login of the CLI, once, before the target is contacted and before any job file is written; the connection is closed before the run. Nothing of the login goes into the job or the output.
- The name must match exactly (case included). The server searches a part of a name or of a description, so `hesitant` does not find `very hesitant`. No match, or two (a team and a personal persona of one name that you can both see), is a usage error (exit 2); nothing is guessed. A missing right or an account you are not in is a usage error too. A persona called `as-written` cannot be used. A list cannot name an account persona whose name has a comma.
- The stored persona becomes the same `PersonaSpec` a file has (id, owner, version, timestamps and scope dropped), checked like a file. Its digest is that of this spec, so team and personal copies of the same content have one digest.
- `job.json` records `source` (`account`; `file` for files), `account_id`, `persona_id`, `version` and a `snapshot` of the spec. `resume` plays the snapshot, checks its digest and never asks the account or needs a login; a later edit of the stored persona does not change the job. `--account` is not a flag of `resume`; `--persona` may be repeated on `resume` only with the job's own entries. `diff` compares name and digest only, so an edited persona is a different persona; it prints the version each side played for an account persona (a version is shown, never compared). A job written before this change (no `source`: a path is a file, none is `as-written`) still resumes.
- The run records in `result.json` of an account persona also carry its `version`, for display only; the digest alone decides whether two runs played the same persona.
- `robotelos test regrade` reads names and digests from the job and needs neither the files nor the account.
