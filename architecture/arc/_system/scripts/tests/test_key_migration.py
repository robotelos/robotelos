"""migrate-keys: page keys of metamodel 0.6 (meta#140)."""
import sys
import tempfile
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import key_migration as km  # noqa: E402

GOAL = """---
id: GOAL-001
type: goal
stereotype: vision
short_title: The roof
tile_claim: One short line
---

# Vision

short_title: in the body stays as it is.
"""
STAKEHOLDER = """---
id: STK-001
type: stakeholder
context_role:
---

# Someone
"""
STEREOTYPE = """---
type: metamodel
construct: stereotype
name: kanban
extends: functional-requirement
fields:
  - {name: short_title, kind: scalar, doc: "a label"}
levels: [card]
implementable_levels: [card]
delivery_states: [implemented]
---

# Stereotype: kanban
"""


def _project(root: Path) -> None:
    (root / "_system").mkdir()
    (root / "_system" / "wiki.yaml").write_text('system_name: "X"\ndashboard_version: "0.22.0"  # quoted\n', encoding="utf-8")
    for rel, text in (("wiki/goals/GOAL-001-roof.md", GOAL), ("wiki/stakeholders/STK-001-someone.md", STAKEHOLDER),
                      ("custom/stereotypes/stereotype.functional-requirement.kanban.md", STEREOTYPE)):
        (root / rel).parent.mkdir(parents=True, exist_ok=True)
        (root / rel).write_text(text, encoding="utf-8")


def test_migrate_renames_drops_reports_and_pins():
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        _project(root)
        assert len(km.reasons(root)) == 2
        notes = km.migrate(root, log=lambda *_: None)
        goal = (root / "wiki/goals/GOAL-001-roof.md").read_text(encoding="utf-8")
        assert "short-title: The roof\n" in goal and "tile_claim" not in goal
        assert "short_title: in the body stays as it is." in goal
        assert "context-role:\n" in (root / "wiki/stakeholders/STK-001-someone.md").read_text(encoding="utf-8")
        st = (root / "custom/stereotypes/stereotype.functional-requirement.kanban.md").read_text(encoding="utf-8")
        assert "implementable-levels: [card]" in st and "delivery-states: [implemented]" in st
        assert "{name: short-title," in st
        assert notes == ["wiki/goals/GOAL-001-roof.md: removed tile_claim: One short line"]
        assert 'dashboard_version: "0.23.0"  # quoted' in (root / "_system/wiki.yaml").read_text(encoding="utf-8")
        assert km.reasons(root) == []


def test_an_empty_removed_key_is_no_note():
    text, dropped = km.migrate_text("---\nid: GOAL-002\ntile_claim:\n---\n\n# x\n", km.PAGE_KEYS)
    assert text == "---\nid: GOAL-002\n---\n\n# x\n" and dropped == []


if __name__ == "__main__":
    test_migrate_renames_drops_reports_and_pins()
    test_an_empty_removed_key_is_no_note()
    print("ok")
