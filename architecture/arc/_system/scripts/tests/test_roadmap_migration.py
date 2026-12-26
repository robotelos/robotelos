"""Roadmap timing and legacy release migration in temporary project copies."""
import subprocess
import sys
import tempfile
from pathlib import Path

import yaml


SCRIPTS = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(SCRIPTS))
import roadmap  # noqa: E402


def project(root: Path) -> None:
    (root / "_system").mkdir()
    (root / "_system/wiki.yaml").write_text("language: en\n", encoding="utf-8")
    (root / "_system/index.md").write_text("# Index\n\n## Roadmap\n\n## Issues\n", encoding="utf-8")
    (root / "wiki/functional-requirements").mkdir(parents=True)
    (root / "wiki/roadmap").mkdir()


def requirement(root: Path, number: int, release: str, *, stereotype="agile", level="story") -> Path:
    path = root / f"wiki/functional-requirements/FR-{number:03d}-example.md"
    path.write_text(f"---\nid: FR-{number:03d}\ntype: functional-requirement\ntitle: example\n"
                    f"stereotype: {stereotype}\nlevel: {level}\nupdated: 2026-10-12\n"
                    f"release: {release}\n---\n\n# Example\n\nrelease: example prose\n", encoding="utf-8")
    return path


def existing_release(root: Path, number: int, key: str) -> Path:
    path = root / f"wiki/roadmap/RDM-{number:03d}-existing.md"
    path.write_text(f"---\nid: RDM-{number:03d}\ntype: roadmap-entry\ntitle: Renamed release\n"
                    f"kind: release\nrelease-key: {key}\ntarget-date: 2027-Q2\ntargets: []\n---\n\n# Keep this body\n",
                    encoding="utf-8")
    return path


def run(root: Path, *args: str) -> subprocess.CompletedProcess:
    completed = subprocess.run([sys.executable, str(SCRIPTS / "migrate-roadmap.py"), str(root), *args],
                               capture_output=True, text=True)
    assert "Traceback" not in completed.stderr, completed.stderr
    return completed


def snapshot(root: Path) -> dict[Path, bytes]:
    return {path.relative_to(root): path.read_bytes() for path in root.rglob("*") if path.is_file()}


def test_sorted_mixed_precision_and_invalid_dates():
    timing = [None, "2027-05", "2027-Q2", "2028", "2027-06-30", "2026-12-31"]
    assert sorted(timing, key=roadmap.order_key) == ["2026-12-31", "2027-Q2", "2027-05", "2027-06-30", "2028", None]
    for bad in ("2027-Q5", "2027-02-29", "2027-04-00", "2027-00", True):
        try:
            roadmap.order_key(bad)
        except ValueError:
            continue
        raise AssertionError(f"Accepted invalid timing: {bad!r}")


def test_cockburn_headings_accept_trailing_space():
    body = "## Main flow \r\n\r\n1. Place an order.\r\n\r\n## Extensions  \r\n- *1a.* Out of stock.\r\n"
    assert roadmap.use_case_slices(body) == {"main", "1a"}


def test_exact_migration_and_retry_keep_existing_entries_and_requirement_text():
    with tempfile.TemporaryDirectory() as temp:
        root = Path(temp)
        project(root)
        existing = existing_release(root, 4, "v1.0")
        first = requirement(root, 1, "v1.0")
        second = requirement(root, 2, "01.0", stereotype="ears", level="requirement")
        third = requirement(root, 3, "backlog", level="feature")
        fourth = requirement(root, 4, "null")
        before = snapshot(root)
        check = run(root, "--check")
        assert check.returncode == 1 and "FR-001-example.md" in check.stdout
        preview = run(root, "--preview")
        assert preview.returncode == 0, preview.stderr
        assert "RDM-005-01-0.md" in preview.stdout and snapshot(root) == before
        result = run(root)
        assert result.returncode == 0, result.stderr

        migrated = roadmap.load_page(existing.read_text(encoding="utf-8"))
        assert migrated.fields["title"] == "Renamed release" and migrated.fields["target-date"] == "2027-Q2"
        assert migrated.fields["targets"] == [{"to": "[[FR-001-example]]"}]
        assert migrated.body.strip() == "# Keep this body"
        new_page = root / "wiki/roadmap/RDM-005-01-0.md"
        assert new_page.is_file()
        new = roadmap.load_page(new_page.read_text(encoding="utf-8")).fields
        assert new["release-key"] == "01.0" and new["status"] == "draft"
        assert new["targets"] == [{"to": "[[FR-002-example]]"}]
        assert new["responsible"] is None and new["target-date"] is None
        assert "RDM-005" in (root / "_system/index.md").read_text(encoding="utf-8")
        for path in (first, second, third, fourth):
            page = roadmap.load_page(path.read_text(encoding="utf-8"))
            assert "release" not in page.fields and "release: example prose" in page.body
            assert str(page.fields["updated"]) == "2026-10-12"
        after = snapshot(root)
        assert run(root, "--check").returncode == 0
        assert run(root).returncode == 0 and snapshot(root) == after


