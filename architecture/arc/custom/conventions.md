# Project conventions

Rules of this wiki that a method sync never overwrites. They add to `AGENTS.md`.

## The robotelos repository is the authority

The documents in the robotelos repository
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

## A captured original is never edited

The files in `raw/ingested/` are the evidence of the requirements. The source
record of each one holds its path (`origin`) and its hash (`sha256`).
`robotelos-arc lint` fails when an original differs from its hash, when it is
missing, and when a file has no source record. A new version of a document is a
new source.

`custom/mirror-sources.json` names, for the sources copied from robotelos files
until 2026-12-29, the commit of each file. It is evidence and is not extended:
the specification and those files now share one repository and its history.

All other files of this folder are edited like any other file of the repository.
