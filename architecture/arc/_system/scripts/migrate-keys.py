#!/usr/bin/env python3
"""Migrate a project's page keys to metamodel 0.6 (meta#140).

    python3 _system/scripts/migrate-keys.py <project-dir>
    python3 _system/scripts/migrate-keys.py --check <project-dir>

Run from meta (new-project.sh migrate-keys calls it), after
migrate-stereotypes where a project is still on metamodel 0.4 or older. On
wiki pages and in custom/templates/ and custom/stereotypes/ it

  - renames `short_title` to `short-title` and `context_role` to
    `context-role`;
  - removes `tile_claim`, and prints every value it removed;
  - renames `implementable_levels` and `delivery_states` in a project's own
    stereotypes;
  - pins `dashboard_version` to the first release that reads metamodel 0.6.

The metamodel files themselves need no migration: sync replaces them.
It commits nothing: review the changes with `git status` and `git diff`.
`--check` lists what still needs migrating and exits 1, or exits 0.
"""
from __future__ import annotations

import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import key_migration as km  # noqa: E402


def main(argv: list[str]) -> int:
    check = "--check" in argv
    args = [a for a in argv if a != "--check"]
    if len(args) != 1:
        print(__doc__, file=sys.stderr)
        return 2
    root = Path(args[0]).resolve()
    if not (root / "_system" / "wiki.yaml").is_file():
        print(f"migrate-keys: {root} is not a Systems42 project", file=sys.stderr)
        return 2
    todo = km.reasons(root)
    if check:
        for line in todo:
            print(f"  - {line}")
        return 1 if todo else 0
    if not todo:
        print("Nothing to migrate: the project already uses the keys of metamodel 0.6.")
        return 0
    print(f"Migrating {root} to the keys of metamodel 0.6 (meta#140):")
    try:
        notes = km.migrate(root)
    except SystemExit as e:
        print(f"migrate-keys: {e}", file=sys.stderr)
        return 1
    for note in notes:
        print(f"  note: {note}")
    print("\nDone. Nothing is committed. Review with: git status, git diff;")
    print("then sync, and run python3 _system/scripts/metamodel-lint.py in the project.")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
