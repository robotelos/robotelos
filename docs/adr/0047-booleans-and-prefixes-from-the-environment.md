# ADR 0047: Reading booleans and prefixes from the environment

- **Status:** Accepted, 2026-12-14 (the owner agreed to the recommendation in conversation).
- **Implemented:** partly. Decision 4 by issue #481. Decision 1 by issue #482: the fleet agent (`ROBOTELOS_FLEET_INSECURE`, `ROBOTELOS_FLEET_PROJECT_POOLS`), the voice gateway (`GATEWAY_INSECURE`, since #483 `ROBOTELOS_VOICE_GATEWAY_INSECURE`), `voice-caller` (`CALLER_INSECURE`) and the four boolean settings of the data plane gateway that were not trimmed (`ROBOTELOS_GATEWAY_ALLOW_UNSAFE_DATABASE_ROLE`, `_INSPECT`, `_A2A`, `_DIAG_ALLOW_REMOTE`); `voice-gateway` and `voice-caller` exit 2 for a configuration error since then. Exception: the console (`CONSOLE_EMBEDDED`, still `== "1"`) does not follow decision 1, because the console is to be removed in a separate change. Decision 5 by issue #483: the voice gateway's fourteen own settings are `ROBOTELOS_VOICE_*` without an alias, an old name still set stops the start (exit 2) and names the new one, and `voice-caller` reads and refuses the eight speech provider names the same way.
- **Date:** 2026-12-14
- **Scope:** How programs of this repository parse a boolean read from the environment (or from the configuration file of `internal/serviceconfig`), and which prefix the names of their settings carry. Not command-line flags ([ADR 0045](0045-cobra-for-command-lines-no-viper-for-now.md)).
- **Depends on:** [ADR 0045](0045-cobra-for-command-lines-no-viper-for-now.md) (exit status 2 for an invalid configuration, decision 5).
- **Evidence:** a read-only survey of the non-test Go code, the Helm charts and the voice scripts on 2026-12-13 (issue #416). Not checked: that `LIVEKIT_URL`, `LIVEKIT_API_KEY` and `LIVEKIT_API_SECRET` follow LiveKit's own convention (assumed).

## In short

**Problem.** Programs read booleans from the environment in four ways, and some ignored a misspelled value silently. Several settings also lacked the prefix `ROBOTELOS_`.

**Options.**

- Leave each program as it is
- One rule for all programs, old names refused at start (chosen)
- Keep the old names as aliases

**Decision.** A boolean is read in one way everywhere, and a value that cannot be read stops the start. Every setting of our own starts with `ROBOTELOS_`. A renamed setting has no alias: a program that still finds the old name does not start and names the new one.

## Context

Booleans are read in four ways:

- `strconv.ParseBool`, where an unrecognised value stops the start: the data plane gateway and engine, the control plane, the MCP server.
- An exact comparison, where an unrecognised value is silently ignored: `ROBOTELOS_FLEET_INSECURE` and `GATEWAY_INSECURE` and `CALLER_INSECURE` (`== "true"`), `ROBOTELOS_FLEET_PROJECT_POOLS` (`== "false"`), `CONSOLE_EMBEDDED` (`== "1"`).
- An `on` / `off` switch that rejects anything else: `BARGE_IN`, `CALLER_RECORDING`.
- A case-insensitive comparison with `"true"`, where anything else is ignored: `OTEL_SDK_DISABLED`.

The survey found no case where a typo switches a security protection off: the silent cases fall back to the safe side. It is still a setting the person believes is on and is not.

The settings of the programs carry `ROBOTELOS_`, except the voice gateway (`GATEWAY_TOKEN`, `GATEWAY_INSECURE`, `LISTEN`, `QUIET_MS`, `BARGE_IN`, `VOICE_PROVIDER`, `STT_*`, `TTS_*` and others), the voice test tools, the MCP mock (`MCP_MOCK_*`), the console (`CONSOLE_*`) and three gateway settings (`ROBOCOP_*`). No Helm chart or Compose file sets the voice gateway's variables, and no workflow releases its image ([ADR 0037](0037-release-versioning-and-publishing.md)).

## Decision

1. **A boolean is parsed with `strconv.ParseBool`.** The accepted spellings are those of `ParseBool`: `1`, `t`, `T`, `TRUE`, `true`, `True` and `0`, `f`, `F`, `FALSE`, `false`, `False`, after surrounding spaces are trimmed. Unset or empty means the documented default. Any other value that does not parse is a configuration error: the program does not start and exits 2.
2. **Exceptions:** `OTEL_SDK_DISABLED` keeps its current parsing, because the name and its meaning belong to OpenTelemetry. A setting that is an `on` / `off` switch keeps those values; it already rejects anything else.
3. **A setting of our own starts with `ROBOTELOS_`.** A name owned by someone else stays: `OTEL_*`, and `LIVEKIT_URL`, `LIVEKIT_API_KEY`, `LIVEKIT_API_SECRET`. `LIVEKIT_PUBLIC_URL` and `LIVEKIT_INFERENCE_URL` are not names LiveKit documents; they are ours and are renamed under decision 5 (owner, 2026-12-15, issue #483).
4. **The three `ROBOCOP_` variables are renamed to `ROBOTELOS_`, without an alias:** `ROBOTELOS_SSE_OWNER`, `ROBOTELOS_SSE_PEER_DOMAIN` and `ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES` (the last also as a key of the configuration file, where the `ROBOCOP_GATEWAY_` prefix is removed). If an old name is still set, the gateway refuses to start and names the new one. The alias therefore ends with the change that renames; no period with both names follows.
5. **The voice gateway's unprefixed settings are renamed to `ROBOTELOS_VOICE_*`, without an alias.** If an old name is still set, the gateway refuses to start and names the new one, so that an old setting is never dropped silently. Settings that already start with `ROBOTELOS_` keep their names.

## Alternatives considered

- **Leave parsing as it is.** No behaviour change, but a typo keeps being ignored in some programs and not in others.
- **Accept the old voice names as aliases for a while.** Breaks nobody at once, but needs precedence rules and a removal step, for a program that is not released.
- **Keep the `ROBOCOP_` names, or keep them as aliases until a date.** Chart users would not break, or would get a transition period, at the price of a second prefix or of precedence rules and a removal step.

## Consequences

- A value such as `ROBOTELOS_FLEET_INSECURE=yes` or `TRUE1`, silently ignored today, stops the start. `TRUE` and `1`, ignored today, take effect: an operator who set them will find the setting active for the first time. The change that implements decision 1 (issue #482) states this for each variable in `operator/README.md`, `voice/README.md`, `deploy/gateway/README.md` and the gateway configuration reference of the website. The voice switches `GATEWAY_INSECURE` and `CALLER_INSECURE` have no loopback check, unlike `ROBOTELOS_FLEET_INSECURE`, so `1` or `TRUE` switches the token off on any address; they are parsed even when a token is set. A value with spaces around it, refused before by the data plane gateway, is accepted.
- The voice rename breaks every existing voice gateway configuration, on purpose and visibly. It touches the gateway, its image, the voice scripts, the voice documentation and the live voice test of the data plane (`runtime/dataplane/live_voice_integration_test.go`, which the CI voice job does not run). The gateway builds only with its native libraries, so CI proves it.
- The `ROBOCOP_` rename breaks a configuration that sets an old name, on purpose and visibly. It touches the gateway, the Helm chart `robotelos-data`, `scripts/helm-check.sh` and two documents. Chart and image must be upgraded together: a new gateway with an old chart refuses to start, and an old gateway with a new chart ignores the new names, so that peer routing is off and the process queue has its default size.
- Not following decision 3 yet, and no rename decided here: the voice test tools (`voice-caller` with `CALLER_*`, `GATEWAY_URL`, `GATEWAY_TOKEN` and `LISTEN`; `voice-fakeinference`), the console (`CONSOLE_*`) and the MCP mock (`MCP_MOCK_*`). Each needs its own decision. `voice-caller` shares `voice/provider` with the gateway, so since issue #483 it reads the speech provider settings under their `ROBOTELOS_VOICE_` names and refuses the old ones.
- Decided in issue #483 (owner, 2026-12-15): `SPEACHES_URL`, `SPEACHES_API_KEY`, `LIVEKIT_PUBLIC_URL` and `LIVEKIT_INFERENCE_URL` are renamed with the others; only `LIVEKIT_URL`, `LIVEKIT_API_KEY` and `LIVEKIT_API_SECRET` stay. Still open: `ROBOTELOS_VOICE_QUIET_MS` (renamed only), a number where junk silently gives the default.
