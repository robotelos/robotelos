# Gateway deployment example

The gateway is a role of the data plane server: the `robotelos-data-plane` image runs `/dataplane` with
`ROBOTELOS_DATAPLANE_ROLES=gateway` (docs/adr/0011). The `ROBOTELOS_GATEWAY_*` variables
below are unchanged.

The gateway serves the conversation protocol (HTTP with SSE, WebSocket and gRPC)
on PostgreSQL. Run any number of replicas; they share the database and wake each
other through `LISTEN/NOTIFY` with a poll fallback.

## 1. Migrate the database

As a database owner (not the gateway's roles):

```sh
ROBOTELOS_DATABASE_URL=postgres://owner@host/robotelos ROBOTELOS_MIGRATIONS_DIR=db/migrations:db/control/migrations go run ./cmd/robotelos-migrate
```

The migrations create the roles `robotelos_app` (bound by row level security) and
`robotelos_worker` (claims queued turns across accounts through its own policies; no `BYPASSRLS`). Give each a login or
let a login role `SET ROLE` to it.

## 2. Tokens

Authentication is a static bearer-token file, for development and small
installations. The gateway refuses to start without it.

```json
{"tokens": {"a-long-random-secret": {"id": "par_alice", "account": "acct_1", "display": "Alice"}}}
```

Tokens must be at least 8 characters; use long random ones and mount the file
read-only.

## 3. Configuration

Set the variables below in the environment for Kubernetes or local runs. For a local
run with a YAML file, set `ROBOTELOS_GATEWAY_CONFIG_FILE` to its path. The file uses
the same `ROBOTELOS_GATEWAY_*` names in a single YAML document and accepts string,
number, and boolean values.
Use comma-separated strings for list settings.

```yaml
ROBOTELOS_GATEWAY_HTTP_ADDR: "127.0.0.1:8787"
ROBOTELOS_GATEWAY_GRPC_ADDR: "off"
ROBOTELOS_GATEWAY_WORKERS: 4
ROBOTELOS_GATEWAY_TURN_LEASE: "45s"
```

The gateway reads the file once at startup. Nonempty environment values override
file values, and omitted settings use the defaults below. Relative paths in
settings are resolved from the working directory. Supply database credentials
through the environment and use the existing file settings for tokens and signing
material. Model settings continue to come from the environment.

| Variable | Default | Meaning |
| --- | --- | --- |
| `ROBOTELOS_GATEWAY_CONFIG_FILE` | unset | optional path to a local YAML file |
| `ROBOTELOS_GATEWAY_DATABASE_URL` | required | connects as `robotelos_app` |
| `ROBOTELOS_GATEWAY_WORKER_DATABASE_URL` | required | connects as `robotelos_worker` |
| `ROBOTELOS_GATEWAY_TOKENS_FILE` | one of these | development tokens (above) |
| `ROBOTELOS_GATEWAY_JWT_SECRET_FILE` or `ROBOTELOS_GATEWAY_JWT_JWKS_URL` | authentication | JWT from your identity provider: a shared secret file (HS256, 32 bytes or more) or its JWKS endpoint (RS256, ES256) |
| `ROBOTELOS_GATEWAY_JWT_ISSUER`, `ROBOTELOS_GATEWAY_JWT_AUDIENCE` | required with JWT | the issuer and the base audience. The token must carry the issuer and the audience `<base>:<environment>:<fleet id>`, for example `robotelos-gateway:dev:6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f`; the bare base audience is refused. This holds for a token from your own identity provider too: it must carry the composed audience. The control plane issues tokens with it (`robotelos account conversation-token --environment`). Claims: `sub` becomes the participant id (prefixed `par_`), `account` is the home account (required), `name` the display name |
| `ROBOTELOS_GATEWAY_AGENT` | `goal` | `goal` interprets every turn with a model and hands work to the engine role; `mock` is the development agent. A gateway without the models below does not start; it never falls back to the mock |
| `ROBOTELOS_MODELS_OLLAMA_URL`, `ROBOTELOS_MODELS_INTERPRETER`, `ROBOTELOS_MODELS_NARRATOR` | required with `goal` | the model server and the models of the interpreter and the narrator |
| `ROBOTELOS_MODELS_NUM_CTX` | `16384` | the context window Ollama is asked for, in tokens (4096 or more), the same for every model call; give both roles the same value. A larger one takes more memory. It replaces the `OLLAMA_CONTEXT_LENGTH` of the server. The instructions of the narrator alone take about 8000 tokens, and Ollama cuts a prompt that does not fit without an error, so below about 12000 choose a smaller model instead. Not used with Azure |
| `ROBOTELOS_GATEWAY_FLEET_ID` | required with JWT | the id (UUID) of the fleet this gateway belongs to, the id the control plane knows the fleet by. With JWT authentication the gateway does not start without it or without `ROBOTELOS_GATEWAY_ENVIRONMENT` set to `dev`, `stg` or `prod` |
| `ROBOTELOS_GATEWAY_JWT_LABEL_CLAIMS` | off | comma-separated claims of the verified JWT (for example `tier,team`) that a rollout's `match` may read. Behind a marked gateway they are read from the end user's identity token. Needs JWT authentication or identity tokens |
| `ROBOTELOS_GATEWAY_CREDENTIALS` | unset | comma-separated `account/id` of the JWT credentials that belong to a product in front of Robotelos and act for its end users, for example `acct_1/par_gw-shop` (the id as Robotelos knows it, with `par_`). A development token is marked with `"gateway": true` in the tokens file instead. A marked credential is accepted only together with the end user's identity token in `X-Auth-Identity` (gRPC metadata `x-auth-identity`), on every route; the conversation then belongs to that end user, not to the credential; any other credential is accepted only without that header. A gateway connection cannot refresh its token yet: it ends when the first of its two tokens expires, and the client connects again |
| `ROBOTELOS_GATEWAY_IDENTITY_JWT_JWKS_URL`, `ROBOTELOS_GATEWAY_IDENTITY_JWT_ISSUER`, `ROBOTELOS_GATEWAY_IDENTITY_JWT_AUDIENCE` | required when a credential is marked | the published keys, the issuer and the base audience of the end users' identity tokens. The base audience is composed like `ROBOTELOS_GATEWAY_JWT_AUDIENCE` and must differ from it. Needs `ROBOTELOS_GATEWAY_ENVIRONMENT` (`dev`, `stg` or `prod`) and `ROBOTELOS_GATEWAY_FLEET_ID`. The control plane does not issue these tokens yet (design-gateway-token-exchange.md), so there is nothing to mark in a real deployment before it does |
| `ROBOTELOS_GATEWAY_HTTP_ADDR` | `:8787` | SSE and WebSocket; `/healthz`, `/readyz` |
| `ROBOTELOS_GATEWAY_GRPC_ADDR` | `:8788` | `off` disables gRPC |
| `ROBOTELOS_GATEWAY_WORKERS` | `8` | concurrent agent turns |
| `ROBOTELOS_GATEWAY_TURN_LEASE` | `30s` | a turn not finished by then is claimed again |
| `ROBOTELOS_GATEWAY_MAX_TURN_ATTEMPTS` | `3` | then the turn ends as failed |
| `ROBOTELOS_GATEWAY_MAX_CONNS` | `20` | pool size per role |
| `ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT` | `30s` | on SIGTERM or Ctrl-C the gateway drains: `/readyz` turns 503, new connections are refused, open streams end (clients reconnect and resume on another replica); it waits this long for requests in flight. Unset means 30s; a set value must be at least `100ms` (`0` is refused at start, exit 2); may be set in the configuration file |
| `ROBOTELOS_GATEWAY_SHUTDOWN_SERVER_TIMEOUT` | `5s` | after the drain: the profiler and the listeners by half of this bound, then the protocol server (turn workers stop and their wait group is awaited, presence is unregistered) by its end. At least `100ms`; may be set in the configuration file |
| `ROBOTELOS_DATAPLANE_SHUTDOWN_TELEMETRY_TIMEOUT` | `5s` | the telemetry flush of the data-plane process; it counts in the budgets of the engine and the gateway. At least `100ms`; read from the environment by the flush |
| `ROBOTELOS_GATEWAY_SHUTDOWN_CLOSE_TIMEOUT` | `5s` | one deadline for the closes after the server bound, in ordered groups. Before 2026-12-17 this bound also covered the listeners: the profiler and the listeners by a quarter of the bound (the gRPC listener waits at most 100ms for gRPC's stop, so a client stuck in its handshake cannot hold it; the stop left behind ends when that handshake times out after 10s and only then closes the established gRPC connections, so gRPC streams the drain did not end may outlive the close by up to 10s, until the process exits; with a bound under `400ms` the listener group gets less than those 100ms and can fail on a hung handshake), now the live-frame bus and the conversation store by half of it, the notifier and the database pools by its end. A close that does not end in time is logged by name and the process exits 1. At least `100ms`; may be set in the configuration file |
| `ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS` | `60` | the pod's `terminationGracePeriodSeconds`. The gateway refuses to start (exit 2) unless drain + server + close + telemetry flush + a fixed 15 s margin fit it: the defaults need 60 of 60 s. **Breaking:** at the default grace period a drain above `30s` is now refused; raise the grace period with it |
| `ROBOTELOS_GATEWAY_PUBLIC_URL` | from the request | how clients reach the HTTP listener (for `/.well-known/robotelos`), e.g. `https://gateway.example.com` |
| `ROBOTELOS_GATEWAY_PUBLIC_GRPC_ADDR` | request host + gRPC port | `host:port` of gRPC as clients see it |
| `ROBOTELOS_GATEWAY_ENVIRONMENT` | unset | `local`, `dev`, `stg` or `prod`: the environment the gateway states in `/.well-known/robotelos`. Unset says nothing. `robotelos test run` treats a gateway that says nothing as production and does not run against it (since B5b). Any other value stops the start. With JWT authentication it is required and must be `dev`, `stg` or `prod`: a token names it in its audience. A `prod` gateway accepts only `ROBOTELOS_GATEWAY_JWT_JWKS_URL`: it does not start with `ROBOTELOS_GATEWAY_JWT_SECRET_FILE` or `ROBOTELOS_GATEWAY_TOKENS_FILE` |
| `ROBOTELOS_GATEWAY_EFFECTS` | unset | `sandbox` (the effects of the agents are simulated) or `real`, stated in `/.well-known/robotelos`. Unset says nothing. Any other value stops the start |
| `ROBOTELOS_GATEWAY_OBSERVATION_KEYS_FILE` | unset | switches on `POST /v1/observations/{source}/{account}`, the signed door through which a source tells Robotelos that something changed (ADR 0052 decision 3). The file is JSON, `{"sources":[{"source":"shop","account":"acct_1","secrets":["..."],"keys":["price/"]}]}`: secrets of at least 32 bytes, two while a source rotates, and in `keys` the beginnings of the observation keys the source may report (required; another key is refused with 403); it is read again when it changes, and a broken file refuses every delivery. A source signs with headers `Robotelos-Timestamp` (unix seconds, within 5 minutes), `Robotelos-Delivery` (its id; a repeat is stored once) and `Robotelos-Signature: v1=<hex HMAC-SHA256 of "v1:<timestamp>:<source>:<account>:<delivery>:" + body>`; the body is `{"key":...,"version":...,"value":{...}}` |
| `ROBOTELOS_GATEWAY_GOAL_ADMISSIONS_PER_MINUTE` | `10` | how many new goals one person may start with the goal agent within a minute (ADR 0065, #594), a whole number from 1 to 120. There is no limit on how many goals are open; the rate keeps a client or words repeated in a loop from starting work faster than a person asks. A person above it is told in words to ask again in a moment |
| `ROBOTELOS_GATEWAY_PERSONAL_AGENTS` | unset | comma-separated ids of the agents that are personal (ADR 0063, #593): each person has one conversation with such an agent in the gateway's environment, and every direct conversation they start with it, from any device, is that one. Needs `ROBOTELOS_GATEWAY_ENVIRONMENT`; an empty id stops the start. A connection through a gateway credential that acts for end users cannot start one. Conversations that exist when an agent is added stay ordinary |
| `ROBOTELOS_GATEWAY_MOCK_AGENT_DELAY` | `0` | artificial reply delay |
| `ROBOTELOS_GATEWAY_ALLOW_UNSAFE_DATABASE_ROLE` | `false` | only for local experiments. Read with `strconv.ParseBool` after surrounding spaces are trimmed (also `1`, `TRUE`, ` true `); empty or only spaces is the default; any other value, such as `yes`, stops the start with exit 2. The same holds for `ROBOTELOS_GATEWAY_INSPECT`, `ROBOTELOS_GATEWAY_A2A` and `ROBOTELOS_GATEWAY_DIAG_ALLOW_REMOTE` (ADR 0047, issue #482; a value with spaces around it was refused before) |

## Telemetry

Logs, metrics and traces go out through OpenTelemetry, configured with the standard `OTEL_*` variables. With none set, nothing leaves the process and logs go to standard output as JSON.

| Variable | Meaning |
| --- | --- |
| `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_PROTOCOL` | send all three signals to an OTLP collector (`grpc` or `http/protobuf`) |
| `OTEL_TRACES_EXPORTER`, `OTEL_METRICS_EXPORTER`, `OTEL_LOGS_EXPORTER` | `otlp`, `console` or `none` per signal |
| `OTEL_SERVICE_NAME`, `OTEL_RESOURCE_ATTRIBUTES` | identity; default service name `robotelos-gateway` |
| `OTEL_TRACES_SAMPLER`, `OTEL_TRACES_SAMPLER_ARG` | sampling, for example `parentbased_traceidratio` and `0.1` |
| `OTEL_SDK_DISABLED=true` | install nothing |

### Backends

Any backend that takes OTLP works with the variables above; there is no per-vendor code. The settings below are the usual ones from each vendor's documentation, written from memory and **not tried here**: check the endpoint and key format of your own account. Sensitive values belong in a secret, never in an image or a command line.

| Backend | Settings |
| --- | --- |
| Local collector, Jaeger (traces), Grafana LGTM | `OTEL_EXPORTER_OTLP_ENDPOINT=http://collector:4318`, `OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf` |
| Grafana Cloud | `OTEL_EXPORTER_OTLP_ENDPOINT=https://otlp-gateway-<zone>.grafana.net/otlp`, `OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf`, `OTEL_EXPORTER_OTLP_HEADERS=Authorization=Basic <base64 of instance-id:token>` (spaces in a header value are written as `%20`) |
| Datadog | send to the Datadog Agent's OTLP receiver (enable it in the agent): `OTEL_EXPORTER_OTLP_ENDPOINT=http://datadog-agent:4318` |
| Honeycomb | `OTEL_EXPORTER_OTLP_ENDPOINT=https://api.honeycomb.io`, `OTEL_EXPORTER_OTLP_HEADERS=x-honeycomb-team=<key>` |
| SigNoz Cloud | `OTEL_EXPORTER_OTLP_ENDPOINT=https://ingest.<region>.signoz.cloud:443`, `OTEL_EXPORTER_OTLP_HEADERS=signoz-ingestion-key=<key>` |
| New Relic | `OTEL_EXPORTER_OTLP_ENDPOINT=https://otlp.nr-data.net`, `OTEL_EXPORTER_OTLP_HEADERS=api-key=<license key>` |

If a backend takes traces only, set `OTEL_METRICS_EXPORTER=none` and `OTEL_LOGS_EXPORTER=none`. Per-signal endpoints (`OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` and so on) override the shared one.

Agent runs are traced as `invoke_agent` spans with the OpenTelemetry GenAI attributes (`gen_ai.operation.name`, `gen_ai.agent.id`, `gen_ai.agent.name`), so tools that understand them show agent activity. Message content is never recorded.

The metric catalog is in [docs/architecture/observability.md](../../docs/architecture/observability.md). Locally, `docker compose --profile telemetry up -d` in `deploy/dev` starts Grafana with an OTLP receiver.

At startup the gateway checks that the application role cannot bypass row level
security and that the schema is at least `20261113120900`; otherwise it exits
with the reason. Problems in the configuration are all reported at once (exit
code 2).

## 4. Run

Install the gateway with the `robotelos-data` Helm chart: it runs the released `robotelos-data-plane` image with
`ROBOTELOS_DATAPLANE_ROLES=gateway`. See "Independent application images" in
[deploy/helm/README.md](../helm/README.md) for `gateway.enabled`, `gateway.externalConfig` and `gateway.envFrom`.
The Dockerfile and the example manifests that used to live here were removed (ADR 0037, decision 16).

## The engine role

`ROBOTELOS_DATAPLANE_ROLES=engine` runs the engine that plans and carries out what the goal agent accepts
(docs/architecture/engine-and-harness.md). The role the data plane used to call `engine`, which starts
AgentExecutions on the Substrate host, is now `dispatch`; it is still the default when no role is named.

| Variable | Default | Meaning |
|---|---|---|
| `ROBOTELOS_ENGINE_DATABASE_URL` | required | connects as `robotelos_engine` |
| `ROBOTELOS_ENGINE_APP_DATABASE_URL` | required | connects as `robotelos_app`, for the report into the conversation |
| `ROBOTELOS_MODELS_OLLAMA_URL`, `ROBOTELOS_MODELS_NARRATOR`, `ROBOTELOS_MODELS_PLANNER` | required | the model server and the models of the report and of planning |
| `ROBOTELOS_MODELS_TIMEOUT` | two minutes | one model call |
| `ROBOTELOS_MODELS_NUM_CTX` | `16384` | the context window Ollama is asked for, in tokens (4096 or more), the same for every model call; give both roles the same value. A larger one takes more memory. It replaces the `OLLAMA_CONTEXT_LENGTH` of the server. The instructions of the narrator alone take about 8000 tokens, and Ollama cuts a prompt that does not fit without an error, so below about 12000 choose a smaller model instead. Not used with Azure |
| `ROBOTELOS_MODELS_DIGEST_KEY` | off | a secret of at least 32 characters: model spans then carry a keyed digest of the request, to see which requests repeat (`docs/architecture/observability.md`) |
| `ROBOTELOS_ENGINE_ZONE` | `UTC` | the IANA time zone in which times are asked and answered |
| `ROBOTELOS_ENGINE_ENVIRONMENT` | empty | `local`, `dev`, `stg` or `prod`: the environment this engine serves. It is stamped on every usage row, so the Usage page can split credits by environment. `local` and empty state none |
| `ROBOTELOS_ENGINE_WEB_SEARCH`, `ROBOTELOS_ENGINE_WEB_SEARCH_KEY_FILE` | off | `perplexity` offers the capability `web.search` over the Perplexity Search API; the file holds the API key and is read at start. `ROBOTELOS_ENGINE_WEB_SEARCH_URL` replaces the address of the service (`https`, or `http` on a loopback address) |
| `ROBOTELOS_ENGINE_OFFERS_URL`, `ROBOTELOS_ENGINE_OFFERS_KEY_FILE` | off | a service that answers `POST /v1/offers/search` (contract in `runtime/dataplane/capabilities/research/offerhttp`) and its optional key; offers the capability `offers.compare`. None ships with Robotelos |
| `ROBOTELOS_ENGINE_VENUES_URL`, `ROBOTELOS_ENGINE_VENUES_KEY_FILE` | off | a service that answers `POST /v1/venues/search` (contract in `runtime/dataplane/capabilities/research/venuehttp`) and its optional key; offers the capability `restaurant.search`, which finds restaurants with a free table. None ships with Robotelos |
| `ROBOTELOS_ENGINE_DOCUMENTS_URL`, `ROBOTELOS_ENGINE_DOCUMENTS_KEY_FILE` | off | a service that answers `POST /v1/documents/dates` and `POST /v1/documents/corrections` (contract in `runtime/dataplane/capabilities/research/documenthttp`) and its optional key; offers the capabilities `documents.dates`, which reads dates, deadlines and things to bring from the documents an owner shared, and `documents.correct`, which keeps the owner's corrections next to them (ADR 0056). The service keeps the owner's allow-list of folders and runs the document model. None ships with Robotelos |
| `ROBOTELOS_ENGINE_PHOTOS_URL`, `ROBOTELOS_ENGINE_PHOTOS_KEY_FILE` | off | a service that answers `POST /v1/photos/read` (contract in `runtime/dataplane/capabilities/research/photohttp`) and its optional key; offers the capability `photos.read`, which reads facts from a photo the person shared in the conversation: text on a label, or what can be seen (ADR 0057). The service runs the vision model and is sent only the photo and the names of the facts. None ships with Robotelos |
| `ROBOTELOS_ENGINE_DRAFTS_URL`, `ROBOTELOS_ENGINE_DRAFTS_KEY_FILE` | off | a service that answers `POST /v1/drafts/write` (contract in `runtime/dataplane/capabilities/research/drafthttp`) and its optional key; offers the capability `drafts.write`, which writes a message the person sends themselves, such as an inquiry to a repair service (ADR 0057). The service runs the language model and is sent only the purpose, the recipient in general words, the facts and the person's words; a draft that names a number nothing gave it, or a contact the person did not give, is refused. None ships with Robotelos |
| `ROBOTELOS_ENGINE_CALENDAR_URL`, `ROBOTELOS_ENGINE_CALENDAR_KEY_FILE` | off | a service that answers `POST /v1/calendar/busy`, `/v1/calendar/appointments` and `/v1/calendar/appointments/lookup` (contract in `runtime/dataplane/capabilities/research/calendarhttp`) and its optional key; offers `calendar.busy`, which reads only the busy times of one day of the owner's calendar, and `appointment.record`, which enters an appointment at the time a recorded offer names after the owner's yes (ADR 0057). None ships with Robotelos |
| `ROBOTELOS_ENGINE_RESEARCH_MAX_PER_RUN`, `ROBOTELOS_ENGINE_RESEARCH_MAX_PER_ACCOUNT_DAY` | `20`, `500` | the most requests of one task, and of one account within 24 hours, to the sources of these capabilities together, repeated attempts included; what goes to the owner's own stores (`documents.correct`, the calendar) is not counted |
| `ROBOTELOS_ENGINE_OWNER` | host name and process id | names the process in a run's claim |
| `ROBOTELOS_ENGINE_LEASE`, `ROBOTELOS_ENGINE_POLL` | `75s`, `100ms` | how long a claim lasts without a heartbeat, how often the engine looks for work. The lease must be at least `75s`: one model call of a run is limited to 60 s, and the claim must outlast it by 15 s |
| `ROBOTELOS_ENGINE_HTTP_ADDR` | off | serves only `GET /healthz` and `GET /readyz`, for the kubelet; need not be loopback. `/healthz` is 503 when the work loop has stopped or the current pass runs longer than the pass limit (a pass that fails has ended, so a database outage keeps it 200); `/readyz` is 503 as soon as the engine is asked to stop, and when the engine or application database does not answer or the schema is too old. The model is not checked |
| `ROBOTELOS_ENGINE_SHUTDOWN_RUN_TIMEOUT` | `10s` | after the stop signal, how long the pass in flight may run; an answer that arrived is still recorded for half of it. Together with the release bound it bounds the wait for the work loop; on expiry `engine run` is logged, the pools, bus, store and providers stay open for the pass, and the process exits 1. At least `100ms` |
| `ROBOTELOS_ENGINE_SHUTDOWN_RELEASE_TIMEOUT` | `5s` | giving the claim of that pass back. At least `100ms` |
| `ROBOTELOS_ENGINE_SHUTDOWN_HEALTH_TIMEOUT` | `5s` | the Shutdown of the health listener. At least `100ms` |
| `ROBOTELOS_ENGINE_SHUTDOWN_PROGRESS_TIMEOUT` | `20s` | at shutdown, how long the engine waits for live progress lines still in flight; then they are cancelled and the stop goes on (logged, exit 0). At least `100ms`; may be set in the engine's configuration file |
| `ROBOTELOS_ENGINE_SHUTDOWN_CLOSE_TIMEOUT` | `5s` | one deadline for all closes at shutdown: the profiler, the progress bus, the conversation store and the providers, then the two database pools (a quarter of the bound is kept for the pools). A close that does not end in time is logged by name and the process exits 1. At least `100ms`; may be set in the engine's configuration file |
| `ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS` | `60` | the pod's `terminationGracePeriodSeconds`. The engine refuses to start (exit 2) when run + release + health + progress + close + `ROBOTELOS_DATAPLANE_SHUTDOWN_TELEMETRY_TIMEOUT` + a fixed 10 s margin exceed it; the defaults need 60 of 60 s |
| `ROBOTELOS_ENGINE_PASS_LIMIT` | the larger of `30m` and ten times `ROBOTELOS_MODELS_TIMEOUT` | how long one pass of the work loop may run before `/healthz` fails |
| `ROBOTELOS_ENGINE_WORKERS` | `4`, and `1` with Ollama | how many runs one engine works on side by side, 1 to 32, so that a slow provider holds up its own run only. Each worker adds up to six database connections (four of the engine login, two of the application login) and may have a model call of its own under way. Ollama answers one request at a time by default, so waiting there would use up the model timeout |
| `ROBOTELOS_ENGINE_NOTIFY_CHANNELS` | off | the channels the notifier serves and the kind of adapter of each, as `channel=kind` separated by commas (for example `push=simulated,whatsapp=simulated`). The engine then plans a notification for every report that a person who is not connected should see. It decides each one by the destination's quiet hours, limits, read state and open questions (ADR 0053). A destination of a channel not listed is refused. The only kind so far is `simulated`: it logs the delivery with the address masked and reaches nobody, and it needs `ROBOTELOS_ENGINE_ENVIRONMENT` `local` or `dev`. It remembers what it sent only within its process, so run one engine with it. Real kinds come with robotelos/robotelos#862. For now, destinations are rows of `robotelos_notification_destinations` |
| `ROBOTELOS_ENGINE_NOTIFY_INTERVAL` | `5s` | how often the notifier takes the notifications that are due (at least `50ms`). A full batch is followed at once by the next, and failing ticks back off up to one minute. At shutdown, the tick in flight ends before the conversation store closes, within the close deadline |
| `ROBOTELOS_ENGINE_KEEP_THINGS` | `false` | keeps what a capability made (a reservation, a ride, a reminder) as a thing with an identity, in `robotelos_things` and `robotelos_facts` (ADR 0059). How long things are kept and how they are erased is not decided, so it is for simulated data: it needs `ROBOTELOS_ENGINE_ENVIRONMENT` `local` or `dev` |
| `ROBOTELOS_ENGINE_TRUST_REFERENCES` | `false` | when the person orders something for a thing they already have ("a taxi to the dinner"), stores the thing that the model picked without asking. Off, the person confirms each pick. Switch it on only for a model that met the bar of `robotelos-eval refer`. Needs `ROBOTELOS_ENGINE_KEEP_THINGS` |
| `ROBOTELOS_ENGINE_TERMS` | `false` | gives the question which earlier thing is meant the reviewed terms of its types: what a reservation is, which words people use for it, how it belongs to other types (ADR 0062). Off, the prompt says it itself. Switch it on only for a model whose answers are no worse with it (`robotelos-eval refer --terms related --baseline <report without terms>`). Needs `ROBOTELOS_ENGINE_KEEP_THINGS` |
| `ROBOTELOS_ENGINE_DIAG_ADDR` | off | serves the Go profiler (pprof); a loopback address only, because a profile holds memory and stacks |

Both roles may run in one process (`ROBOTELOS_DATAPLANE_ROLES=gateway,engine`); they still talk only through
the database. The engine refuses to start on a database older than the code needs.

## The intake role

`ROBOTELOS_DATAPLANE_ROLES=intake` runs the fleet's own credential intake (docs/architecture/design-secrets.md, section 4; issue 181). It serves
`POST /v1/intake` on its own listener: `Authorization: Bearer <grant>`, `Content-Type: application/octet-stream` or `text/plain`, the raw value as the
body (at most 64 KiB). The grant is the control plane's signed single-use grant; account, environment, secret and version come only from it. The
answer is `{"has_credential":true,"version_id":"..."}`. The listener is plain HTTP; CORS and rate limits are not part of this role.
The Helm chart `robotelos-data` runs it with `intake.enabled` (off by default, development only, needs `releaseStore.dev`): a
Deployment, a ClusterIP Service, an Ingress with TLS on `/v1/intake` and a network rule that admits only the ingress controller.
Its ingress defaults are for Traefik on a local kind cluster, where the intake ran once on 2026-12-11 (no reviewer's acceptance).
See "The fleet's credential intake" in `deploy/helm/README.md` (issue robotelos/robotelos#181). Elsewhere, run it with the
settings below.

| Variable | Default | Meaning |
|---|---|---|
| `ROBOTELOS_INTAKE_JWKS_URL` | required | the control plane's published keys, an absolute http or https URL |
| `ROBOTELOS_INTAKE_FLEET_ID` | required | this fleet's id (UUID); a grant for another fleet is refused |
| `ROBOTELOS_INTAKE_FLEET_CLASS` | required | `prod` (serves environment prod) or `nonprod` (serves dev and stg); a grant for an environment of the other class is refused |
| `ROBOTELOS_INTAKE_ISSUER` | required | the issuer of the control plane's grants: the control plane's `ROBOTELOS_WEB_PROTOCOL_JWT_ISSUER`, or `robotelos-web` when that is unset (the code default, `runtime/internal/domain/intakegrant`). The Helm chart `robotelos-control` sets `robotelos-control`, so an intake beside a Helm control plane sets `ROBOTELOS_INTAKE_ISSUER=robotelos-control` |
| `ROBOTELOS_INTAKE_DATABASE_URL` | required | a login that is a member of `robotelos_secret_intake` (INSERT only on `fleet_secret_versions`, SELECT only on `fleet_secret_revocations`). Never an owner or a superuser: row-level security would not apply. The login role itself is created by the deployment, not by a migration |
| `ROBOTELOS_INTAKE_KEY_FILE` | required | the base64 master key of the development file key provider; the process refuses to start unless `ROBOTELOS_ENVIRONMENT` is `development` or `test` |
| `ROBOTELOS_INTAKE_ADDR` | required | the listener, `host:port` |

`ROBOTELOS_ENVIRONMENT` (development, test, production) is the process's environment. It is not the secret environment (dev, stg, prod) of a grant.
The role refuses to start and names every missing or bad setting.
