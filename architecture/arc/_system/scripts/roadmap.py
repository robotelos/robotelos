"""Roadmap timing, typed links and release assignments shared by lint and migration."""
from __future__ import annotations

import re
from collections import defaultdict
from datetime import date
from itertools import combinations
from pathlib import Path
from typing import NamedTuple

import yaml

import metamodel as mm


FOLDER = Path("wiki/roadmap")
TYPE = "roadmap-entry"
UNPLANNED = {"", "backlog", "unscheduled"}
LINK = re.compile(r"\[\[([^\]#|]+)(?:\|[^\]]+)?\]\]")
TIMING = re.compile(r"(\d{4})(?:-(?:Q([1-4])|(\d{2})(?:-(\d{2}))?))?")
EXTENSION = re.compile(r"^[-*+]\s+(?:\*{1,2}|_{1,2})?(\d+[a-z])\.(?=\s|[*_]|$)", re.M)


class Page(NamedTuple):
    fields: dict
    body: str = ""


class Assignment(NamedTuple):
    release: str
    target: str
    slice: str | None


def load_page(text: str) -> Page:
    frontmatter, body = mm.split(text)
    data = yaml.safe_load(frontmatter) if frontmatter else None
    if not isinstance(data, dict):
        raise ValueError("page frontmatter must be a mapping")
    return Page(data, body)


def remove_legacy_release(text: str) -> tuple[str | None, str]:
    """Return the exact legacy scalar and remove only its frontmatter field."""
    match = mm.FM.match(text)
    if not match:
        return None, text
    frontmatter = match[1]
    document = yaml.compose(frontmatter, Loader=yaml.SafeLoader)
    if not isinstance(document, yaml.MappingNode):
        return None, text
    entries = [(key, value) for key, value in document.value
               if isinstance(key, yaml.ScalarNode) and key.value == "release"]
    if not entries:
        return None, text
    if len(entries) != 1:
        raise ValueError("duplicate legacy release fields")
    key, value = entries[0]
    if key.start_mark.column or not isinstance(value, yaml.ScalarNode):
        raise ValueError("legacy release must be a scalar on its own frontmatter line")
    start = key.start_mark.index
    end = max(key.end_mark.index, value.end_mark.index)
    if end == 0 or frontmatter[end - 1] != "\n":
        newline = frontmatter.find("\n", end)
        end = newline + 1 if newline >= 0 else len(frontmatter)
    remaining = frontmatter[:start] + frontmatter[end:]
    if end == len(frontmatter) and not frontmatter.endswith("\n"):
        remaining = remaining.removesuffix("\n")
    scalar = "" if value.tag == "tag:yaml.org,2002:null" else value.value
    return scalar, text[:match.start(1)] + remaining + text[match.end(1):]


def order_key(value: object) -> tuple[bool, date]:
    """Sort by the first day represented, with open timing after known dates."""
    if value is None or value == "":
        return True, date.max
    match = TIMING.fullmatch(str(value))
    if not match or type(value) not in (str, date, int):
        raise ValueError("target-date must be YYYY-MM-DD, YYYY-MM, YYYY-Qn or YYYY")
    year, quarter, month, day = match.groups()
    try:
        first_month = (int(quarter) - 1) * 3 + 1 if quarter else int(month or 1)
        return False, date(int(year), first_month, int(day or 1))
    except ValueError as exc:
        raise ValueError("target-date must name a valid date or period") from exc


def target_stem(value: object) -> str | None:
    match = LINK.fullmatch(value.strip()) if isinstance(value, str) else None
    return match[1].strip().rsplit("/", 1)[-1] if match else None


def implementable_stereotype(model: mm.Metamodel, page: Page) -> dict:
    fields = page.fields
    stereotype = model.stereotypes.get(("functional-requirement", str(fields.get("stereotype"))), {})
    if fields.get("level") in (stereotype.get("implementable-levels") or []):
        return stereotype
    return {}


def use_case_slices(body: str) -> set[str]:
    """Read the existing top-level Cockburn sections and directly listed extensions."""
    chunks = re.split(r"^##[ \t]+([^\n]+)\n", body, flags=re.M)
    sections = {heading.strip(): content for heading, content in zip(chunks[1::2], chunks[2::2])}
    result = {"main"} if re.search(r"^\d+\.\s+\S", sections.get("Main flow", ""), re.M) else set()
    result.update(EXTENSION.findall(sections.get("Extensions", "")))
    return result


