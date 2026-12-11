# ADR 0045: Cobra for every command line, no Viper for now

- **Status:** Accepted, 2026-12-11 (the owner agreed in conversation, after the survey below).
- **Implemented:** partly. Every program that parsed flags with the standard `flag` package moved to Cobra (issue #337; pull requests #356, #364, #365, #367, #370, #372, #377), through the shared helper `internal/clikit`; `robotelos-migrate` followed (issue #337). The four servers that take no flags (`robotelos-data-plane`, `robotelos-fleet-agent`, `robotelos-mcp-server`, `voice-gateway`) refuse arguments through `version.ServerMain` instead (issue #337). Not done: the programs listed as still open or not yet read under Consequences, and the follow-ups listed there.
- **Date:** 2026-12-11
- **Scope:** How the command-line programs of this repository parse flags, report usage errors and exit, and whether the repository adopts Viper for layering flags, environment variables and files. Not the configuration of the servers (environment and file, `internal/serviceconfig`), and not the commands of the `robotelos` CLI, which were already Cobra.
- **Depends on:** [ADR 0037](0037-release-versioning-and-publishing.md) (version output through `internal/version`).
- **Evidence:** `go.mod` (Cobra v1.10.2 and pflag are present; Viper is not; `koanf` appears only as an indirect dependency); a read-only survey on 2026-12-10 of where each executable takes its configuration (flags, environment, files), including `internal/serviceconfig`, `runtime/internal/cliconfig`, `runtime/internal/evalkit/e2ecli/runconfig.go` and `protocol/app/loadcmd/connection.go`. Not read in detail: `harness/cmd/harness`, `voice/cmd/*`, `runtime/cmd/{retention,mcpmock}`.

## Context

Eleven programs parsed flags with the standard `flag` package, each with its own help text, error style and exit codes. The `robotelos` CLI already used Cobra. The question was whether to move the rest to Cobra, and whether to add Viper, a library that merges flags, environment variables and config files with its own precedence.

The survey found that the repository already layers configuration where it needs to:

- `internal/serviceconfig` (about 130 lines) reads environment over a YAML file, rejects unknown keys and collects every problem. The control plane, the data-plane roles, the fleet agent and the MCP server use it.
- `robotelos-e2e` and `robotelos-load` have hand-written flag, environment and file merges (run-config JSON; target file). Their rules are specific: a token must not follow a flag URL, and "was this flag given" matters.
- The operator takes Helm arguments only. The scripts, the mock servers and `rotate-epoch` have no configuration beyond flags.
- `AGENTS.md` asks for explicit validation of configuration at startup.

## Decision

1. **Every command-line program uses Cobra through `internal/clikit`.** The helper builds the root command with silent usage and errors, maps errors to exit codes (usage mistakes 2, failures 1, a regression or another documented code through an explicit exit error), prints `name: message` once with a hint to run `--help`, and makes `-h` / `--help` exit 0. A program keeps its documented exit codes; where a tool already used 2 for any error (`robotelos-eval`, `robotelos-e2e`), it keeps that. `clikit` imports no other package of the module, so the `protocol` component can use it; `--version` through `internal/version` stays in the `main` of a program that offers it (`version.HandleFlag`, then Cobra).
   *Note (issue #337):* a server that takes no flags at all and is configured by environment variables (`robotelos-data-plane`, `robotelos-fleet-agent`, `robotelos-mcp-server`, `voice-gateway`) does not use Cobra. Its `main` calls `version.ServerMain` (standard library only): no arguments start the server; exactly `--version` prints the version, 0; exactly `-h` or `--help` prints that the program takes no arguments and where its variables are documented, 0, without starting the server; any other argument is refused with one line on stderr and 2, without starting the server. Reason: a program that only has to refuse arguments should not link Cobra.
2. **Flags use two dashes.** A single-dash long flag is a usage error. Documentation and scripts use the double-dash form.
3. **No Viper now.** The repository does not add `spf13/viper`. Configuration is read explicitly and validated at startup, as `AGENTS.md` requires. Cobra's `Flags().Changed` answers "was this flag given". Where a program layers flag, environment and file, it keeps its own explicit, tested precedence (`internal/serviceconfig`, the run-config of `robotelos-e2e`, the target file of `robotelos-load`).
4. **Revisit Viper when a real need appears.** A need is a program that must merge a config file with environment and flags and cannot use `internal/serviceconfig`. Then this ADR is superseded by a decision that writes down the precedence and tests it (a flag, an environment variable and a file setting the same option).

## Alternatives considered

- **Viper everywhere.** One model for flag, environment and file. Against it: a new dependency with global state and case-insensitive keys; its precedence is harder to read and test than the explicit code the repository already has; it cannot express the cross-field rules of `robotelos-load` and `robotelos-e2e` (a token must not follow a flag URL), so it would replace only the mechanics. Cobra covers "flag was given".
- **Keep the standard `flag` package.** No dependency change, but eleven different help and error styles, no completion, and single-dash flags that scripts and docs relied on inconsistently.
- **urfave/cli or Kong.** Work equally well, but the repository already uses Cobra and pflag; a second framework would add a second convention.

## Consequences

- `go.mod` has no `spf13/viper` entry. A pull request that adds one needs a new decision.
- Behaviour changes were accepted and written into each pull request: `-h` exits 0; stray positional arguments are refused with 2; single-dash long flags are refused; usage errors print one line plus a hint; `robotelos-chat` no longer takes the token as a flag (`ROBOTELOS_TOKEN` or the dev token file).
- Follow-ups, not decided here: one shared policy for parsing booleans from the environment (`ParseBool` in the MCP server, literal `"true"` comparisons in the fleet agent and the voice gateway); one policy for environment prefixes (the `ROBOCOP_` alias, `CONSOLE_`, the unprefixed voice names); the rename of the voice gateway's environment variables to `serviceconfig` (a breaking change, needs its own decision); `dev up --database-url` still takes a secret as a flag; the Helm README mentions a config-file layer that no template uses.
- The four servers on `version.ServerMain` changed behaviour: before, they ignored every argument except an exact `--version`, so `--help` or a typo started the server. Now any other argument refuses the start (exit 2), and `-h` / `--help` exits 0. `voice-gateway` gains `--version`. `voice/Dockerfile` takes `VERSION`, `COMMIT`, `TREE_STATE` and `DATE` build arguments and passes them as `-X` stamps (issue #414); without them the image reports the build-information fallback. The CI job `voice` checks the stamped `--version` line of the binary (`TestVoiceGatewayStamp`, tag `voice_native`) and of an image built with these arguments. No workflow releases the voice gateway image yet, so no published image carries stamps.
- `robotelos-migrate` moved to `clikit` (issue #337): `-h` and `--help` exit 0; a usage or configuration mistake (including a missing `ROBOTELOS_DATABASE_URL`, an unknown chain, an unconfirmed repair; not an invalid name for `new`, which still exits 1) exits 2 with one line on stderr instead of 1 with a JSON line; a failure still exits 1 with one JSON line on stdout; an unknown subcommand is refused and never runs `up`; `status -o` is now `-o` or `--output` (`--o` is gone); with no subcommand the command is still `up` and takes `--dry-run`, but a chain needs `up` before it.
- `robotelos-control-plane` stays off `ServerMain` because it has the `rotate-epoch` subcommand (issue #414): `-h` or `--help` as the only argument now prints its usage (the subcommand and where the environment variables are documented) to stdout and exits 0 instead of 2; `--version` and `rotate-epoch` are unchanged, and any other argument, including `--help` followed by another, is still refused with 2.
- Still open, not changed by the `ServerMain` step: a configuration error exits 2 in `robotelos-data-plane` but 1 in `robotelos-fleet-agent` and `robotelos-mcp-server`.
- Not yet read for flags and exit codes: `harness/cmd/harness`, `voice/cmd/*`.
