# robotelos CLI

Run `robotelos help <command>` or `robotelos <command> --help` for available arguments and flags.
Long options use two dashes, such as `--context`. Use `robotelos completion <shell>` to generate shell completion.

Use `robotelos --version` for a one-line build summary, or `robotelos version [-o text|json]` for the version, commit, tree state, build date, Go version and platform. Neither needs a context, a login or a network.

The operator's command line tool. Build it with `go build -o robotelos ./cmd/robotelos`, or run it with `go run ./cmd/robotelos`.

## Instances (`context`)

A **context** is a saved connection to one Robotelos instance. It works like a kubectl context: a config file lists the instances, and one of them is current.

```bash
robotelos context set local --server 127.0.0.1:8788 --token-env ROBOTELOS_LOCAL_TOKEN --use
robotelos context set prod --server https://robotelos.example.com --token-file ~/.robotelos/prod.token --project acme
robotelos context list                 # * marks the current context
robotelos context use prod
robotelos --context local context current
robotelos context delete prod
```

- The file is `~/.robotelos/config`, or the path in `ROBOTELOS_CONFIG`. It is YAML with `clusters` (server addresses), `users` (where the token is) and `contexts` (a cluster, a user and an optional project). The file is written with owner-only permissions.
- Tokens are never stored in the file. `--token-file` names a file that holds the token, and `--token-env` names an environment variable. The token is read each time it is needed.
- A context is chosen in this order: `--context NAME` (before or after the command), then `ROBOTELOS_CONTEXT`, then `current-context`. An unknown name is an error. The CLI never falls back to the current context, because that would send a command to the wrong instance.

Commands that talk to an instance use the resolved context.

## Signing in (`login`, `logout`)

A context that talks to the Control API needs the API's gRPC address and the OIDC issuer. `robotelos login` then signs in with the OAuth 2.0 device authorization grant (RFC 8628): it prints an address and a code, you approve the request in a browser, and the CLI keeps the session. There are no passwords or personal access tokens.

```bash
robotelos context set prod --api api.robotelos.example.com:443 --issuer https://auth.robotelos.example.com/realms/robotelos --login --use
robotelos login                      # prints the address and code, then waits for your approval
robotelos whoami
robotelos logout                     # forgets the login on this machine
```

- `--client-id` names the public OIDC client (default `robotelos-cli`), and `--ca-file` the CA that signed the API certificate. Without `--ca-file` the system roots are used.
- Only the refresh token is stored, in the operating system's keychain (Windows Credential Manager, macOS Keychain, or the Secret Service on Linux), under the context name. Each command obtains a fresh access token from it. If the identity provider rotates the refresh token, the new one is saved. A session that the provider expires or revokes is reported with a pointer to `robotelos login`; with Keycloak's defaults that is 30 minutes without use.
- `logout` removes the stored login. It does not end the session at the identity provider.
- Cleartext gRPC is only used for a loopback API address (and not at all with `--ca-file`); any other address uses TLS, because the access token travels on every call.
- A context can instead use `--token-file` or `--token-env` with an access token obtained elsewhere, for example in CI. `robotelos login` refuses such a context.

## Accounts and invitations (`whoami`, `account`, `invitation`)

Every operation of the Control API's `Accounts` service has one command, with the same results as the web UI and the MCP server. `-o json` prints the same JSON as the REST gateway.

```bash
robotelos whoami                                       # the signed-in user and active account
robotelos account list
robotelos account create "Acme"
robotelos account use <account-id>                     # select the active account (a server-side preference)
robotelos account members <account-id>                 # members and, if you may manage them, pending invitations
robotelos account invite <account-id> --email sam@example.com --role developer
robotelos account revoke-invite <account-id> <invitation-id>
robotelos account conversation-token <account-id> --environment dev [--fleet <fleet-id>]   # prints only the token, for scripts; --fleet is needed when more than one fleet serves the environment
robotelos account api-token <account-id> --scope agents:read --scope models:read   # a 5-minute token of only those scopes; prints only the token
robotelos invitation show <token>
robotelos invitation accept <token>
```

`robotelos context use` chooses which instance the CLI talks to; `robotelos account use` chooses the active account on the instance.
`account invite`, `account conversation-token` and `account api-token` print secrets on standard output only (an invitation token, a short-lived conversation credential, a scoped API token): give the invitation token to the invitee and do not log any of them. The CLI also asks for a token of the narrowest scope by itself for every command whose method has a scope, and uses it instead of your identity token for that call; against a server without a signing key it uses the identity token as before.
`TestEveryAccountsRPCHasExactlyOneCLICommand` fails when an RPC of the service has no command.


## Database migrations