def assignment_problem(model: mm.Metamodel, page: Page, slice_id: str | None) -> str | None:
    stereotype = implementable_stereotype(model, page)
    if not stereotype:
        return "requirement level is not directly implementable"
    if slice_id is None:
        return None
    if stereotype.get("slice-format") != "cockburn":
        return "stereotype does not define a supported slice format"
    if slice_id not in use_case_slices(page.body):
        return f"slice {slice_id} does not exist in the use case's main flow or direct extensions"
    return None


def overlap_problems(assignments: list[Assignment]) -> list[str]:
    by_target: dict[str, set[Assignment]] = defaultdict(set)
    for assignment in assignments:
        by_target[assignment.target].add(assignment)
    problems = []
    for target, scopes in sorted(by_target.items()):
        for left, right in combinations(sorted(scopes, key=lambda a: (a.release, a.slice or "")), 2):
            if left.release != right.release and (None in (left.slice, right.slice) or left.slice == right.slice):
                problems.append(f"{target}: overlapping scope ({left.slice or 'whole'}, "
                                f"{right.slice or 'whole'}) in releases {left.release} and {right.release}")
    return problems


def check_entries(entries: dict[Path, Page], pages: dict[str, Page], model: mm.Metamodel) -> list[str]:
    problems = []
    releases: dict[str, Path] = {}
    assignments = []
    for path, entry in entries.items():
        fields = entry.fields
        kind, key = fields.get("kind"), fields.get("release-key")
        if fields.get("type") != TYPE:
            problems.append(f"{path}: type must be {TYPE}")
        if kind not in ("deliverable", "release"):
            problems.append(f"{path}: kind must be deliverable or release")
        if kind == "release":
            if not isinstance(key, str) or not key.strip() or key in UNPLANNED:
                problems.append(f"{path}: a release needs a non-empty release-key distinct from the unplanned values")
            elif key in releases:
                problems.append(f"{path}: duplicate release-key {key} also used by {releases[key]}")
            else:
                releases[key] = path
        elif key is not None:
            problems.append(f"{path}: only a release may have a release-key")
        try:
            order_key(fields.get("target-date"))
        except ValueError as exc:
            problems.append(f"{path}: {exc}")

        responsible = fields.get("responsible")
        if responsible is not None:
            party = pages.get(target_stem(responsible))
            if not party or (party.fields.get("type") != "stakeholder" and
                             (party.fields.get("type"), party.fields.get("kind")) != ("resource", "team")):
                problems.append(f"{path}: responsible must link an existing stakeholder or team resource")

        uses = fields.get("uses")
        if uses is not None:
            if not isinstance(uses, list) or any(
                    not (resource := pages.get(target_stem(link))) or resource.fields.get("type") != "resource"
                    for link in uses):
                problems.append(f"{path}: uses must list links to existing resources")

        targets = fields.get("targets")
        if not isinstance(targets, list) or not targets:
            problems.append(f"{path}: targets must list at least one linked requirement or building block")
            continue
        target_types = set()
        for target in targets:
            if not isinstance(target, dict) or set(target) - {"to", "slice"}:
                problems.append(f"{path}: each target must be a map with to and optional slice")
                continue
            stem = target_stem(target.get("to"))
            page = pages.get(stem)
            type_name = page.fields.get("type") if page else None
            if type_name not in ("functional-requirement", "building-block"):
                problems.append(f"{path}: target {target.get('to')} must link an existing requirement or building block")
                continue
            target_types.add(type_name)
            slice_id = target.get("slice")
            is_assignment = kind == "release" and type_name == "functional-requirement"
            if slice_id is not None and (not is_assignment or not isinstance(slice_id, str) or not slice_id.strip()):
                problems.append(f"{path}: slice must be a name on a release requirement target")
                continue
            if is_assignment:
                problem = assignment_problem(model, page, slice_id)
                if problem:
                    problems.append(f"{path}: {stem}: {problem}")
                elif isinstance(key, str) and key.strip() and key not in UNPLANNED:
                    assignments.append(Assignment(key, stem, slice_id))
        if len(target_types) > 1:
            problems.append(f"{path}: targets must refer to requirements or to building blocks, using one type per entry")
    return problems + overlap_problems(assignments)
