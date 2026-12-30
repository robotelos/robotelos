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

The CLI has no migration command. Use `robotelos-migrate` (`up`, `status`, `repair`, `new`, `roles` and others, see `robotelos-migrate --help`) from the server archive; it embeds the engine, control and data chains. `ROBOTELOS_DATABASE_URL` is read from the environment. The rules are in [db/README.md](../db/README.md). The control epoch is rotated after a restore by `robotelos-control-plane rotate-epoch --yes`, a command of the control-plane binary that reads `ROBOTELOS_CONTROL_DATABASE_URL`. The epoch of the assistants in phone calls is another one: `robotelos-migrate rotate-participation-epoch --yes`. An operator lists stuck assistants with `robotelos-migrate stuck-participations` and writes one off with `robotelos-migrate write-off-participation`; both read `ROBOTELOS_PARTICIPATION_OPERATOR_DATABASE_URL`. The CLI links no control-plane code.

## Local stack (`dev`)

`robotelos dev` runs a complete Robotelos instance on this machine, for testing. It needs Docker for PostgreSQL (or an existing PostgreSQL, given by `--database-url-file` or `ROBOTELOS_DEV_DATABASE_URL`) and the released `robotelos-data-plane` and `robotelos-migrate` (and, with `--issuer-url`, `robotelos-control-plane`), found next to `robotelos` or on `PATH`; a binary whose `--version` differs from the CLI is refused. The CLI links no server code.

```bash
robotelos dev up        # PostgreSQL in Docker, robotelos-migrate, robotelos-data-plane (Ctrl-C stops it)
robotelos dev up                         # data plane, control plane with its own PostgreSQL, and a built-in Keycloak
robotelos dev up --no-control-plane      # the data plane alone
robotelos dev up --issuer-url URL --oidc-client-secret-file FILE   # your own identity provider instead of the built-in Keycloak
robotelos dev status    # container state, processes, addresses
robotelos dev down      # stop the processes (from any terminal), remove the containers; add --volumes to delete the volumes this installation created
```

`up` does the following:

- starts PostgreSQL 16 in the container `robotelos-dev-postgres` on `127.0.0.1:5433`, with the data in the volume `robotelos-dev-pgdata`;
- runs `robotelos-migrate up`, so no checkout is needed;
- creates three login roles, `robotelos_dev_app` (bound by row level security), `robotelos_dev_worker` and `robotelos_dev_engine`, and runs the data plane (gateway) as them, the same way a deployment does. It never receives the owner URL. Its config, log, pid file and credentials are in `~/.robotelos/dev/{config,logs,run,credentials}`;
- runs the gateway on `127.0.0.1:8787` (HTTP with SSE and WebSocket) and `127.0.0.1:8788` (gRPC), with the built-in mock agent;
- only with `--issuer-url`: checks the issuer first (`<issuer>/.well-known/openid-configuration` must answer 200 and name the same issuer; plain http only on `localhost`, `127.0.0.1` or `::1`), then starts the control plane's own PostgreSQL in the container `robotelos-dev-control-postgres` on `127.0.0.1:5434` (volume `robotelos-dev-control-pgdata`, database `robotelos_control`; `--control-postgres-port` changes the port), records that container in `state.json` before it creates it, runs `robotelos-migrate up control` there and creates `robotelos_dev_web` (member of `robotelos_app`), `robotelos_dev_control` (`robotelos_control`) and `robotelos_dev_fleet` (`robotelos_fleet`) on that server only. With `--database-url-file` the control plane needs an existing PostgreSQL of its own too (`--control-database-url-file FILE` or `ROBOTELOS_DEV_CONTROL_DATABASE_URL`), never the same server as the data database. The data plane never gets a URL of the control server, and the control plane never one of the data server;
- only with `--issuer-url`: runs `robotelos-control-plane` with the roles `accounts,reconciler,fleets`: web (sign-in, web API, `/healthz`) on `127.0.0.1:8090`, fleet coordinator gRPC on `127.0.0.1:8443` and the native Control API on `127.0.0.1:8444`, all on loopback without TLS, with stop bounds that fit the 10 second grace period of `dev down`. Its whole environment, the client secret included, is in `~/.robotelos/dev/config/control-plane.env` (owner-only), its log in `logs/control-plane.log`. It gets a credential key in `credentials/credential-key` (made once, never rewritten) and a file secret store in `secret-store/`, which neither `up` nor `down` (also not `down --volumes`) deletes. Without `--platform-admin` there is no platform administrator: the control plane gets a random id that no user has;
- writes the context `dev` into the config file and makes it current, with the token in `~/.robotelos/dev/token`.
- writes `~/.robotelos/dev/users.json` with two more development identities, Alice and Bob, each with an account of their own (their tokens are derived from the stack secret, so they stay the same on every start); the console signs in with them.

