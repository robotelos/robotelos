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
- A decision record here mirrors a robotelos ADR and names it; this wiki does
  not take architecture decisions of its own.

Origin: closing round of [[raw/sources/SRC-001-robotelos-prd-2026-12-02]], Q4 (2026-12-08).

## Every mirror names the robotelos commit it derives from

`custom/mirror-sources.json` records, for each mirror page and each source
record copied from robotelos files, the origin file, the full robotelos commit
SHA it was copied from, that commit's date, and how the copy was verified.

- Every capture or resync from robotelos adds or updates its entries in the
  same commit: the last commit on robotelos main that touched the origin file
  at the time of the copy, checked against the copy in `raw/ingested/`. A
  record with only a file name and a date fails the check.
- A decision page is matched to its ADR only by the file name in its
  "Mirrors robotelos" line, never by the ADR number: robotelos has duplicate
  numbers (0019, 0020, 0033, 0034).
- Every file in `raw/sources/` is classified in exactly one list:
  `sources` (a copy of robotelos files, with commits), `untracked_sources`
  (derived from robotelos files, but no commit can be verified) or
  `no_origin_file` (no robotelos file at all, such as GitHub issues; SRC-003,
  SRC-008 and SRC-009), each untracked or no-origin entry with its reason. A
  source that is in no list or in two, or a list entry whose file does not
  exist, fails the check.
- Every page in `wiki/decisions/` mirrors an ADR (see above): every one, not
  only those that already carry the line, must have a "Mirrors robotelos"
  line and a `pages` entry for the same file. A decision page without the
  line fails the check.
- A pull request that adds a file in `raw/sources/` or `wiki/decisions/`
  classifies or registers it in the same pull request. The pull-request job
  does not watch those folders, so an unclassified file shows up only in the
  next weekly run, as drift.
- An ADR without a mirror page goes into `known_gaps` until its page is
  written. The check prints every known gap on each run.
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
