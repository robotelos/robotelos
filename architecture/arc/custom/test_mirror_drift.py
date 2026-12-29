# SPDX-License-Identifier: Apache-2.0
"""Tests of custom/mirror_drift.py, against throwaway git repositories.

Run: python3 -m unittest discover -s custom -p 'test_mirror_drift.py'
No network: every robotelos repository here is built in a temporary folder.
"""
import contextlib
import hashlib
import io
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))

import mirror_drift  # noqa: E402

GIT_ENV = {
    "GIT_AUTHOR_NAME": "test",
    "GIT_AUTHOR_EMAIL": "test@example.invalid",
    "GIT_COMMITTER_NAME": "test",
    "GIT_COMMITTER_EMAIL": "test@example.invalid",
    "GIT_CONFIG_NOSYSTEM": "1",
}


def git(repo, *args):
    env = dict(os.environ, **GIT_ENV)
    out = subprocess.run(["git", "-C", str(repo), *args], capture_output=True, text=True, env=env)
    if out.returncode:
        raise RuntimeError(f"git {' '.join(args)}: {out.stderr}")
    return out.stdout.strip()


def commit_file(repo, path, text, message):
    target = Path(repo, path)
    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_text(text, encoding="utf-8")
    git(repo, "add", "-A")
    git(repo, "commit", "-q", "-m", message)
    return git(repo, "rev-parse", "HEAD")


def commit_date(repo, sha):
    return git(repo, "show", "-s", "--format=%cI", sha)


def mirrors_line(adr_file):
    number = Path(adr_file).name[:4]
    return (
        f"> follows [[MADR]]. Mirrors robotelos [ADR {number}]"
        f"(https://github.com/robotelos/robotelos/blob/main/{adr_file}); "
        "the ADR is the authority (`custom/conventions.md`).\n"
    )


class Fixture:
    """A robotelos repository and a wiki with a registry."""

    def __init__(self, root):
        self.root = Path(root)
        self.rob = self.root / "robotelos"
        self.wiki = self.root / "wiki-repo"
        self.rob.mkdir()
        self.wiki.mkdir()
        git(self.rob, "init", "-q", "-b", "main")
        self.base = commit_file(self.rob, "docs/adr/0001-first.md", "# 0001\n", "add 0001")
        commit_file(self.rob, "docs/adr/0002-second.md", "# 0002\n", "add 0002")
        commit_file(self.rob, "docs/PRD.md", "# PRD\n", "add PRD")
        self.head = git(self.rob, "rev-parse", "HEAD")
        self.registry = {
            "about": ["test registry"],
            "repository": "https://github.com/robotelos/robotelos",
            "branch": "main",
            "pages": [],
            "sources": [],
            "untracked_sources": [],
            "no_origin_file": [],
            "known_gaps": [],
        }
        self.add_page("DR-001-first", "docs/adr/0001-first.md")
        self.add_page("DR-002-second", "docs/adr/0002-second.md")
        self.add_source("SRC-001-prd", ["docs/PRD.md"])

    def entry(self, file, sha=None):
        sha = sha or git(self.rob, "log", "-1", "--format=%H", "main", "--", file)
        return {
            "file": file,
            "commit": sha,
            "commit_date": commit_date(self.rob, sha),
            "verified": True,
            "verification": "test",
        }

    def add_page(self, name, adr_file, with_entry=True, link=None):
        page = self.wiki / "wiki" / "decisions" / f"{name}.md"
        page.parent.mkdir(parents=True, exist_ok=True)
        page.write_text(f"---\nid: {name[:6]}\n---\n\n{mirrors_line(link or adr_file)}", encoding="utf-8")
        if with_entry:
            e = self.entry(adr_file)
            e["page"] = f"wiki/decisions/{name}.md"
            self.registry["pages"].append(e)

    def add_source(self, name, files):
        src = self.wiki / "raw" / "sources" / f"{name}.md"
        src.parent.mkdir(parents=True, exist_ok=True)
        src.write_text(f"---\nid: {name[:7]}\n---\n", encoding="utf-8")
        self.registry["sources"].append(
            {"source": f"raw/sources/{name}.md", "files": [self.entry(f) for f in files]}
        )

    def write_source(self, name):
        src = self.wiki / "raw" / "sources" / f"{name}.md"
        src.parent.mkdir(parents=True, exist_ok=True)
        src.write_text(f"---\nid: {name[:7]}\n---\n", encoding="utf-8")
        return f"raw/sources/{name}.md"

    def run_offline(self, *extra):
        return self.run(*extra, offline=True)

    def run(self, *extra, ref="main", env=None, offline=False):
        path = self.wiki / "custom" / "mirror-sources.json"
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(json.dumps(self.registry, indent=2), encoding="utf-8")
        out = io.StringIO()
        if offline:
            argv = ["--offline", "--wiki", str(self.wiki), *extra]
        else:
            argv = [str(self.rob), "--wiki", str(self.wiki), "--ref", ref, *extra]
        old = dict(os.environ)
        try:
            os.environ.pop("GITHUB_STEP_SUMMARY", None)
            os.environ.update(env or {})
            with contextlib.redirect_stdout(out):
                code = mirror_drift.main(argv)
        finally:
            os.environ.clear()
            os.environ.update(old)
        return code, out.getvalue()


class MirrorDriftTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.fx = Fixture(self.tmp.name)

    # (a) origin file changed after the recorded commit
    def test_no_drift_exits_zero(self):
        code, out = self.fx.run()
        self.assertEqual(code, 0, out)
        self.assertIn("No drift", out)

    def test_newer_commit_on_origin_file_is_listed(self):
        recorded = self.fx.registry["pages"][0]["commit"]
        commit_file(self.fx.rob, "docs/adr/0001-first.md", "# 0001\namended\n", "amend ADR 0001")
        code, out = self.fx.run()
        self.assertEqual(code, 1, out)
        self.assertIn("docs/adr/0001-first.md", out)
        self.assertIn(recorded[:9], out)
        self.assertIn("amend ADR 0001", out)
        self.assertIn("DR-001-first", out)
        self.assertNotIn("No drift", out)
        # negative: a page whose file has no newer commit is not listed
        changed = out.split("## Changed upstream", 1)[1].split("\n## ", 1)[0]
        self.assertNotIn("0002-second", changed)

    def test_newer_commit_on_source_file_is_listed(self):
        commit_file(self.fx.rob, "docs/PRD.md", "# PRD\nv2\n", "rewrite the PRD")
        code, out = self.fx.run()
        self.assertEqual(code, 1, out)
        self.assertIn("SRC-001-prd", out)
        self.assertIn("rewrite the PRD", out)

    # (b) decision files without a mirror page
    def test_unmirrored_adr_is_listed_and_shared_numbers_match_by_file_name(self):
        commit_file(self.fx.rob, "docs/adr/0002-other-with-same-number.md", "# 0002b\n", "add second 0002")
        self.fx.registry["pages"][1]["commit"] = git(self.fx.rob, "rev-parse", "HEAD~1")
        self.fx.registry["pages"][1]["commit_date"] = commit_date(self.fx.rob, self.fx.registry["pages"][1]["commit"])
        code, out = self.fx.run()
        self.assertEqual(code, 1, out)
        unmirrored = out.split("## Decision files without a mirror page", 1)[1].split("\n## ", 1)[0]
        self.assertIn("docs/adr/0002-other-with-same-number.md", unmirrored)
        self.assertNotIn("0002-second.md", unmirrored)

    def test_two_files_sharing_a_number_both_mirrored_are_not_listed(self):
        commit_file(self.fx.rob, "docs/adr/0002-other-with-same-number.md", "# 0002b\n", "add second 0002")
        self.fx.add_page("DR-003-other", "docs/adr/0002-other-with-same-number.md")
        code, out = self.fx.run()
        self.assertEqual(code, 0, out)

    # (c) known gaps are always shown
    def test_known_gap_is_printed_and_does_not_fail(self):
        commit_file(self.fx.rob, "docs/adr/0003-new.md", "# 0003\n", "add 0003")
        self.fx.registry["known_gaps"].append({"file": "docs/adr/0003-new.md", "reason": "no page yet"})
        code, out = self.fx.run()
        self.assertEqual(code, 0, out)
        self.assertIn("known gap", out)
        self.assertIn("docs/adr/0003-new.md", out)

    def test_known_gap_whose_file_is_missing_is_reported(self):
        self.fx.registry["known_gaps"].append({"file": "docs/adr/0009-never.md", "reason": "typo"})
        code, out = self.fx.run()
        self.assertEqual(code, 1, out)
        self.assertIn("docs/adr/0009-never.md", out)
        self.assertIn("does not exist", out)

    def test_known_gap_that_is_already_mirrored_is_reported(self):
        self.fx.registry["known_gaps"].append({"file": "docs/adr/0001-first.md", "reason": "stale"})
        code, out = self.fx.run()
        self.assertEqual(code, 1, out)
        self.assertIn("already mirrored", out)

    # (d) removed or renamed origin files
    def test_removed_origin_file_is_reported(self):
        git(self.fx.rob, "rm", "-q", "docs/adr/0002-second.md")
        git(self.fx.rob, "commit", "-q", "-m", "drop 0002")
        code, out = self.fx.run()
        self.assertEqual(code, 1, out)
        self.assertIn("docs/adr/0002-second.md", out)
        self.assertIn("removed", out)

    def test_renamed_origin_file_is_reported_with_new_name(self):
        git(self.fx.rob, "mv", "docs/adr/0002-second.md", "docs/adr/0002-second-renamed.md")
        git(self.fx.rob, "commit", "-q", "-m", "rename 0002")
        code, out = self.fx.run()
        self.assertEqual(code, 1, out)
        self.assertIn("renamed", out)
        self.assertIn("docs/adr/0002-second-renamed.md", out)

    # (e) pages with a Mirrors line and no registry entry
    def test_page_without_registry_entry_is_reported(self):
        commit_file(self.fx.rob, "docs/adr/0003-new.md", "# 0003\n", "add 0003")
        self.fx.add_page("DR-003-new", "docs/adr/0003-new.md", with_entry=False)
        code, out = self.fx.run()
        self.assertEqual(code, 1, out)
        self.assertIn("DR-003-new", out)
        self.assertIn("no registry entry", out)

    def test_page_link_that_disagrees_with_registry_is_reported(self):
        page = self.fx.wiki / "wiki" / "decisions" / "DR-002-second.md"
        page.write_text(mirrors_line("docs/adr/0001-first.md"), encoding="utf-8")
        code, out = self.fx.run()
        self.assertEqual(code, 1, out)
        self.assertIn("DR-002-second", out)
        self.assertIn("disagree", out)

    # (f) recorded commits
    def test_missing_commit_fails(self):
        del self.fx.registry["pages"][0]["commit"]
        code, out = self.fx.run()
        self.assertNotEqual(code, 0, out)
        self.assertIn("DR-001-first", out)
        self.assertNotIn("No drift", out)

    def test_record_with_only_date_and_file_fails(self):
        self.fx.registry["sources"][0]["files"][0]["commit"] = ""
        code, out = self.fx.run()
        self.assertNotEqual(code, 0, out)
        self.assertNotIn("No drift", out)

    def test_missing_commit_date_fails(self):
        del self.fx.registry["pages"][0]["commit_date"]
        code, out = self.fx.run()
        self.assertNotEqual(code, 0, out)
        self.assertNotIn("No drift", out)

    def test_wrong_commit_date_fails(self):
        self.fx.registry["pages"][0]["commit_date"] = "2001-01-01T00:00:00+00:00"
        code, out = self.fx.run()
        self.assertEqual(code, 1, out)
        self.assertIn("commit date", out)

    def test_unknown_commit_fails(self):
        self.fx.registry["pages"][0]["commit"] = "0" * 40
        code, out = self.fx.run()
        self.assertEqual(code, 1, out)
        self.assertIn("unknown", out)

    def test_commit_not_on_main_fails(self):
        git(self.fx.rob, "checkout", "-q", "-b", "side")
        side = commit_file(self.fx.rob, "docs/adr/0001-first.md", "# side\n", "side change")
        git(self.fx.rob, "checkout", "-q", "main")
        self.fx.registry["pages"][0]["commit"] = side
        self.fx.registry["pages"][0]["commit_date"] = commit_date(self.fx.rob, side)
        code, out = self.fx.run()
        self.assertEqual(code, 1, out)
        self.assertIn("not an ancestor", out)

    def test_shallow_checkout_fails(self):
        shallow = self.fx.root / "shallow"
        git(self.fx.root, "clone", "-q", "--depth", "1", "--branch", "main", self.fx.rob.as_uri(), str(shallow))
        self.fx.rob = shallow
        code, out = self.fx.run(ref="origin/main")
        self.assertEqual(code, 2, out)
        self.assertIn("shallow", out)
        self.assertNotIn("No drift", out)

    def test_unreadable_robotelos_fails_without_claiming_no_drift(self):
        self.fx.rob = self.fx.root / "does-not-exist"
        code, out = self.fx.run()
        self.assertEqual(code, 2, out)
        self.assertNotIn("No drift", out)

    def test_missing_ref_fails(self):
        code, out = self.fx.run(ref="origin/nope")
        self.assertEqual(code, 2, out)
        self.assertNotIn("No drift", out)

    def test_invalid_registry_fails(self):
        self.fx.registry.pop("pages")
        code, out = self.fx.run()
        self.assertEqual(code, 2, out)
        self.assertNotIn("No drift", out)

    # report only, and the step summary
    def test_check_changes_no_wiki_file(self):
        commit_file(self.fx.rob, "docs/adr/0001-first.md", "# 0001\namended\n", "amend ADR 0001")
        self.fx.run()  # writes the registry once
        before = tree_digest(self.fx.wiki)
        code, _ = self.fx.run()
        self.assertEqual(code, 1)
        self.assertEqual(before, tree_digest(self.fx.wiki))

    def test_report_is_appended_to_step_summary(self):
        summary = self.fx.root / "summary.md"
        summary.write_text("earlier\n", encoding="utf-8")
        code, out = self.fx.run(env={"GITHUB_STEP_SUMMARY": str(summary)})
        self.assertEqual(code, 0, out)
        text = summary.read_text(encoding="utf-8")
        self.assertTrue(text.startswith("earlier\n"))
        self.assertIn("No drift", text)

    def test_untracked_source_is_always_shown(self):
        source = self.fx.write_source("SRC-007-x")
        self.fx.registry["untracked_sources"].append({"source": source, "reason": "an extract, not a copy"})
        code, out = self.fx.run()
        self.assertEqual(code, 0, out)
        self.assertIn("SRC-007-x", out)
        self.assertIn("an extract, not a copy", out)

    # every source record is classified, checked by the online run
    def test_no_origin_file_source_passes_and_is_shown(self):
        source = self.fx.write_source("SRC-003-issues")
        self.fx.registry["no_origin_file"].append({"source": source, "reason": "from GitHub issues"})
        code, out = self.fx.run()
        self.assertEqual(code, 0, out)
        self.assertIn("SRC-003-issues", out)
        self.assertIn("from GitHub issues", out)

    def test_unclassified_source_fails_the_online_run(self):
        self.fx.write_source("SRC-010-new")
        code, out = self.fx.run()
        self.assertEqual(code, 1, out)
        self.assertIn("SRC-010-new", out)
        self.assertIn("not classified", out)
        self.assertNotIn("No drift", out)

    def test_source_in_two_lists_fails_the_online_run(self):
        source = self.fx.registry["sources"][0]["source"]
        self.fx.registry["untracked_sources"].append({"source": source, "reason": "twice"})
        code, out = self.fx.run()
        self.assertEqual(code, 1, out)
        self.assertIn("SRC-001-prd", out)
        self.assertIn("more than one", out)
        self.assertNotIn("No drift", out)

    def test_source_twice_in_one_list_fails_the_online_run(self):
        source = self.fx.write_source("SRC-003-issues")
        self.fx.registry["no_origin_file"] += [
            {"source": source, "reason": "a"},
            {"source": source, "reason": "b"},
        ]
        code, out = self.fx.run()
        self.assertEqual(code, 1, out)
        self.assertIn("more than one", out)

    def test_untracked_entry_with_missing_file_fails_the_online_run(self):
        self.fx.registry["untracked_sources"].append({"source": "raw/sources/SRC-077-gone.md", "reason": "x"})
        code, out = self.fx.run()
        self.assertEqual(code, 1, out)
        self.assertIn("SRC-077-gone", out)
        self.assertIn("does not exist", out)
        self.assertNotIn("No drift", out)

    def test_no_origin_entry_with_missing_file_fails_the_online_run(self):
        self.fx.registry["no_origin_file"].append({"source": "raw/sources/SRC-078-gone.md", "reason": "x"})
        code, out = self.fx.run()
        self.assertEqual(code, 1, out)
        self.assertIn("SRC-078-gone", out)
        self.assertIn("does not exist", out)
        self.assertNotIn("No drift", out)

    def test_registry_without_no_origin_file_list_cannot_run(self):
        self.fx.registry.pop("no_origin_file")
        code, out = self.fx.run()
        self.assertEqual(code, 2, out)
        self.assertIn("no_origin_file", out)
        self.assertNotIn("No drift", out)

    def test_decision_page_without_mirrors_line_fails_the_online_run(self):
        page = self.fx.wiki / "wiki" / "decisions" / "DR-009-own.md"
        page.write_text("---\nid: DR-009\n---\n\nA decision of the wiki itself.\n", encoding="utf-8")
        code, out = self.fx.run()
        self.assertEqual(code, 1, out)
        self.assertIn("DR-009-own", out)
        self.assertIn("no Mirrors line", out)
        self.assertNotIn("No drift", out)


