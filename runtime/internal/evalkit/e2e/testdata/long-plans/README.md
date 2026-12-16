# Long plans (M2 of `docs/architecture/design-long-plans.md`)

A measurement, not a gate. These specs live outside `testdata/specs/` on purpose: `runtime/dataplane/e2e_integration_test.go` runs every spec there, and these need a live model and a sandbox that refuses on request.

| Directory | Specs | Sandbox setting (`ROBOTELOS_SANDBOX_REFUSE`) |
|---|---|---|
| `base/` | `long-evening` (base request), `long-evening-split-answers` (variant c, one time per message) | unset |
| `refuse-table/` | `long-evening-table-refused` | `restaurant.reserve:time=19:00` |
| `refuse-first-taxi/` | `long-evening-first-taxi-refused` | `taxi.book:time=18:30` |

The sandbox serves only `restaurant.reserve` and `taxi.book`; the reminder is judged by `state_equals` through `--inspect-url`. `expected_effects` counts effects per capability, so the two taxis are one expectation with `count: 2` and the common date; no verdict reads their two times. Each run of a spec with `expected_effects` lists in the report, under `effects`, the provider effects it owns: capability, input (so the taxi times) and the provider's `applied_at`. The list is in `applied_at` order when every entry has one, and otherwise in the provider's order, which is by capability and key and says nothing about which came first. It is report-only: it changes no verdict and no baseline, and it carries no result, trace or idempotency key.

## Open limits of M2

- `reminder.create` is not served by the sandbox, and the inspect endpoint returns counts only, so the reminder's time and its position among the effects cannot come from the `effects` list.
- The order of the effects (the edges of the plan) is not judged; `applied_at` only shows it in the report.
- `long-evening-split-answers` assumes the agent asks one question per message.
- On a provider shared by runs, an effect that names no conversation counts for a run when it was not there before the run; such a foreign effect can then appear in that run's `effects` list.

## Needs

- Docker (PostgreSQL), Ollama with `qwen3:8b`.
- `robotelos` built with `-tags devtools` (only that build carries the sandbox and reads `ROBOTELOS_SANDBOX_REFUSE`), and `robotelos-data-plane` and `robotelos-migrate` of the same version next to it or on `PATH`.
- `robotelos dev up` registers the context `dev` and makes it current in `~/.robotelos`; its token is in `~/.robotelos/dev/token`.

## Commands (bash, repository root)

```bash
go build -tags devtools -o dist/robotelos ./cmd/robotelos
go build -o dist/robotelos-data-plane ./cmd/robotelos-data-plane
go build -o dist/robotelos-migrate ./cmd/robotelos-migrate

# One stack per setting: unset for base/, then restaurant.reserve:time=19:00, then taxi.book:time=18:30.
export ROBOTELOS_SANDBOX_REFUSE=""            # or the setting of the directory
ROBOTELOS_GATEWAY_AGENT=goal \
ROBOTELOS_MODELS_OLLAMA_URL=http://127.0.0.1:11434 \
ROBOTELOS_MODELS_PLANNER=qwen3:8b ROBOTELOS_MODELS_INTERPRETER=qwen3:8b ROBOTELOS_MODELS_NARRATOR=qwen3:8b \
  dist/robotelos dev up --http 127.0.0.1:8787 --grpc off --sandbox 127.0.0.1:8793

# In a second shell, for the directory that matches the stack:
export E2E_TOKEN="$(cat ~/.robotelos/dev/token)"
go run ./runtime/cmd/robotelos-e2e --url http://127.0.0.1:8787 --agent concierge --token-env E2E_TOKEN \
  --specs runtime/internal/evalkit/e2e/testdata/long-plans/base \
  --inspect-url http://127.0.0.1:8787 --effects-url http://127.0.0.1:8793 \
  --profile live --k 5 --quiet 15s --out long-plans-base.json

dist/robotelos dev down
```

A setting that cannot be read (`capability:field=value`, `;` between rules, only `restaurant.reserve` and `taxi.book`) stops `dev up`. Text values match without regard to case, numbers by their JSON text; the order of calls plays no part.
