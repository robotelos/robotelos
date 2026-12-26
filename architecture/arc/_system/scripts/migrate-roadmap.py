#!/usr/bin/env python3
"""Move legacy FR release assignments into R5 before syncing metamodel 0.7."""
from __future__ import annotations

import argparse
import json
import subprocess
import sys
from collections import defaultdict
from pathlib import Path
from typing import NamedTuple

import yaml

import metamodel as mm
import roadmap
from stereotype_migration import _blocks, _inside, _write


PRODUCT = Path(__file__).resolve().parents[2]


class Change(NamedTuple):
    before: str | None
    after: str


def read(path: Path) -> str:
    return path.read_text(encoding="utf-8")


def check_rewritten_page(path: Path, text: str, action: str) -> None:
    try:
        roadmap.load_page(text)
    except (ValueError, yaml.YAMLError) as exc:
        raise ValueError(f"{path}: {action} would leave invalid frontmatter: {exc}") from exc


def legacy_pages(root: Path) -> dict[Path, tuple[str, str, str]]:
    legacy = {}
    for path in sorted((root / "wiki/functional-requirements").glob("*.md")):
        try:
            text = read(path)
            value, updated = roadmap.remove_legacy_release(text)
        except (ValueError, yaml.YAMLError) as exc:
            raise ValueError(f"{path.relative_to(root)}: {exc}") from exc
        if value is not None:
            check_rewritten_page(path.relative_to(root), updated, "removing release")
            legacy[path] = value, text, updated
    return legacy


def update_fields(text: str, values: dict) -> str:
    """Edit only selected frontmatter fields, leaving the page body untouched."""
    match = mm.FM.match(text)
    assert match
    lines = []
    pending = dict(values)
    for key, block in _blocks(match[1]):
        if key in pending:
            lines.append(f"{key}: {json.dumps(pending.pop(key), ensure_ascii=False)}")
            # Keep full-line comments attached to a replaced field.
            lines.extend(line for line in block[1:] if line.lstrip().startswith("#"))
        else:
            lines.extend(block)
    lines.extend(f"{key}: {json.dumps(value, ensure_ascii=False)}" for key, value in pending.items())
    return text[:match.start(1)] + "\n".join(lines) + text[match.end(1):]


def new_release(root: Path, page_id: str, key: str) -> str:
    command = [sys.executable, str(PRODUCT / "_system/scripts/new-page.py"), roadmap.TYPE,
               "--root", str(root), "--schema-root", str(PRODUCT), "--stdout",
               "--id", page_id, "--title", key]
    result = subprocess.run(command, capture_output=True, text=True, check=False)
    if result.returncode:
        raise ValueError(result.stderr.strip() or f"could not create roadmap entry {page_id}")
    _, body = mm.split(result.stdout)
    return result.stdout[:-len(body)] + body.replace(
        "{What will be delivered.}", "See the linked requirements for the delivery scope.")


def add_to_index(text: str, links: list[str]) -> str:
    heading = "## Roadmap\n"
    start = text.find(heading)
    if start == -1:
        section = heading + "\n" + "\n".join(links) + "\n"
        start = text.find("## Building blocks\n")
        if start == -1:
            return text.rstrip() + "\n\n" + section
        return text[:start].rstrip() + "\n\n" + section + "\n" + text[start:]
    end = text.find("\n## ", start + len(heading))
    end = len(text) if end == -1 else end
    section = text[start:end].rstrip()
    gap = "\n\n" if section == heading.rstrip() else "\n"
    suffix = text[end:] if end == len(text) else "\n" + text[end:]
    return text[:start] + section + gap + "\n".join(links) + "\n" + suffix


def collect_targets(root: Path, model: mm.Metamodel) -> dict[str, roadmap.Page]:
    pages = {}
    for type_name in ("functional-requirement", "building-block", "stakeholder", "resource"):
        for path in sorted((root / model.types[type_name]["folder"]).glob("*.md")):
            try:
                pages[path.stem] = roadmap.load_page(read(path))
            except (ValueError, yaml.YAMLError):
                # An invalid page cannot satisfy a typed link or release assignment.
                continue
    return pages


