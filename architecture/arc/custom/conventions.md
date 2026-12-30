# Project conventions

Rules of this wiki that a method sync never overwrites. They add to `AGENTS.md`.

## The robotelos repository is the authority

During the Systems42 trial, the documents in the robotelos repository
(`docs/PRD.md`, `docs/adr/`, `docs/architecture/`) are the authority. This wiki
is a derived view of them.

- When a wiki page and a robotelos document disagree, the robotelos document
  wins. Raise an Issue on the wiki page, not a decision record.
- When two robotelos documents disagree with each other, ask the human, and
  propose a docs fix in robotelos. Accepted ADRs outrank the PRD where the PRD
  carries an older wording.
- This wiki does not take architecture decisions of its own, and it holds no
  copy of one. The text of a decision exists only in its ADR in `docs/adr/`.

## Each ADR has one entry in `wiki/decisions/`

An entry holds what the ADR cannot: the stable ID (`DR-NNN`) and the links to
requirements and other pages. Below its title it has one line, which names the
ADR. The site generates the page of the decision from the ADR.

- Create the entry in the same pull request as the ADR:
  `go run ./cmd/robotelos-arc spec decision docs/adr/<file> --write`. Add links
  with `--link drivers=FR-001`.
- An ADR has the section `## In short` before all others. It states the
  problem, the options and the decision in plain words, so that a reader needs
  neither the code nor another ADR. The page of the decision starts with it.
- `robotelos-arc lint` fails for an ADR without an entry or without that
  section, for an entry without its ADR, and for an entry with more text.
- An entry names its ADR by the file name, never by the number alone: the
  numbers 0019, 0020, 0033 and 0034 exist twice.
- `_system/index.md` does not list the decisions. The site does.

Origin: closing round of [[raw/sources/SRC-001-robotelos-prd-2026-12-02]], Q4 (2026-12-08).

## Every mirror names the robotelos commit it derives from

`custom/mirror-sources.json` records, for each source record copied from
robotelos files, the origin file, the full robotelos commit SHA it was copied
from, that commit's date, and how the copy was verified.

- Every capture or resync from robotelos adds or updates its entries in the
  same commit: the last commit on robotelos main that touched the origin file
  at the time of the copy, checked against the copy in `raw/ingested/`. A
  record with only a file name and a date fails the check.
- Every file in `raw/sources/` is classified in exactly one list:
  `sources` (a copy of robotelos files, with commits), `untracked_sources`
  (derived from robotelos files, but no commit can be verified) or
  `no_origin_file` (no robotelos file at all, such as GitHub issues; SRC-003,
  SRC-008 and SRC-009), each untracked or no-origin entry with its reason. A
  source that is in no list or in two, or a list entry whose file does not
  exist, fails the check.
- A pull request that adds a file in `raw/sources/` classifies it in the same
  pull request. The pull-request job does not watch that folder, so an unclassified file shows up only in the
  next weekly run, as drift.
- The check only reports. It changes no page or record.

Run it locally against a full (not shallow) robotelos clone:

```sh
git clone https://github.com/robotelos/robotelos ../robotelos   # or git -C ../robotelos fetch
python3 custom/mirror_drift.py ../robotelos                      # --ref origin/main is the default
python3 custom/mirror_drift.py --offline                         # registry and wiki only, no clone
python3 -m unittest discover -s custom -p 'test_mirror_drift.py'
```

Exit status 0 means no drift (known gaps may be listed), 1 drift, 2 the check
could not run. `--offline` reads no robotelos checkout: it checks the JSON
shape, that every commit is a full 40-digit lower-case SHA, that every commit
date is an ISO 8601 date-time with a UTC offset, the source classification and
the decision pages. It exits 0 for a valid registry and 1 for an invalid one,
and never reports "No drift". The workflow `.github/workflows/mirror-drift.yml`
runs the check weekly and on demand, and the unit tests and the offline check
on pull requests that touch the script, its tests or the registry.
GitHub disables a scheduled workflow after 60 days without activity in the
repository; re-enable it in the Actions tab.

Origin: [robotelos-arc issue 8](https://github.com/robotelos/robotelos-arc/issues/8).