`up` and `down` touch only Docker resources that this installation created, or that you adopted:

- `state.json` holds a random installation id. Every container and volume that `up` creates carries it as the label `dev.robotelos.installation`, and is recorded in `state.json` before it is created. A resource is used only when the state records it and the label matches.
- The id is also alone in the file `installation-id` next to `state.json`, because an older `robotelos` drops it, and the record of the data database, when it rewrites `state.json`. The next `up` or `down` then makes the records again from the labels, and saves them only when Docker answered clearly about each. A damaged `installation-id`, or one that differs from `state.json`, is refused by `up`, `down`, `status` and `doctor`.
- `up` starts no PostgreSQL on a volume that another container mounts, running or not, at any path: two servers on one data directory destroy it. It checks this before it changes anything and again right before each start. A container that you renamed still uses the volume, so `docker rename` does not free it; the message says how to give the name back.
- `up` checks all containers and volumes first. If one of these names is not this installation's, it names it, says what you can do, and changes nothing. An answer of Docker that is not clear (for example `no such host`) counts as a refusal, never as "does not exist". `dev doctor` reports the same refusals, and `dev status` marks such a container as not this installation's.
- **A data database of an earlier version** has no label and no record, so `up` refuses it once. If it is yours, take it over with `robotelos dev up --adopt-database`. The passwords are those in `state.json`, so this works with the state directory the database was made with. The control database and Keycloak of an earlier version are recorded already and need nothing: the control container is kept, Keycloak is made again with the label. They have no label either, so they must run the image that `up` uses (any tag); another image is refused.
- An adopted volume, and one of an earlier version, has no label, so `state.json` keeps its creation time (`volume_created_at`). When no container of this installation holds the volume and the time differs, `up` and `down` refuse it. If it is your own volume, nothing needs to be deleted: for the data database run `up --adopt-database` again; for the control database set `volume_created_at` of `control_container` in `state.json` to the time in the message.
- `down --volumes` deletes only volumes that this installation created. An adopted volume, and the control volume of an earlier version, is kept; `down` prints the `docker volume rm` command that deletes it.
- `down` removes nothing and exits with an error when a container or volume that the state records was replaced by another one. A data database that the state does not record (for example after `state.json` was lost) is left alone; `down` says so and prints the manual commands.
- With an external database no Docker call is made for the data database, and an earlier record stays; `down` says that its container and volume remain.

Secrets are generated on the first run and kept in `~/.robotelos/dev/state.json` (owner-only). They are not in the repository. The stack is for development only: the token has a fixed development identity, and the gateway binds to loopback.

Try it with a client that accepts the token:

```bash
robotelos-chat --transport sse --url http://127.0.0.1:8787
```

Flags for `up`: `--postgres-port`, `--adopt-database` (see above; refused with an external database, when there is nothing to adopt, and for a resource of another installation), `--http`, `--grpc`, `--context-name`, `--database-url-file FILE` (a file holding the owner URL of an existing PostgreSQL; or set `ROBOTELOS_DEV_DATABASE_URL`, the file takes precedence; `ROBOTELOS_DATABASE_URL` is never used), and (devtools build only, with `ROBOTELOS_GATEWAY_AGENT=goal`) `--sandbox`. If the volume was created with another superuser password, start on an empty one: `robotelos dev down --volumes` deletes a volume that this installation created; an adopted volume is kept, so after `robotelos dev down` delete it yourself with `docker volume rm robotelos-dev-pgdata`. Both delete the data for good. The former `--database-url URL` flag is removed, because its value was visible in process lists and shell history: every `dev` command refuses it with exit status 2 and starts nothing.

With `ROBOTELOS_GATEWAY_AGENT=goal`, `ROBOTELOS_GATEWAY_PERSONAL_AGENTS=concierge` makes the goal agent personal: a person has one conversation with it over every connection, and another person has their own. `up` passes the setting to the data plane. It refuses any other id, an empty id, and the setting without the goal agent, naming the id, before it starts anything. Unset (the default), every new conversation with the goal agent is a separate one.

