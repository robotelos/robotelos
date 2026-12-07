---
title: "Run config file"
description: "Keep the recurring flags of robotelos test run in one JSON file with --config, and learn how it combines with flags and environment variables."
weight: 8
---

A live run needs many flags: the target, the model user, the judge, the profile and the personas. `robotelos test run --config FILE` reads those settings from one JSON file, so you type them once. You finish this page with a config file that starts a run on its own.

## Before you start

- A working run, as in [Run against a real agent](/docs/test/real-agent/). The config file only replaces flags that you already know.
- The token is not part of the file. It stays in an environment variable, as before.

## Write the file

Create `run.json`. Every key but `format` is optional:

```json
{
  "format": "robotelos.run-config/1",
  "target": {
    "url": "http://127.0.0.1:8787",
    "agent": "concierge",
    "inspect_url": "http://127.0.0.1:8787",
    "effects_url": "http://127.0.0.1:8793",
    "token_env": "ROBOTELOS_E2E_TOKEN"
  },
  "user_model": { "name": "qwen3:8b", "url": "http://127.0.0.1:11434", "seed": 7 },
  "profile": "live",
  "personas": ["as-written", "personas/hesitant.json"],
  "k": 3
}
```

Each field is the flag with the same meaning. `target` holds `--url`, `--transport`, `--discovery-url`, `--agent`, `--inspect-url`, `--effects-url` and `--token-env`. `user_model` holds `--user-model`, `--user-model-url`, `--user-seed`, `--user-budget`, `--user-temperature` and `--user-prompt-file`. `judge_model` holds `--judge-model` and `--judge-model-url`. The top level holds `--profile`, `--persona` (the list `personas`) and `--k`.

Nothing else is read from the file: not `--out`, `--baseline`, `--store`, `--suite`, the tolerances, the budgets, the specs or the catalog, the voice channel, `--parallel` or `--quiet`. Give those on the command line.

## Run with it

PowerShell:

```powershell
.\robotelos.exe test run runtime/internal/evalkit/e2e/testdata/model-user --config run.json --job-dir $job --out "$job.report.json"
```

bash:

```bash
./robotelos test run runtime/internal/evalkit/e2e/testdata/model-user --config run.json --job-dir "$job" --out "$job.report.json"
```

Set `ROBOTELOS_E2E_TOKEN` first (see [Run your first scenario](/docs/test/first-scenario/)). The run behaves as if you had typed the flags. The exit codes are those of [Reference](/docs/test/reference/).

## Which value wins

Order: argument, then environment variable, then file, then default.

- A flag on the command line always wins over the file.
- For the model user and the judge, the environment variables win over the file: `ROBOTELOS_E2E_USER_MODEL`, `ROBOTELOS_E2E_USER_MODEL_URL`, `ROBOTELOS_E2E_USER_PROMPT_FILE`, `ROBOTELOS_E2E_JUDGE_MODEL` and `ROBOTELOS_E2E_JUDGE_MODEL_URL`. The file value is skipped when the variable is not empty.
- An empty string is the same as a missing key. A number is absent only when the key is missing, so `"seed": 0` is a seed.
- A relative `prompt_file` and a relative persona path are relative to the folder of the config file, not to your working directory. A relative persona path is refused when that folder has a comma in its name.
- A `personas` entry can also be `account:NAME`. It is kept as written and read from your account, as in [Personas and mock users](/docs/test/personas/).

## What the file refuses

The file is strict, so a typo does not silently change a run. It is refused when it has an unknown, wrongly cased or duplicate key, a different `format`, a second JSON value, more than 64 KiB, or is not a regular file. A `personas` list needs at least one entry, and no entry may hold a comma. Messages name the file and the field and never repeat a value.

- **No secrets.** The file holds only `token_env`, the name of the variable with the token. From the file it must look like `ROBOTELOS_` followed by capitals, digits or underscores. `--token-env` on the command line is not restricted this way.
- **No credentials in addresses.** An address with a user name, password, query or fragment is refused.
- **Trusted input.** The file still chooses the address that receives the token, also `inspect_url` and `effects_url`. Use a config file only from a source you trust.

## Resume

`robotelos test resume` refuses `--config`. The job directory holds what the run started with, so a resume does not read the file again.

## If something goes wrong

- `unknown key`, `duplicate key` or `format`: the file does not match the format above. Fix the key named in the message.
- The run uses another model than the file names: an environment variable `ROBOTELOS_E2E_USER_MODEL` is set and wins. Unset it or pass the flag.
- A persona path is not found: it is relative to the config file's folder.

`ROBOTELOS_CONFIG` is unrelated. It names the CLI context file.

## Next steps

- [Personas and mock users](/docs/test/personas/) for the `personas` list, including personas from your account.
- [Repeat, resume and compare](/docs/test/repeat-resume-compare/) for `--job-dir`.
- [Reference](/docs/test/reference/) for every flag.