def plan(root: Path, legacy: dict[Path, tuple[str, str, str]]) -> dict[Path, Change]:
    model = mm.Metamodel(root, product_root=PRODUCT)
    changes = {path: Change(before, after) for path, (_, before, after) in legacy.items()}
    assignments: dict[str, list[str]] = defaultdict(list)
    problems = []
    for path, (key, before, _) in legacy.items():
        if key in roadmap.UNPLANNED:
            continue
        try:
            page = roadmap.load_page(before)
            problem = roadmap.assignment_problem(model, page, None)
        except (ValueError, yaml.YAMLError) as exc:
            problem = str(exc)
        if problem:
            problems.append(f"{path.relative_to(root)}: named release {key!r}: {problem}")
        else:
            assignments[key].append(path.stem)
    if problems:
        raise ValueError("\n".join(problems))
    if not assignments:
        return changes
    if model.errors:
        raise ValueError("\n".join(model.errors))

    old_entries = {path: read(path) for path in sorted((root / roadmap.FOLDER).glob("*.md"))}
    entries = {path: roadmap.load_page(text) for path, text in old_entries.items()}
    releases = {}
    for path, entry in entries.items():
        key = entry.fields.get("release-key")
        if entry.fields.get("kind") == "release" and isinstance(key, str):
            if key in releases:
                raise ValueError(f"ambiguous release-key {key!r}: {releases[key].relative_to(root)} and {path.relative_to(root)}")
            releases[key] = path

    prefix = model.types[roadmap.TYPE]["prefix"]
    numbers = [int(value.rsplit("-", 1)[1]) for value in mm.used_ids(model, roadmap.TYPE)]
    number = max(numbers, default=0)
    assignments_in_index = []
    pending = {}
    for key, stems in sorted(assignments.items()):
        path = releases.get(key)
        if path is None:
            number += 1
            page_id = f"{prefix}-{number:03d}"
            path = root / roadmap.FOLDER / f"{page_id}-{mm.slug(key)}.md"
            before = None
            text = new_release(root, page_id, key)
            entry = roadmap.load_page(text)
            fields = {"kind": "release", "release-key": key}
            targets = []
        else:
            before = text = old_entries[path]
            entry = entries[path]
            fields = {}
            targets = entry.fields.get("targets")
            if not isinstance(targets, list):
                raise ValueError(f"{path.relative_to(root)}: targets must be a list before migration")
        already = {roadmap.target_stem(target.get("to")) for target in targets
                   if isinstance(target, dict) and target.get("slice") is None}
        additions = [{"to": f"[[{stem}]]"} for stem in sorted(set(stems) - already)]
        if before is None or additions:
            fields["targets"] = targets + additions
            entries[path] = roadmap.Page({**entry.fields, **fields}, entry.body)
            pending[path] = (before, text, fields)
        assignments_in_index.append((entry.fields.get("id", path.stem), path.relative_to(root).as_posix(), key))

    problems = roadmap.check_entries({path.relative_to(root): p for path, p in entries.items()},
                                   collect_targets(root, model), model)
    if problems:
        raise ValueError("\n".join(problems))
    for path, (before, text, fields) in pending.items():
        after = update_fields(text, fields)
        check_rewritten_page(path.relative_to(root), after, "updating release targets")
        changes[path] = Change(before, after)
    index = root / "_system/index.md"
    if index.is_file():
        before = read(index)
        links = [f"- [{page_id}](../{path}) — Release {json.dumps(key, ensure_ascii=False)}."
                 for page_id, path, key in assignments_in_index if f"(../{path})" not in before]
        if links:
            changes[index] = Change(before, add_to_index(before, links))
    return changes


def current(path: Path) -> str | None:
    return read(path) if path.is_file() else None


def apply(root: Path, changes: dict[Path, Change]) -> None:
    # Validate the complete plan before touching the first file. Write release
    # entries before removing assignments from the legacy requirements, so an
    # interrupted run can also be retried without losing names.
    for path, change in changes.items():
        if not _inside(root, path) or current(path) != change.before:
            raise ValueError(f"{path.relative_to(root)}: file is unsafe to write or changed during migration")
    written = []
    try:
        for path, change in sorted(changes.items(), key=lambda item: item[0].parent.name == "functional-requirements"):
            if not _inside(root, path) or current(path) != change.before:
                raise ValueError(f"{path.relative_to(root)}: changed during migration")
            _write(path, change.after)
            written.append((path, change))
    except (OSError, ValueError):
        for path, change in reversed(written):
            if current(path) == change.after:
                if change.before is None:
                    path.unlink()
                else:
                    _write(path, change.before)
        raise


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("project", type=Path)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--check", action="store_true", help="list legacy FR pages and exit 1 if migration is needed")
    mode.add_argument("--preview", action="store_true", help="validate and list changes without writing")
    args = parser.parse_args(argv)
    root = args.project.resolve()
    if not (root / "_system/wiki.yaml").is_file():
        print(f"migrate-roadmap: {root} is not a Systems42 project", file=sys.stderr)
        return 2
    try:
        legacy = legacy_pages(root)
        if args.check:
            for path in legacy:
                print(path.relative_to(root))
            return int(bool(legacy))
        changes = plan(root, legacy)
        if not args.preview:
            apply(root, changes)
        for path, change in changes.items():
            print(f"{'add' if change.before is None else 'update'} {path.relative_to(root)}")
        print(f"migrate-roadmap: {len(changes)} file(s){' planned' if args.preview else ' changed'}")
    except (OSError, ValueError, yaml.YAMLError) as exc:
        print(f"migrate-roadmap: {exc}", file=sys.stdout if args.check else sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