Without `--issuer-url` (and without `--no-control-plane`), `up` starts the built-in identity provider: the container `robotelos-dev-keycloak` (Keycloak 26.8.2 pinned by digest, published on `127.0.0.1:8081` only; `--keycloak-port` changes the port) with the realm `robotelos`, generated from `state.json`: the confidential client `robotelos-web` with a random secret and the one redirect URI `http://<web>/auth/callback`, the public device-grant client `robotelos-cli` (audience `robotelos-api`, scopes `mcp:read` and `mcp:write`), and one user `dev` (`dev@robotelos.localhost`, verified) with a random password in `credentials/dev-user-password` (owner-only; the banner names the file, never the password). No direct access grants, no self registration, brute-force protection on, no bootstrap administrator. The realm reaches the container by `docker cp` of an in-memory archive, never on a command line or in a host mount. `up` records the container in `state.json` before it creates it, refuses a container of that name that is not its own, and never reuses one: each start removes and creates it again, so its signing keys change and you sign in again after a restart. `up` waits up to 3 minutes for the discovery document (on failure see `docker logs robotelos-dev-keycloak`), seeds the dev user with `robotelos-migrate dev-identity` and makes it platform administrator (plus any `--platform-admin`). `down` removes the recorded Keycloak container, also when both databases are external. Without Docker the default path is refused and names `--issuer-url` and `--no-control-plane`. With `--database-url-file` and neither `--issuer-url` nor `--control-database-url-file`, `up` runs the data plane alone and says so.

Flags of the control plane, each refused where the control plane does not start (`--no-control-plane`, or an external data database without `--issuer-url` and `--control-database-url-file`); `--oidc-client-id` and `--oidc-client-secret-file` only with `--issuer-url`, `--keycloak-port` only without it: `--oidc-client-id` (default `robotelos-web`), `--oidc-client-secret-file` (or `ROBOTELOS_DEV_OIDC_CLIENT_SECRET`; no flag takes the value), `--web`, `--fleet-grpc`, `--control-api` (`off` disables it), `--platform-admin ID[,ID...]`, `--control-postgres-port` and `--control-database-url-file`. `dev down` and `dev status` need none of them: `down` removes the control plane's container (and with `--volumes` its volume, if this installation created it) that `state.json` records, and calls no Docker at all when the data database is external. Files with secrets are owner-only: mode 0600 (directories 0700) on Linux and macOS, an access list with only your user and no inheritance on Windows.

The Docker test of these paths is opt-in: `ROBOTELOS_DEVSTACK_DOCKER=1 go test -tags integration -run TestTheDefaultContainerPathWithRealDocker ./cli/internal/devstack/` (it uses random names and removes only what it created; it also checks that a foreign volume is refused and that an adopted one survives `down --volumes`). `ROBOTELOS_DEVSTACK_DOCKER=1 go test -tags integration -run TestTheBuiltInKeycloakWithRealDocker ./cli/internal/devstack/` starts the built-in Keycloak under a random name and port, signs the dev user in through the web client (authorization code) and the CLI client (device grant), checks the token claims, the realm file's owner and mode, that the published port offers no administrator creation, and that `dev down` removes the container. Both fail instead of skipping when `ROBOTELOS_DEVSTACK_DOCKER=1` is set and Docker is not reachable. The workflow `.github/workflows/devstack-keycloak.yml` runs both on Linux (outside the merge gate) for changes to the dev stack, and `dev status` prints the Keycloak address with the port recorded in `state.json`.

## Checks, scripting and dry runs

```bash
robotelos dev doctor --issuer-url URL   # Docker, config file, state directory, ports and the identity provider; exit 1 if any check fails
robotelos dev up                        # runs the same checks first and lists every failure before starting
robotelos context list -o json          # machine-readable output for scripts and CI
robotelos dev status -o json
robotelos-migrate up --dry-run          # runs the pending migrations in a transaction and rolls it back
```

- `doctor` checks every requirement and reports all of them, so one run shows everything to fix. A PostgreSQL port that is already published by this installation's own running container passes: that is a restart, not a conflict. A container or volume of another origin fails as `docker resources`.
- `-o json` prints stable JSON with lists instead of nulls. `text` stays the default for people.
- `--dry-run` applies the pending migrations in one transaction and always rolls it back, so the SQL is checked against the real database. It records no versions. Online migrations (`-- robotelos:online`, for example `CREATE INDEX CONCURRENTLY`) cannot run in a transaction, so they are refused in a dry run.

## Repairing the version table

Use `robotelos-migrate repair [engine|control|data] --status applied|reverted --yes VERSION` (see `robotelos-migrate help`).

- Use it only when the database was changed by hand and the version table no longer matches the files.
- Without `--yes` the command explains the risk and changes nothing. Neither form runs the migration's SQL or checks the schema.
- A migration whose file has changed since it was applied is refused in both forms.
