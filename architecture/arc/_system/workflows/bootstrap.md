# Workflow: Bootstrap

Turn a naked vault into a working one in the first 30 minutes of a workshop.
Run this once, at the very start, before there is any real source to capture.

## Not grill-gated

`capture.md`'s grill gate applies to **capturing sources** — it stress-tests new
material against a wiki that already has some shared vocabulary to push against.
A cold-start vault has none yet. Gating the very first page behind a grilling
pass would stall the workshop before it began, so bootstrap **skips the gate**.
Grilling resumes as normal from the first real `capture.md` run onward.

## Steps

1. **Name the system.** The vault ships named `Systems42` — this starter's own name.
   Ask the group for a working name for *their* system and a one-line tagline,
   then **replace** `system_name:` and fill in `tagline:` in `_system/wiki.yaml`.
   The dashboard reads this file live — the group sees the re-brand on its next
   refresh, no restart needed. (The shipped mark is Systems42's own and stays;
   only the wordmark changes. When the group has its own mark, put it in a
   brand folder and name it in `brand:` in `_system/wiki.yaml`.)
2. **Confirm the project language.** Ask which language the group will
   capture requirements in. `new` wrote `language: en` into
   `_system/wiki.yaml` unless told otherwise; set it to their language's
   two-letter code (ISO 639-1) and record the choice as a Constraint
   (`CON-NNN`, organizational) that names the setting. Every page from here on
   is written in that language (the **Language** convention in `AGENTS.md`),
   from the templates in `_system/templates/<language>/`, or the English ones
   where the product ships none.
3. **Capture the vision as `GOAL-001`.** Create it with
   `go run ./cmd/robotelos-arc spec draft --type goal --stereotype vision --title "…" --write`, following the Geoffrey Moore frame: *for [target group]
   who [need], [system] is a [category] that [key benefit]*. This is the one
   goal page with no `parent:`; every objective captured later points at it.
4. **Capture the first domain terms.** Ask the group: "what's a word you've
   already disagreed about?" Write a `DT-NNN` page per term with
   `go run ./cmd/robotelos-arc spec draft --type domain-term --title "…" --write`, even if `agreed: false` for now — a contested
   definition captured is worth more than a polished one deferred.
5. **Capture the first stakeholder.** At least one `STK-NNN`, created with
   `go run ./cmd/robotelos-arc spec draft --type stakeholder --title "…" --write` — whoever is in the room, or whoever they most
   often argue on behalf of.
6. **Update the bookkeeping.** Add every page created above to
   `_system/index.md` under its type heading, and commit them as
   `Bootstrap: <system name> (GOAL-001, …)`.
7. **Hand off to `capture.md`.** Once the vault has a name, a vision, a handful
   of terms, and a stakeholder, bootstrap is done. Point the group at their
   first real source — a live interview, a dropped-in document, or, if nothing
   is ready yet, `raw/examples/interview-notes-example.md` — and proceed with
   the normal, grill-gated capture workflow.

## Quality bar
Bootstrap is complete when `_system/wiki.yaml` names the group's own system
(not the shipped `Systems42`), `GOAL-001` exists
and reads as a vision (not yet as a SMART objective — that comes later),
at least one domain term and one stakeholder exist, and `_system/index.md`
lists all of it. If any of those five are still missing, the
group is not ready to capture.
