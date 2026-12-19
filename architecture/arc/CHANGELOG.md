# Changelog

What changed in the Robotelos requirements wiki: its conventions, its setup and each
sync of the method. Changes to requirements are in the git history.
Changes to the method itself are in the changelog of the Systems42 repository
this wiki was created from (tmpl @ 1efe6da).

Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

### Added

- `custom/mirror-sources.json`: the robotelos commit, its date and the verification of every mirror page (DR-001 to DR-044) and of the sources SRC-001, SRC-002, SRC-004, SRC-005 and SRC-006; SRC-007 is listed as untracked. SRC-003, SRC-008 and SRC-009 are listed as having no origin file. ADRs 0043 to 0047 and 0049 are known gaps.
- `custom/mirror_drift.py` and its tests: a read-only check that reports origin files changed on robotelos main since the recorded commit, ADRs without a mirror page, source records not classified in the registry, decision pages without a Mirrors line or registry entry, and registry entries that no longer hold; `--offline` checks the registry against the wiki without robotelos.
- `.github/workflows/mirror-drift.yml`: runs the check weekly and on demand, and its unit tests and the offline registry check on pull requests that touch the script, its tests or the registry.
- `custom/conventions.md`: every capture or resync from robotelos records its commit in the registry; every source record and decision page is classified or registered in the same pull request.
