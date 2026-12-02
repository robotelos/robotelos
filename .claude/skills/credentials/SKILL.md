---
name: credentials
description: "Where robotelos credentials come from and what may be committed — the Substrate token and file, the test database URL, environment-only settings, and the test that tells a fixture from a credential. Use before adding any key, token, password or environment value to a tracked file, or when a test needs a live service."
---

# Credentials (robotelos)

**No credentials in git, in any form.** `AGENTS.md` says never to commit credentials, tokens, private
keys or local secret files, and never to put a real token in a command transcript.

## Where each kind comes from

- **Substrate (live cluster):** `ROBOTELOS_SUBSTRATE_TOKEN` or `ROBOTELOS_SUBSTRATE_TOKEN_FILE`, pointing
  to a file outside the repository. Setup is in `features/local-development.md`.
- **Test database:** Testcontainers starts one by itself. To use an existing database, set
  `ROBOTELOS_TEST_DATABASE_URL` in the shell, not in a tracked file.
- **Runtime configuration:** environment variables, validated at startup. Document the name, never the
  value.

## Is it a credential or a fixture?

Ask: **if this value were published tomorrow, what could someone do with it?**

A fixture is a value nobody could use anywhere else, for example a password for a throwaway
container on 127.0.0.1 that holds fake data. Fixtures may be committed. Keep their names obvious
(`test-` or `dev-` prefixes) so nobody mistakes them for real values.

Anything a deployed environment accepts is a credential and stays out of git, however "dev" its name
looks.

## Before committing

- `git status` and `git diff --cached` show what you are about to publish. Read it.
- A new `.env` file, token file or key file is not committed. If a tracked file should exist, add a
  documented example with placeholder values.
- If a credential was committed, treat it as leaked: rotate it, then remove it from history with the
  owner's agreement. Deleting the file alone is not enough.
