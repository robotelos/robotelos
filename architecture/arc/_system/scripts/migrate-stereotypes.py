#!/usr/bin/env python3
"""Migrate a project to types and stereotypes (DR-044, metamodel 0.5).

    python3 _system/scripts/migrate-stereotypes.py <project-dir>
    python3 _system/scripts/migrate-stereotypes.py --check <project-dir>

Run from meta (new-project.sh migrate-stereotypes calls it), after
migrate-requirements where a project still has pages from before DR-038. It

  - renames `notation:` to `stereotype:` on every functional requirement;
  - removes empty keys that belong neither to a page's type nor to its
    stereotype, such as `metric:` on a vision;
  - replaces `default_notation` in wiki.yaml with `default_stereotypes:`;
  - rewrites links to metamodel files under their old names, and to
    `_templates/`;
  - deletes `_templates/`, the old metamodel files and notation READMEs,
    but first stops if git could not bring one of them back.

It stops before any change if the project has its own notations in
custom/notations/ or _system/notations/: no project had one, so they are
not carried over; create them as stereotypes by hand.
  - pins `dashboard_version` to the first release that reads the new layout.

It commits nothing: review the changes with `git status` and `git diff`.
`--check` lists what still needs migrating and exits 1, or exits 0.
Requires PyYAML.
"""
from __future__ import annotations

import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import stereotype_migration as sm  # noqa: E402

PRODUCT_ROOT = Path(__file__).resolve().parents[2]


def main(argv: list[str]) -> int:
    check = "--check" in argv
    args = [a for a in argv if a != "--check"]
    if len(args) != 1:
        print(__doc__, file=sys.stderr)
        return 2
    root = Path(args[0]).resolve()
    if not (root / "_system" / "wiki.yaml").is_file():
        print(f"migrate-stereotypes: {root} is not a Systems42 project", file=sys.stderr)
        return 2
    todo = sm.reasons(root)
    if check:
        for line in todo:
            print(f"  - {line}")
        return 1 if todo else 0
    if not todo:
        print("Nothing to migrate: the project already uses types and stereotypes.")
        return 0
    if sm.yaml is None:
        print("migrate-stereotypes: the migration needs PyYAML: pip install pyyaml", file=sys.stderr)
        return 2
    print(f"Migrating {root} to types and stereotypes (DR-044):")
    try:
        notes = sm.migrate(root, PRODUCT_ROOT)
    except RuntimeError as e:
        print(f"migrate-stereotypes: {e}", file=sys.stderr)
        return 1
    except SystemExit as e:
        print(f"migrate-stereotypes: {e}", file=sys.stderr)
        return 1
    for note in notes:
        print(f"  note: {note}")
    print("\nDone. Nothing is committed. Review with: git status, git diff;")
    print("then sync, and run python3 _system/scripts/metamodel-lint.py in the project.")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
