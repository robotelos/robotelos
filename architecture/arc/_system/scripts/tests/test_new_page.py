"""`_system/scripts/new-page.py` (DR-044): every type, stereotype and level
assembles into a page whose frontmatter parses and carries only the keys the
metamodel allows, with no template markers left. No pytest dependency.

Run from the repository root:
    python3 _system/scripts/tests/test_new_page.py
"""
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

import yaml

REPO = Path(__file__).resolve().parents[3]
SCRIPT = REPO / "_system" / "scripts" / "new-page.py"
sys.path.insert(0, str(REPO / "_system" / "scripts"))
import metamodel as mm  # noqa: E402


def new_page(*args, root: Path = REPO) -> subprocess.CompletedProcess:
    return subprocess.run([sys.executable, str(SCRIPT), *args, "--root", str(root)],
                          capture_output=True, text=True)


def _combinations(model: mm.Metamodel):
    for type_name in sorted(model.types):
        field = model.stereotype_field(type_name)
        stereotypes = model.stereotype_values(type_name) if field else []
        if not field or not field.get("required"):
            stereotypes = [""] + stereotypes
        for st in stereotypes:
            levels = [str(x) for x in (model.stereotypes.get((type_name, st)) or {}).get("levels") or []]
            for level in levels or [""]:
                yield type_name, st, level


def test_every_combination_assembles():
    model = mm.Metamodel(REPO)
    seen = 0
    for type_name, st, level in _combinations(model):
        prefix = model.types[type_name]["prefix"]
        args = [type_name, "--title", "A page", "--id", f"{prefix}-999", "--stdout"]
        args += ["--stereotype", st] if st else []
        args += ["--level", level] if level else []
        r = new_page(*args)
        where = f"{type_name}/{st or '-'}/{level or '-'}"
        assert r.returncode == 0, f"{where}: {r.stderr}"
        fm, body = mm.split(r.stdout)
        assert fm, f"{where}: no frontmatter"
        data = yaml.safe_load(fm)
        assert data["id"] == f"{prefix}-999" and data["title"] == "A page", f"{where}: {data}"
        extra = set(data) - model.allowed_keys(type_name, st)
        assert not extra, f"{where}: keys outside the metamodel: {sorted(extra)}"
        if st:
            assert data.get("stereotype") == st, f"{where}: stereotype {data.get('stereotype')}"
        if level:
            assert str(data.get("level")) == level, f"{where}: level {data.get('level')}"
        for marker in ("<!-- super -->", "<!-- levels:", "{{id}}", "{{title}}", "{{date}}"):
            assert marker not in r.stdout, f"{where}: {marker} left on the page"
        seen += 1
    assert seen > 17, seen


def test_level_blocks_follow_the_level():
    def body(level):
        r = new_page("functional-requirement", "--title", "x", "--id", "FR-999", "--stdout",
                     "--stereotype", "agile", "--level", level)
        assert r.returncode == 0, r.stderr
        return r.stdout
    epic, story = body("epic"), body("story")
    assert epic != story
    assert "Acceptance criteria" in story and "Acceptance criteria" not in epic, story


def test_titles_round_trip_through_yaml():
    for title in ("Yes", "No", "123", "null", 'Ship: the "fast" way', "#1 rule", "  padded", "Plain title"):
        r = new_page("constraint", "--title", title, "--id", "CON-999", "--stdout")
        assert r.returncode == 0, r.stderr
        assert yaml.safe_load(mm.split(r.stdout)[0])["title"] == title, (title, r.stdout)
    r = new_page("constraint", "--title", "Plain title", "--id", "CON-999", "--stdout")
    assert "\ntitle: Plain title\n" in r.stdout, r.stdout


def test_an_explicit_id_is_checked():
    r = new_page("constraint", "--title", "x", "--id", "../../escape", "--stdout")
    assert r.returncode == 2 and "CON-NNN" in r.stderr, r.stderr
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        for rel in ("_system/metamodel", "_system/templates"):
            shutil.copytree(REPO / rel, root / rel)
        folder = root / "wiki" / "constraints"
        folder.mkdir(parents=True)
        (folder / "CON-007-old-title.md").write_text("---\nid: CON-007\n---\n", encoding="utf-8")
        r = new_page("constraint", "--title", "New title", "--id", "CON-007", root=root)
        assert r.returncode == 1 and "CON-007-old-title.md" in r.stderr, r.stderr
        assert not (folder / "CON-007-new-title.md").exists()
        # a retired ID, deleted from the folder but known to Git, stays retired
        env = {"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@localhost",
               "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@localhost"}
        git = lambda *a: subprocess.run(["git", "-C", str(root), *a], check=True, capture_output=True,
                                        env={**__import__("os").environ, **env})
        git("init", "-q"); git("add", "-A"); git("commit", "-q", "-m", "c")
        git("rm", "-q", "wiki/constraints/CON-007-old-title.md"); git("commit", "-q", "-m", "retire")
        r = new_page("constraint", "--title", "New title", "--id", "CON-007", root=root)
        assert r.returncode == 1 and "CON-007-old-title.md" in r.stderr, r.stderr
        r = new_page("constraint", "--title", "New title", "--id", "CON-070", root=root)
        assert r.returncode == 0 and (folder / "CON-070-new-title.md").is_file(), r.stderr


def test_a_project_default_applies_to_an_optional_stereotype():
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        for rel in ("_system/metamodel", "_system/templates"):
            shutil.copytree(REPO / rel, root / rel)
        (root / "_system" / "wiki.yaml").write_text(
            "default_stereotypes:\n  domain-term: entity\n", encoding="utf-8")
        r = new_page("domain-term", "--title", "Order", "--id", "DT-999", "--stdout", root=root)
        assert r.returncode == 0, r.stderr
        data = yaml.safe_load(mm.split(r.stdout)[0])
        assert data.get("stereotype") == "entity" and "attributes" in data, data
        r = new_page("domain-term", "--title", "Order", "--id", "DT-999", "--stdout")
        assert not yaml.safe_load(mm.split(r.stdout)[0]).get("stereotype"), r.stdout


def test_a_template_the_language_lacks_falls_back_to_english():
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        for rel in ("_system/metamodel", "_system/templates"):
            shutil.copytree(REPO / rel, root / rel)
        de = root / "_system" / "templates" / "de"
        de.mkdir()
        shutil.copy(REPO / "_system/templates/en/template.functional-requirement.md", de)
        (root / "_system" / "wiki.yaml").write_text("language: de\n", encoding="utf-8")
        r = new_page("functional-requirement", "--title", "x", "--id", "FR-999", "--stdout",
                     "--stereotype", "agile", "--level", "story", root=root)
        assert r.returncode == 0, r.stderr
        assert "Acceptance criteria" in r.stdout, r.stdout


if __name__ == "__main__":
    test_every_combination_assembles()
    test_level_blocks_follow_the_level()
    test_titles_round_trip_through_yaml()
    test_an_explicit_id_is_checked()
    test_a_project_default_applies_to_an_optional_stereotype()
    test_a_template_the_language_lacks_falls_back_to_english()
    print("ALL PASSED")