def test_ambiguous_or_ineligible_legacy_assignments_stop_before_writing():
    with tempfile.TemporaryDirectory() as temp:
        root = Path(temp)
        project(root)
        requirement(root, 1, "v1.0")
        blocker = requirement(root, 2, "v1.0", level="epic")
        first = snapshot(root)
        result = run(root)
        assert result.returncode == 2 and "FR-002-example" in result.stderr
        assert snapshot(root) == first
        blocker.unlink()
        existing_release(root, 2, "v1.0")
        existing_release(root, 3, "v1.0")
        before = snapshot(root)
        result = run(root)
        assert result.returncode == 2 and "ambiguous release-key 'v1.0'" in result.stderr
        assert snapshot(root) == before


def test_legacy_value_removal_preserves_its_exact_yaml_spelling():
    scalar, text = roadmap.remove_legacy_release("---\nrelease: 2027-06-30 # legacy case\nstatus: draft\n---\n\nrelease: prose\n")
    assert scalar == "2027-06-30" and text == "---\nstatus: draft\n---\n\nrelease: prose\n"
    assert yaml.safe_load(roadmap.remove_legacy_release("---\nstatus: draft\nrelease: 0.1\n---\n")[1].split("---")[1]) == {"status": "draft"}


def test_invalid_existing_slice_is_reported_before_serializing_targets():
    with tempfile.TemporaryDirectory() as temp:
        root = Path(temp)
        project(root)
        requirement(root, 1, "v1.0")
        requirement(root, 2, "unscheduled")
        release = existing_release(root, 1, "v1.0")
        text = release.read_text(encoding="utf-8").replace(
            "targets: []", 'targets: [{to: "[[FR-002-example]]", slice: 2027-06-30}]')
        release.write_text(text, encoding="utf-8")
        before = snapshot(root)
        result = run(root)
        assert result.returncode == 2, result.stderr
        assert "RDM-001-existing.md: slice must be a name" in result.stderr, result.stderr
        assert snapshot(root) == before


def test_removing_legacy_release_keeps_other_frontmatter_parseable():
    with tempfile.TemporaryDirectory() as temp:
        root = Path(temp)
        project(root)
        page = requirement(root, 1, "&legacy v1.0")
        text = page.read_text(encoding="utf-8")
        page.write_text(text.replace("release: &legacy v1.0\n", "release: &legacy v1.0\ntags: [*legacy]\n"),
                        encoding="utf-8")
        before = snapshot(root)
        result = run(root)
        assert result.returncode == 2, result.stdout
        assert "FR-001-example.md: removing release would leave invalid frontmatter" in result.stderr, result.stderr
        assert "undefined alias" in result.stderr
        assert snapshot(root) == before


if __name__ == "__main__":
    test_sorted_mixed_precision_and_invalid_dates()
    test_cockburn_headings_accept_trailing_space()
    test_exact_migration_and_retry_keep_existing_entries_and_requirement_text()
    test_ambiguous_or_ineligible_legacy_assignments_stop_before_writing()
    test_legacy_value_removal_preserves_its_exact_yaml_spelling()
    test_invalid_existing_slice_is_reported_before_serializing_targets()
    test_removing_legacy_release_keeps_other_frontmatter_parseable()
    print("ALL PASSED")