The CLI has no migration command. Use `robotelos-migrate` (`up`, `status`, `repair`, `new`, `roles` and others, see `robotelos-migrate --help`) from the server archive; it embeds the engine, control and data chains. `ROBOTELOS_DATABASE_URL` is read from the environment. The rules are in [db/README.md](../../../db/README.md). The control epoch is rotated after a restore by `robotelos-control-plane rotate-epoch --yes`, a command of the control-plane binary that reads `ROBOTELOS_CONTROL_DATABASE_URL`. The epoch of the assistants in phone calls is another one: `robotelos-migrate rotate-participation-epoch --yes`. The CLI links no control-plane code.

## Local stack (`dev`)

`robotelos dev` runs a complete Robotelos instance on this machine, for testing. It needs Docker for PostgreSQL (or an existing PostgreSQL, given by `--database-url-file` or `ROBOTELOS_DEV_DATABASE_URL`) and the released `robotelos-data-plane` and `robotelos-migrate`, found next to `robotelos` or on `PATH`; a binary whose `--version` differs from the CLI is refused. The CLI links no server code.

```bash
robotelos dev up        # PostgreSQL in Docker, robotelos-migrate, robotelos-data-plane (Ctrl-C stops it)
robotelos dev status    # container state
robotelos dev down      # stop the processes (from any terminal), remove the PostgreSQL container; add --volumes to delete its data
```

`up` does the following:

- starts PostgreSQL 16 in the container `robotelos-dev-postgres` on `127.0.0.1:5433`, with the data in the volume `robotelos-dev-pgdata`;
- runs `robotelos-migrate up`, so no checkout is needed;
- creates three login roles, `robotelos_dev_app` (bound by row level security), `robotelos_dev_worker` and `robotelos_dev_engine`, and runs the data plane (gateway) as them, the same way a deployment does. It never receives the owner URL. Its config, log, pid file and credentials are in `~/.robotelos/dev/{config,logs,run,credentials}`;
- runs the gateway on `127.0.0.1:8787` (HTTP with SSE and WebSocket) and `127.0.0.1:8788` (gRPC), with the built-in mock agent;
- writes the context `dev` into the config file and makes it current, with the token in `~/.robotelos/dev/token`.
- writes `~/.robotelos/dev/users.json` with two more development identities, Alice and Bob, each with an account of their own (their tokens are derived from the stack secret, so they stay the same on every start); the console signs in with them.

Secrets are generated on the first run and kept in `~/.robotelos/dev/state.json` (owner-only). They are not in the repository. The stack is for development only: the token has a fixed development identity, and the gateway binds to loopback.

Try it with a client that accepts the token:

```bash
robotelos-chat --transport sse --url http://127.0.0.1:8787
```

Flags for `up`: `--postgres-port`, `--http`, `--grpc`, `--context-name`, `--database-url-file FILE` (a file holding the owner URL of an existing PostgreSQL; or set `ROBOTELOS_DEV_DATABASE_URL`, the file takes precedence; `ROBOTELOS_DATABASE_URL` is never used), and (devtools build only, with `ROBOTELOS_GATEWAY_AGENT=goal`) `--sandbox`. If the volume was created with another superuser password, run `robotelos dev down --volumes` and start again. The former `--database-url URL` flag is removed, because its value was visible in process lists and shell history: every `dev` command refuses it with exit status 2 and starts nothing.

## Checks, scripting and dry runs

```bash
robotelos dev doctor                    # Docker, config file, state directory and ports; exit 1 if any check fails
robotelos dev up                        # runs the same checks first and lists every failure before starting
robotelos context list -o json          # machine-readable output for scripts and CI
robotelos dev status -o json
robotelos-migrate up --dry-run          # runs the pending migrations in a transaction and rolls it back
```

- `doctor` checks every requirement and reports all of them, so one run shows everything to fix. A PostgreSQL port that is already published by a running `robotelos-dev-postgres` container passes: that is a restart, not a conflict.
- `-o json` prints stable JSON with lists instead of nulls. `text` stays the default for people.
- `--dry-run` applies the pending migrations in one transaction and always rolls it back, so the SQL is checked against the real database. It records no versions. Online migrations (`-- robotelos:online`, for example `CREATE INDEX CONCURRENTLY`) cannot run in a transaction, so they are refused in a dry run.

## Repairing the version table

Use `robotelos-migrate repair [engine|control|data] --status applied|reverted --yes VERSION` (see `robotelos-migrate help`).

- Use it only when the database was changed by hand and the version table no longer matches the files.
- Without `--yes` the command explains the risk and changes nothing. Neither form runs the migration's SQL or checks the schema.
- A migration whose file has changed since it was applied is refused in both forms.
