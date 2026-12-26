#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Report drift between this wiki and the robotelos repository it mirrors.

Reads `custom/mirror-sources.json` (the robotelos commit each mirror page and
source record derives from) and a full robotelos checkout, and reports:

- origin files with commits on robotelos main after the recorded commit;
- decision files in `docs/adr/` with no mirror page that are not known gaps;
- known gaps (always shown) and known gaps that are wrong;
- recorded files that were removed or renamed;
- decision pages without a "Mirrors robotelos" line or without a registry entry;
- source records in raw/sources/ that are not classified in exactly one of
  `sources`, `untracked_sources` and `no_origin_file`;
- recorded commits that are missing, unknown or not on main.

With --offline it needs no robotelos checkout and checks only the registry
against the wiki: JSON shape, SHA format, commit dates, source classification
and decision pages. It never reports "No drift": it says nothing about robotelos.

It only reads. The report goes to stdout and, when GITHUB_STEP_SUMMARY is set,
is appended to that file.

Usage:
    python3 custom/mirror_drift.py <robotelos-checkout> [--ref origin/main]
        [--wiki <wiki root>] [--registry <path>]
    python3 custom/mirror_drift.py --offline [--wiki <wiki root>] [--registry <path>]

Exit status: 0 no drift (known gaps may exist) or, offline, a valid registry;
1 drift or, offline, an invalid registry; 2 the check could not run (no result).
"""
import argparse
import json
import os
import re
import subprocess
import sys
from datetime import datetime
from pathlib import Path

ADR_DIR = "docs/adr"
MIRRORS_RE = re.compile(
    r"Mirrors robotelos \[ADR [^\]]*\]\(https://github\.com/robotelos/robotelos/blob/[^/)]+/(docs/adr/[^)#\s]+)\)"
)
SHA_RE = re.compile(r"^[0-9a-f]{40}$")
SOURCE_LISTS = ("sources", "untracked_sources", "no_origin_file")


class CheckError(Exception):
    """The check could not run; there is no drift result."""


# ---------------------------------------------------------------- registry


def load_registry(path):
    """Load and shape-check the registry; raise CheckError when malformed."""
    try:
        data = json.loads(Path(path).read_text(encoding="utf-8"))
    except (OSError, ValueError) as exc:
        raise CheckError(f"cannot read the registry {path}: {exc}") from exc
    if not isinstance(data, dict):
        raise CheckError("the registry is not a JSON object")
    for key in ("pages", *SOURCE_LISTS, "known_gaps"):
        if not isinstance(data.get(key), list):
            raise CheckError(f"the registry has no list `{key}`")
    for e in data["pages"]:
        _need(e, ("page", "file"), "pages")
    for s in data["sources"]:
        _need(s, ("source",), "sources")
        if not isinstance(s.get("files"), list) or not s["files"]:
            raise CheckError(f"source {s['source']} has no `files` list")
        for f in s["files"]:
            _need(f, ("file",), f"sources/{s['source']}")
    for key in ("untracked_sources", "no_origin_file"):
        for s in data[key]:
            _need(s, ("source", "reason"), key)
    for g in data["known_gaps"]:
        _need(g, ("file", "reason"), "known_gaps")
    return data


def _need(entry, keys, where):
    if not isinstance(entry, dict):
        raise CheckError(f"an entry in `{where}` is not an object")
    for k in keys:
        if not isinstance(entry.get(k), str) or not entry[k]:
            raise CheckError(f"an entry in `{where}` has no `{k}`: {entry}")


def decision_pages(wiki):
    """Map every page in wiki/decisions/ to the ADR file its Mirrors line names, or None."""
    out = {}
    for page in sorted(Path(wiki, "wiki", "decisions").glob("*.md")):
        m = MIRRORS_RE.search(page.read_text(encoding="utf-8"))
        out[page.relative_to(wiki).as_posix()] = m.group(1) if m else None
    return out


def mirror_pages(wiki):
    """Map each decision page with a Mirrors line to the ADR file it names."""
    return {page: file for page, file in decision_pages(wiki).items() if file}


def classify(wiki, registry):
    """Check the wiki's source records and decision pages against the registry.

    Shared by the online check and --offline. Every raw/sources/*.md is in
    exactly one of SOURCE_LISTS, and every listed source exists. Every page in
    wiki/decisions/ has a Mirrors line and a registry entry naming the same
    file, and every page entry names an existing page.
    """
    wiki = Path(wiki)
    r = {"unclassified_sources": [], "unrecorded_pages": [], "mismatched_pages": []}

    where = {}
    for key in SOURCE_LISTS:
        for s in registry[key]:
            where.setdefault(s["source"], []).append(key)
    for source, keys in sorted(where.items()):
        name = Path(source).stem
        if len(keys) > 1:
            r["unclassified_sources"].append(f"{name}: listed in more than one registry entry ({', '.join(keys)})")
        if not (wiki / source).is_file():
            r["unclassified_sources"].append(f"{name}: `{source}` is listed in `{keys[0]}` but does not exist")
    for path in sorted(Path(wiki, "raw", "sources").glob("*.md")):
        source = path.relative_to(wiki).as_posix()
        if source not in where:
            r["unclassified_sources"].append(
                f"{path.stem}: not classified; add it to `sources`, `untracked_sources` or `no_origin_file`"
            )

    pages = decision_pages(wiki)
    recorded = {}
    for e in registry["pages"]:
        if e["page"] in recorded:
            r["mismatched_pages"].append(f"{Path(e['page']).stem}: has more than one registry entry")
        recorded[e["page"]] = e["file"]
    for page, file in pages.items():
        name = Path(page).stem
        if file is None:
            r["unrecorded_pages"].append(f"{name}: has no Mirrors line; every decision page mirrors an ADR")
        elif page not in recorded:
            r["unrecorded_pages"].append(f"{name}: mirrors `{file}` but has no registry entry")
        elif recorded[page] != file:
            r["mismatched_pages"].append(
                f"{name}: the page links `{file}`, the registry records `{recorded[page]}`; they disagree"
            )
    for page in recorded:
        if page not in pages:
            r["mismatched_pages"].append(f"{Path(page).stem}: has a registry entry but `{page}` does not exist")
    return r


def has_offset(value):
    """True for an ISO 8601 date-time with a UTC offset."""
    try:
        return datetime.fromisoformat(value).utcoffset() is not None
    except (TypeError, ValueError):
        return False


def validate_offline(wiki, registry):
    """Problems of the registry that need no robotelos checkout."""
    r = classify(wiki, registry)
    bad = []
    for owner, e in entries(registry):
        name = Path(owner).stem
        sha = e.get("commit")
        if not isinstance(sha, str) or not SHA_RE.match(sha):
            bad.append(f"{name}: `{e['file']}` has no full commit SHA recorded (40 lower-case hex digits)")
        if not has_offset(e.get("commit_date")):
            bad.append(f"{name}: `{e['file']}` has no commit date with a UTC offset: {e.get('commit_date')!r}")
        if not isinstance(e.get("verified"), bool):
            bad.append(f"{name}: `{e['file']}` has no boolean `verified`")
    r["bad_entries"] = bad
    return r


# ---------------------------------------------------------------- git


class Repo:
    def __init__(self, path, ref):
        self.path = Path(path)
        if not self.path.is_dir():
            raise CheckError(f"robotelos checkout not found: {self.path}")
        if self._git("rev-parse", "--is-inside-work-tree", fail="not a git checkout") != "true":
            raise CheckError(f"not a git checkout: {self.path}")
        if self._git("rev-parse", "--is-shallow-repository") == "true":
            raise CheckError("the robotelos checkout is shallow; fetch its full history (fetch-depth: 0)")
        self.ref = ref
        self.head = self._git("rev-parse", "--verify", "--quiet", f"{ref}^{{commit}}", fail=f"ref {ref} not found")
        self.head_date = self.date(self.head)
        self._tree = None

    def _git(self, *args, fail=None):
        try:
            r = subprocess.run(
                ["git", "-C", str(self.path), *args], capture_output=True, text=True, encoding="utf-8"
            )
        except OSError as exc:
            raise CheckError(f"cannot run git: {exc}") from exc
        if r.returncode != 0:
            raise CheckError(f"{fail or 'git ' + ' '.join(args)}: {r.stderr.strip()}")
        return r.stdout.strip()

    def _status(self, *args):
        r = subprocess.run(["git", "-C", str(self.path), *args], capture_output=True, text=True)
        if r.returncode not in (0, 1):
            raise CheckError(f"git {' '.join(args)}: {r.stderr.strip()}")
        return r.returncode == 0

    def tree(self):
        if self._tree is None:
            self._tree = set(self._git("ls-tree", "-r", "--name-only", self.head).splitlines())
        return self._tree

    def is_commit(self, sha):
        r = subprocess.run(
            ["git", "-C", str(self.path), "cat-file", "-e", f"{sha}^{{commit}}"], capture_output=True
        )
        return r.returncode == 0

    def is_ancestor(self, sha):
        return self._status("merge-base", "--is-ancestor", sha, self.head)

    def date(self, sha):
        return self._git("show", "-s", "--format=%cI", sha)

    def newer(self, sha, path):
        out = self._git("log", "--format=%H%x09%cI%x09%s", f"{sha}..{self.head}", "--", path)
        return [tuple(line.split("\t", 2)) for line in out.splitlines() if line]

    def fate(self, sha, path):
        """For a file gone at the ref: ('renamed', new path) or ('removed', None)."""
        out = self._git("diff", "-M", "--name-status", "--diff-filter=DR", sha, self.head)
        for line in out.splitlines():
            parts = line.split("\t")
            if parts[0].startswith("R") and len(parts) == 3 and parts[1] == path:
                return "renamed", parts[2]
        return "removed", None


# ---------------------------------------------------------------- check


def entries(registry):
    """Every recorded (owner, file entry) pair; owner is a page or source path."""
    for e in registry["pages"]:
        yield e["page"], e
    for s in registry["sources"]:
        for f in s["files"]:
            yield s["source"], f


def same_instant(a, b):
    try:
        return datetime.fromisoformat(a) == datetime.fromisoformat(b)
    except (TypeError, ValueError):
        return False


def check(repo, wiki, registry):
    r = {
        "changed": {},  # (file, commit) -> {"owners": [...], "newer": [...]}
        "unmirrored": [],
        "known_gaps": [],
        "bad_gaps": [],
        "gone": [],
        "unrecorded_pages": [],
        "mismatched_pages": [],
        "bad_commits": [],
        "unverified": [],
        "untracked": registry["untracked_sources"],
        "no_origin": registry["no_origin_file"],
    }
    r.update(classify(wiki, registry))
    tree = repo.tree()

    for owner, e in entries(registry):
        name = Path(owner).stem
        sha = e.get("commit")
        if not isinstance(sha, str) or not SHA_RE.match(sha):
            r["bad_commits"].append(f"{name}: `{e['file']}` has no full commit SHA recorded")
            continue
        if not repo.is_commit(sha):
            r["bad_commits"].append(f"{name}: commit {sha[:9]} is unknown in the robotelos checkout")
            continue
        if not repo.is_ancestor(sha):
            r["bad_commits"].append(f"{name}: commit {sha[:9]} is not an ancestor of {repo.ref}")
            continue
        actual = repo.date(sha)
        if not same_instant(e.get("commit_date"), actual):
            r["bad_commits"].append(
                f"{name}: recorded commit date {e.get('commit_date')!r} is not the commit date of {sha[:9]} ({actual})"
            )
        if e.get("verified") is not True:
            r["unverified"].append(f"{name}: `{e['file']}` at {sha[:9]} ({e.get('verification', 'no note')})")
        if e["file"] not in tree:
            fate, new = repo.fate(sha, e["file"])
            what = f"renamed to `{new}`" if fate == "renamed" else f"removed on {repo.ref}"
            r["gone"].append(f"{name}: `{e['file']}` (recorded at {sha[:9]}) was {what}")
            continue
        newer = repo.newer(sha, e["file"])
        if newer:
            slot = r["changed"].setdefault((e["file"], sha), {"owners": [], "newer": newer})
            slot["owners"].append(name)

    pages = mirror_pages(wiki)
    recorded = {e["page"]: e["file"] for e in registry["pages"]}
    mirrored = {file for page, file in recorded.items() if pages.get(page) == file}
    gaps = {g["file"]: g["reason"] for g in registry["known_gaps"]}
    for path in sorted(p for p in tree if p.startswith(ADR_DIR + "/") and p.endswith(".md")):
        if path in mirrored:
            continue
        if path in gaps:
            r["known_gaps"].append((path, gaps[path]))
        else:
            r["unmirrored"].append(path)
    for path in gaps:
        if path not in tree:
            r["bad_gaps"].append(f"`{path}` is listed as a known gap but does not exist on {repo.ref}")
        elif path in mirrored:
            r["bad_gaps"].append(f"`{path}` is listed as a known gap but is already mirrored; remove the gap")
    return r


def drift_found(r):
    keys = (
        "changed",
        "unmirrored",
        "bad_gaps",
        "gone",
        "unrecorded_pages",
        "mismatched_pages",
        "unclassified_sources",
        "bad_commits",
    )
    return any(r[k] for k in keys)


# ---------------------------------------------------------------- report


def render(repo, r):
    out = ["# Mirror drift report", ""]
    out.append(f"robotelos `{repo.ref}` at `{repo.head[:12]}` ({repo.head_date}).")
    out += ["", "## Changed upstream", ""]
    if r["changed"]:
        for (file, sha), slot in sorted(r["changed"].items()):
            out.append(f"- `{file}`: recorded `{sha[:9]}` by {', '.join(slot['owners'])}; newer on {repo.ref}:")
            for c, date, subject in slot["newer"]:
                out.append(f"  - `{c[:9]}` {date[:10]} {subject}")
    else:
        out.append("None.")
    sections = (
        ("Decision files without a mirror page", [f"`{p}`" for p in r["unmirrored"]]),
        ("Removed or renamed origin files", r["gone"]),
        ("Pages without a registry entry", r["unrecorded_pages"]),
        ("Pages and registry disagree", r["mismatched_pages"]),
        ("Source records not classified", r["unclassified_sources"]),
        ("Recorded commits that fail", r["bad_commits"]),
        ("Known gaps that are wrong", r["bad_gaps"]),
    )
    for title, lines in sections:
        out += ["", f"## {title}", ""]
        out += [f"- {line}" for line in lines] or ["None."]
    out += ["", "## Known gaps", ""]
    out += [f"- known gap: `{p}` ({why})" for p, why in r["known_gaps"]] or ["None."]
    out += ["", "## Notes", ""]
    notes = [f"- untracked source: {Path(s['source']).stem} ({s['reason']})" for s in r["untracked"]]
    notes += [f"- no origin file: {Path(s['source']).stem} ({s['reason']})" for s in r["no_origin"]]
    notes += [f"- baseline not byte-verified: {line}" for line in r["unverified"]]
    out += notes or ["None."]
    out.append("")
    gaps = len(r["known_gaps"])
    if drift_found(r):
        out.append(f"**Result: drift found.** Known gaps: {gaps}.")
    else:
        out.append(f"**Result: No drift.** Known gaps: {gaps}.")
    return "\n".join(out) + "\n"


def render_offline(r):
    """The offline report. It says nothing about robotelos, so never "No drift"."""
    out = ["# Mirror registry check (offline)", "", "Checks the registry against this wiki only; robotelos is not read."]
    sections = (
        ("Registry entries that fail", r["bad_entries"]),
        ("Source records not classified", r["unclassified_sources"]),
        ("Pages without a registry entry", r["unrecorded_pages"]),
        ("Pages and registry disagree", r["mismatched_pages"]),
    )
    failed = False
    for title, lines in sections:
        out += ["", f"## {title}", ""]
        out += [f"- {line}" for line in lines] or ["None."]
        failed = failed or bool(lines)
    out += ["", "**Registry check: failed.**" if failed else "**Registry check: passed.**"]
    return "\n".join(out) + "\n", failed


def render_error(message):
    return f"# Mirror drift report\n\n**Result: the check failed; there is no drift result.**\n\n{message}\n"


def publish(text):
    sys.stdout.write(text)
    summary = os.environ.get("GITHUB_STEP_SUMMARY")
    if summary:
        with open(summary, "a", encoding="utf-8") as fh:
            fh.write(text)


def main(argv=None):
    p = argparse.ArgumentParser(description="Report drift between this wiki and robotelos.")
    p.add_argument("robotelos", nargs="?", help="path of a full (not shallow) robotelos checkout")
    p.add_argument("--offline", action="store_true", help="check only the registry against the wiki")
    p.add_argument("--ref", default="origin/main", help="the robotelos main ref (default origin/main)")
    p.add_argument("--wiki", default=str(Path(__file__).resolve().parent.parent), help="wiki root")
    p.add_argument("--registry", help="registry path (default <wiki>/custom/mirror-sources.json)")
    a = p.parse_args(argv)
    if not a.offline and not a.robotelos:
        p.error("the robotelos checkout is required unless --offline is given")
    registry_path = a.registry or str(Path(a.wiki) / "custom" / "mirror-sources.json")
    if a.offline:
        if a.robotelos:
            publish(render_error("--offline reads no robotelos checkout; drop the path or --offline"))
            return 2
        try:
            text, failed = render_offline(validate_offline(a.wiki, load_registry(registry_path)))
        except CheckError as exc:
            publish(render_error(str(exc)))
            return 2
        publish(text)
        return 1 if failed else 0
    try:
        registry = load_registry(registry_path)
        repo = Repo(a.robotelos, a.ref)
        result = check(repo, a.wiki, registry)
    except CheckError as exc:
        publish(render_error(str(exc)))
        return 2
    publish(render(repo, result))
    return 1 if drift_found(result) else 0


if __name__ == "__main__":
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")
    sys.exit(main())