class OfflineValidationTest(unittest.TestCase):
    """--offline: the registry against the wiki only, no robotelos checkout."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.fx = Fixture(self.tmp.name)

    def assert_fails(self, *needles):
        code, out = self.fx.run_offline()
        self.assertEqual(code, 1, out)
        for n in needles:
            self.assertIn(n, out)
        self.assertNotIn("No drift", out)
        return out

    def test_valid_registry_passes_without_robotelos_and_never_claims_no_drift(self):
        self.fx.rob = self.fx.root / "does-not-exist"
        code, out = self.fx.run_offline()
        self.assertEqual(code, 0, out)
        self.assertIn("Registry check: passed", out)
        self.assertNotIn("No drift", out)
        self.assertNotIn("drift", out.lower().split("registry check", 1)[1])

    def test_unclassified_source_fails(self):
        self.fx.write_source("SRC-010-new")
        self.assert_fails("SRC-010-new", "not classified")

    def test_source_in_two_lists_fails(self):
        source = self.fx.registry["sources"][0]["source"]
        self.fx.registry["no_origin_file"].append({"source": source, "reason": "twice"})
        self.assert_fails("SRC-001-prd", "more than one")

    def test_listed_source_with_missing_file_fails(self):
        self.fx.registry["no_origin_file"].append({"source": "raw/sources/SRC-078-gone.md", "reason": "x"})
        self.assert_fails("SRC-078-gone", "does not exist")

    def test_short_sha_fails(self):
        self.fx.registry["pages"][0]["commit"] = self.fx.registry["pages"][0]["commit"][:9]
        self.assert_fails("DR-001-first", "full commit SHA")

    def test_uppercase_sha_fails(self):
        self.fx.registry["sources"][0]["files"][0]["commit"] = "A" * 40
        self.assert_fails("SRC-001-prd", "full commit SHA")

    def test_missing_commit_date_fails(self):
        del self.fx.registry["pages"][1]["commit_date"]
        self.assert_fails("DR-002-second", "commit date")

    def test_commit_date_that_is_not_a_date_fails(self):
        self.fx.registry["pages"][0]["commit_date"] = "last tuesday"
        self.assert_fails("DR-001-first", "commit date")

    def test_commit_date_without_offset_fails(self):
        self.fx.registry["pages"][0]["commit_date"] = "2026-12-02T16:48:57"
        self.assert_fails("DR-001-first", "commit date")

    def test_mirror_page_without_registry_entry_fails(self):
        self.fx.add_page("DR-003-new", "docs/adr/0003-new.md", with_entry=False)
        self.assert_fails("DR-003-new", "no registry entry")

    def test_page_link_that_disagrees_with_registry_fails(self):
        page = self.fx.wiki / "wiki" / "decisions" / "DR-002-second.md"
        page.write_text(mirrors_line("docs/adr/0001-first.md"), encoding="utf-8")
        self.assert_fails("DR-002-second", "disagree")

    def test_decision_page_without_mirrors_line_fails(self):
        page = self.fx.wiki / "wiki" / "decisions" / "DR-009-own.md"
        page.write_text("---\nid: DR-009\n---\n", encoding="utf-8")
        self.assert_fails("DR-009-own", "no Mirrors line")

    def test_registry_page_entry_with_missing_page_fails(self):
        (self.fx.wiki / "wiki" / "decisions" / "DR-002-second.md").unlink()
        self.assert_fails("DR-002-second", "does not exist")

    def test_malformed_registry_cannot_run(self):
        self.fx.registry["no_origin_file"] = {"not": "a list"}
        code, out = self.fx.run_offline()
        self.assertEqual(code, 2, out)
        self.assertNotIn("No drift", out)

    def test_offline_and_a_robotelos_path_together_are_refused(self):
        code, out = self.fx.run_offline(str(self.fx.rob))
        self.assertEqual(code, 2, out)

    def test_online_run_without_robotelos_path_is_refused(self):
        with contextlib.redirect_stderr(io.StringIO()), self.assertRaises(SystemExit) as ctx:
            mirror_drift.main(["--wiki", str(self.fx.wiki)])
        self.assertEqual(ctx.exception.code, 2)


class RealRegistryTest(unittest.TestCase):
    """The registry of this wiki is well formed and covers every mirror page (offline)."""

    WIKI = HERE.parent

    def test_registry_loads_and_covers_every_mirror_page(self):
        registry = mirror_drift.load_registry(self.WIKI / "custom" / "mirror-sources.json")
        pages = mirror_drift.mirror_pages(self.WIKI)
        self.assertTrue(pages)
        recorded = {e["page"]: e["file"] for e in registry["pages"]}
        self.assertEqual(recorded, pages)

    def test_registry_paths_exist_in_the_wiki(self):
        registry = mirror_drift.load_registry(self.WIKI / "custom" / "mirror-sources.json")
        for e in registry["pages"]:
            self.assertTrue((self.WIKI / e["page"]).is_file(), e["page"])
        for s in registry["sources"] + registry["untracked_sources"] + registry["no_origin_file"]:
            self.assertTrue((self.WIKI / s["source"]).is_file(), s["source"])

    def test_offline_validation_of_this_wiki_passes(self):
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            code = mirror_drift.main(["--offline", "--wiki", str(self.WIKI)])
        self.assertEqual(code, 0, out.getvalue())

    def test_issue_sources_have_no_origin_file_with_a_reason_each(self):
        registry = mirror_drift.load_registry(self.WIKI / "custom" / "mirror-sources.json")
        listed = {Path(s["source"]).stem[:7]: s["reason"] for s in registry["no_origin_file"]}
        # New GitHub-issue sources may be added; the ones known today must stay, each with its own reason.
        self.assertTrue({"SRC-003", "SRC-008", "SRC-009"} <= set(listed), set(listed))
        self.assertEqual(len(set(listed.values())), len(listed))
        self.assertTrue(all(r.strip() for r in listed.values()))


def tree_digest(root):
    h = hashlib.sha256()
    for p in sorted(Path(root).rglob("*")):
        if p.is_file():
            h.update(str(p.relative_to(root)).encode())
            h.update(p.read_bytes())
    return h.hexdigest()


if __name__ == "__main__":
    unittest.main()
