<!-- SPDX-FileCopyrightText: 2026 Robotelos contributors -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# Repository-local agent skill installation

`robotelos-arc` installs a versioned development skill bundle into the selected
repository checkout. It never writes to a user home directory, downloads a
third-party bundle, runs an installed skill, changes credentials, or mutates
GitHub. The installed files are discoverable instructions; the canonical
bundle remains in `internal/agentinit/bundle` and the manifest records only
profile selection, managed relative paths and content digests.

## Get the tool

`robotelos-arc` is in the archive `robotelos-tools_<version>_<os>_<arch>` of each
release and snapshot, and the installers add it with `--tools` (`-Tools` on
Windows). In a checkout, `go run ./cmd/robotelos-arc` runs the version of that
commit. `issue` and `plan` commands need an authenticated `gh`; `lint` and
`generate` need a checkout that holds `architecture/arc`.

## Supported profiles

| Profile | Skill path | Instruction entry point |
| --- | --- | --- |
| Codex | `.agents/skills/robotelos-issue-workflow/SKILL.md` | `AGENTS.md` |
| Claude Code | `.claude/skills/robotelos-issue-workflow/SKILL.md` | `CLAUDE.md` |
| GitHub Copilot | `.github/skills/robotelos-issue-workflow/SKILL.md` | `.github/copilot-instructions.md` |

Selecting multiple profiles installs one copy at each profile's supported
location. A selected profile is recorded in `.robotelos/agent-skills.json`;
profile selection persists in the checkout. `init --detect` only reports
repository-local candidate entry points and does not infer that an agent is
installed on the current machine.

## Safe updates and recovery

`robotelos-arc init --agent ... --dry-run --json` previews paths and
conflicts. Add `--diff` to that command or to `robotelos-arc skills update
--dry-run` to review the current and proposed managed content. The preview
covers owned skill files, owned marked instruction blocks and manifest
content changes. It omits surrounding instruction text, unowned content,
malformed blocks and current content with invalid UTF-8. The text format
shows changed lines with control characters escaped. In JSON, each previewed
change includes `diff.after` and, when the current managed content is
available, `diff.before`. A manifest preview includes permission repairs and
shows the current content as normalized JSON when it has the current bundle
version.
A proposed change on a conflict is for review only. The installer skips the
entire write operation when preflight reports a conflict.

`init` and `skills update` preflight all managed paths before any write. Skill files are managed by full-file SHA-256. Instruction entry points
use a marked managed block; text outside that block remains user-owned and is
preserved. Existing exact skill files or matching marked blocks require
explicit `--adopt` before the installer claims them.

Updates replace only files whose recorded managed content still matches the
manifest. Drift and partial marker blocks are conflicts with no overwrite.
Mutating operations take a per-checkout `.robotelos/agent-skills.lock`; a
concurrent init, update or remove exits with a retryable conflict. If a process
crashes and leaves the lock directory, first verify no installer is active,
then remove `.robotelos/agent-skills.lock`. A process can stop after replacing
one or more managed files but before committing the manifest. In that case,
do not assume that removing the lock makes a retry safe: keep a copy of the
checkout, inspect `skills status --json` and compare every managed file with
the manifest. Restore the exact previous managed contents from a trusted
checkpoint when available. If no manifest existed, an exact canonical file
may have pre-dated the interrupted install or may have been explicitly
adopted, so do not delete it based on content alone. Review the dry-run and
explicitly adopt known canonical files when appropriate. If the state is
ambiguous, leave it untouched and reconcile it manually before running the
installer again. Each write uses a
same-directory temporary file and rooted rename. Before applying each change,
the installer rereads the target and rejects a changed preflight state. If a
later write fails, only earlier writes from that invocation are rolled back;
rollback checks that each target still has the installer-written content and
mode before restoring it, preserving later user changes and reporting a
conflict otherwise. Rollback errors are returned with the original error. The manifest is written
after the managed files, and a failed manifest write triggers rollback.
Filesystem operations are rooted at the selected checkout; symlinked path
components, non-regular targets and paths outside the checkout are rejected.

`skills status --json` reports missing and modified managed files. `skills
remove` removes only unchanged files owned by the manifest and only its marked
instruction blocks, preserving the surrounding user-authored text and
whitespace. It refuses removal on drift so a user can review or restore their
files first.

`doctor --json` reports installed bundle/profile state, local CLI availability,
and whether `gh` is available and authenticated. It discards `gh auth status`
output; no credential is read into or written by the installer.

## Platform and profile verification

The installer uses repository-relative paths and does not rely on symlinks or
agent executables. Linux tests exercise install, update and removal; Windows
test binaries are cross-compiled in local verification and the PR checks run
the Windows installer workflow. macOS was not run in this verification. The
Codex, Claude Code and Copilot locations are independent profile targets, so
selecting all installs the same skill at each agent's supported repository
location. One real session was observed on 2026-12-29: a Claude Code cloud
session on Linux listed `robotelos-issue-workflow` and loaded `CLAUDE.md` after
`init` had run in its checkout. Codex and Copilot have not been tried in a real
session. The CLI integration
fixture simulates a Codex session handing off to Claude Code. It checks skill
discovery, canonical plan recovery, issue trace lookup, task completion and
acceptance verification without a live agent or GitHub mutation.

## Issue workflow

The installed skill directs contributors and coding agents to the live GitHub
issue and the revision-checked `robotelos-arc plan` commands. A plan comment is
remote planning state; a pushed commit is a separate, remotely accessible code
checkpoint. Neither implies the other. Offline operations stay in the ignored
workspace cache until reconciliation confirms the remote write.

The skill definitions and installer are tested with temporary repository roots
and fake filesystem failures. CI does not require an installed coding agent,
global settings, a GitHub mutation, or network access for installation tests.
