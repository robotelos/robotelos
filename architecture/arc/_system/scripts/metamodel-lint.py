#!/usr/bin/env python3
"""Lint `_system/metamodel/` against the files that must agree with it.

The metamodel is the single statement of the schema (DR-035); templates,
wiki folders and anchors are its consumers. Nothing
raises when they drift, so this script diffs them:

  * file names: `<construct>.<name>.md`, a stereotype's `stereotype.<type>.<name>.md`;
  * every type page: its template in every language under _system/templates/
    exists, `id: {{id}}` and `type:` match, its frontmatter keys equal
    universal + declared fields (an `optional` universal field may be left
    out), the wiki folder exists, its anchors exist, every link field names a relation
    whose edges allow this type as `from`, a field's `stereotypes:` names
    real values;
  * every stereotype (DR-044 points 20 to 27): it extends a type and is one
    of that type's `stereotype` values (or a project's own on an open type);
    a stereotype with fields, or of a type without a body, has a template in
    every language, whose keys are its fields; levels, level-scoped anchors
    and `<!-- levels: … -->` markers agree; `<!-- super -->` appears once at
    most, only in a stereotype template, before any levels marker; templates
    have no other comments and no placeholder in their frontmatter or nested
    in another; `default_stereotypes` in wiki.yaml names real stereotypes;
  * every `relation`: `from` / `to` types exist (or `any`), and every `from`
    type, or one of its stereotypes, declares a field for it;
  * every `framework`: section types exist, every wiki folder sits in exactly
    one section; `links` and section `docs` hold https:// URLs;
  * every `projection`: the types and fields it reads exist, and `output`
    names a shape, not a format;
  * no metamodel page carries a key from before metamodel 0.6 (meta#140), and
    no shipped metamodel page cites a bare `DR-NNN` or `FR-NNN`;
  * goal, domain-term and functional-requirement pages: a known stereotype,
    only the fields of their type and stereotype; FR pages one of the
    stereotype's levels and their required fields;
  * `translations` on any page: ISO 639-1 language codes, non-empty text;
  * wiki.yaml names the project language as an ISO 639-1 code;
  * diagram pages: the type's prefix or an old one, only declared fields,
    `diagram-type` and `syntax` from their lists, exactly one diagram block
    in the language `syntax` names, every `shows:` target an existing page;
  * resource pages: valid kind, paired amount and unit, optional availability
    dates and existing member links limited to teams;
  * roadmap entries: valid timing, typed targets and resources, and valid,
    non-overlapping release assignments;
  * every link in a relation field, on every page: its target is a page of
    a type the relation's edges allow for the type of the linking page
    (meta#154); `--no-targets` skips this check;
  * no link to a metamodel file under its name from before DR-044, and no
    template variable left on a wiki page.

Run from the repo root:  python3 _system/scripts/metamodel-lint.py [--no-targets]
Exit status 1 on any finding. Requires PyYAML.
"""
from __future__ import annotations

import argparse
import math
import re
import sys
from datetime import date, datetime
from pathlib import Path

try:
    import yaml
except ImportError:  # pragma: no cover
    sys.exit("metamodel-lint needs PyYAML:  pip install pyyaml")

sys.path.insert(0, str(Path(__file__).resolve().parent))
import fr_hierarchy  # noqa: E402
import metamodel as mmodel  # noqa: E402
import roadmap  # noqa: E402

ROOT = Path(__file__).resolve().parents[2]
MM = ROOT / "_system" / "metamodel"
TEMPLATES = ROOT / "_system" / "templates"
CUSTOM_TEMPLATES = ROOT / "custom" / "templates"
ANCHORS = ROOT / "_system" / "anchors"
_FM = re.compile(r"^---\s*\n(.*?)\n---\s*\n", re.DOTALL)
_KEY = re.compile(r"^([a-zA-Z][a-zA-Z0-9_-]*)\s*:", re.MULTILINE)

findings: list[str] = []


def fail(msg: str) -> None:
    findings.append(msg)


def frontmatter(path: Path) -> dict:
    if not path.is_file():
        fail(f"{path.relative_to(ROOT)}: missing")
        return {}
    m = _FM.match(path.read_text(encoding="utf-8"))
    if not m:
        fail(f"{path.relative_to(ROOT)}: no frontmatter")
        return {}
    try:
        return yaml.safe_load(m.group(1)) or {}
    except (ValueError, yaml.YAMLError) as e:  # noqa: PERF203
        fail(f"{path.relative_to(ROOT)}: YAML error: {e}")
        return {}


def template_keys(path: Path) -> set[str]:
    m = _FM.match(path.read_text(encoding="utf-8"))
    return set(_KEY.findall(m.group(1))) if m else set()


def anchor_names() -> set[str]:
    names: set[str] = set()
    for p in ANCHORS.glob("*.md"):
        if p.name == "README.md":
            continue
        names.add(p.stem)
        fm = frontmatter(p)
        names.update(str(a) for a in (fm.get("aliases") or []))
        if fm.get("title"):
            names.add(str(fm["title"]))
    return names


def load(construct: str, folder: str) -> dict[str, dict]:
    out: dict[str, dict] = {}
    for p in sorted((MM / folder).glob("*.md")):
        fm = frontmatter(p)
        if fm.get("type") != "metamodel" or fm.get("construct") != construct:
            fail(f"{p.relative_to(ROOT)}: expected type: metamodel, construct: {construct}")
            continue
        fm["_path"] = p
        if p.name != f"{construct}.{fm.get('name')}.md":
            fail(f"{p.relative_to(ROOT)}: file name must be {construct}.{fm.get('name')}.md")
        out[str(fm.get("name"))] = fm
    return out


def load_stereotypes() -> dict[tuple[str, str], dict]:
    """Product stereotypes plus a project's own under custom/stereotypes/."""
    out: dict[tuple[str, str], dict] = {}
    for old in (ROOT / "_system" / "notations", ROOT / "custom" / "notations", MM / "notations"):
        for p in sorted(old.glob("*.md")) if old.is_dir() else []:
            if p.name != "README.md":
                fail(f"{p.relative_to(ROOT)}: notations are stereotypes now (DR-044); "
                     "run new-project.sh migrate-stereotypes")
    for directory, custom in ((MM / "stereotypes", False), (ROOT / "custom" / "stereotypes", True)):
        for p in sorted(directory.glob("*.md")) if directory.is_dir() else []:
            if p.name == "README.md":
                continue
            fm = frontmatter(p)
            if fm.get("type") != "metamodel" or fm.get("construct") != "stereotype":
                fail(f"{p.relative_to(ROOT)}: expected type: metamodel, construct: stereotype")
                continue
            name, extends = str(fm.get("name") or ""), str(fm.get("extends") or "")
            if not name:
                fail(f"{p.relative_to(ROOT)}: stereotype has no name")
                continue
            if p.name != f"stereotype.{extends}.{name}.md":
                fail(f"{p.relative_to(ROOT)}: file name must be stereotype.{extends}.{name}.md")
            if (extends, name) in out:
                fail(f"{p.relative_to(ROOT)}: duplicate stereotype {name} of {extends}")
                continue
            fm["_path"], fm["_custom"] = p, custom
            out[(extends, name)] = fm
    return out


_PLACEHOLDER = re.compile(r"(?<!\{)\{(?!\{)([^{}]+)\}(?!\})")
_COMMENT = re.compile(r"<!--(.*?)-->", re.S)


def lint_template(path: Path, stereotype: bool, levels: list[str] | None) -> None:
    """DR-044 points 24 to 27 for one template file."""
    where = path.relative_to(ROOT)
    text = path.read_text(encoding="utf-8")
    fm, body = mmodel.split(text)
    if _PLACEHOLDER.search(fm.replace("{{", "").replace("}}", "")):
        fail(f"{where}: placeholder in frontmatter; placeholders belong in the body")
    for line in fm.splitlines():
        if line.strip().startswith("#") or re.search(r"\s#", line):
            fail(f"{where}: comment in frontmatter; explanations belong on the metamodel page")
            break
    stripped = strip_code(body).replace("{{", "").replace("}}", "")
    depth = 0
    for ch in stripped:
        depth += ch == "{"
        if depth > 1:
            fail(f"{where}: nested placeholder")
            break
        depth -= ch == "}" and depth > 0
    supers, first_level, super_at = 0, None, None
    for m in _COMMENT.finditer(body):
        inner = m.group(1).strip()
        if inner == "super":
            supers += 1
            super_at = m.start() if super_at is None else super_at
        elif inner.startswith("levels:"):
            first_level = m.start() if first_level is None else first_level
            names = [x.strip() for x in inner[len("levels:"):].split(",") if x.strip()]
            if levels is None:
                fail(f"{where}: levels marker, but the stereotype declares no levels")
            for level in names:
                if levels is not None and level not in levels:
                    fail(f"{where}: levels marker names unknown level {level}")
        else:
            fail(f"{where}: comment other than an assembly marker: <!-- {inner[:40]} -->")
    if supers and not stereotype:
        fail(f"{where}: <!-- super --> belongs only in a stereotype template")
    if supers > 1:
        fail(f"{where}: <!-- super --> appears {supers} times")
    if super_at is not None and first_level is not None and super_at > first_level:
        fail(f"{where}: <!-- super --> must stand before the first levels marker")


def template_files(type_name: str, stereotype: str = "", custom: bool = False) -> dict[str, Path]:
    """The template of a type or stereotype in every language folder: language → path."""
    name = f"template.{type_name}.{stereotype}.md" if stereotype else f"template.{type_name}.md"
    base = CUSTOM_TEMPLATES if custom else TEMPLATES
    return {lang.name: lang / name for lang in sorted(base.iterdir())
            if lang.is_dir()} if base.is_dir() else {}


def languages() -> list[str]:
    return sorted(p.name for p in TEMPLATES.iterdir() if p.is_dir()) if TEMPLATES.is_dir() else []


_LEVEL_MARK = re.compile(r"^<!--\s*levels:\s*(.*?)\s*-->\s*$", re.M)


def empty(value: object) -> bool:
    return value is None or (isinstance(value, (str, list, dict)) and not value)


def lint_domain_terms(spec: dict, universal: list[str]) -> None:
    folder = ROOT / spec["folder"]
    pages = {path.stem: frontmatter(path) for path in sorted(folder.glob("*.md"))}
    allowed = set(universal) | {field["name"] for field in spec["fields"]}
    stereotypes = next((f.get("values") or [] for f in spec["fields"] if f.get("name") == "stereotype"), [])
    ids = set()
    def resolve(reference):
        match = re.fullmatch(r"\[\[([^\]#|]+)(?:[|#][^\]]*)?\]\]", str(reference))
        return pages.get(match[1].rsplit("/", 1)[-1]) if match else None

    for stem, data in pages.items():
        where = folder.relative_to(ROOT) / f"{stem}.md"
        term_id = str(data.get("id") or "")
        if not re.fullmatch(rf"{re.escape(spec['prefix'])}-\d{{3,}}", term_id) or not stem.startswith(f"{term_id}-"):
            fail(f"{where}: ID and filename must use the {spec['prefix']}- prefix")
        if term_id in ids:
            fail(f"{where}: duplicate ID {term_id}")
        ids.add(term_id)
        if data.get("type") != spec["name"]:
            fail(f"{where}: type must be {spec['name']}")
        kind = data.get("stereotype")  # known stereotype and fields: lint_page_stereotypes

        parents = data.get("parent")
        if parents is not None:
            if not isinstance(parents, list) or len(parents) > 1:
                fail(f"{where}: parent must list at most one sum type")
            else:
                for parent in parents:
                    target = resolve(parent)
                    if target is data or not target or target.get("stereotype") != "sum-type":
                        fail(f"{where}: parent must resolve to another domain term with stereotype sum-type")

        for key, entry_keys in (
            ("attributes", {"name", "type", "multiplicity", "identifier"}),
            ("relationships", {"to", "label", "kind", "multiplicity"}),
        ):
            entries = data.get(key)
            if entries is None:
                continue
            if not isinstance(entries, list):
                fail(f"{where}: {key} must be a list")
                continue
            for entry in entries:
                if not isinstance(entry, dict) or set(entry) - entry_keys:
                    fail(f"{where}: invalid {key} entry")
                    continue
                if key == "attributes":
                    if not isinstance(entry.get("name"), str) or not entry["name"].strip():
                        fail(f"{where}: each attribute needs a name")
                    if "identifier" in entry and not isinstance(entry["identifier"], bool):
                        fail(f"{where}: identifier must be a boolean")
                    if entry.get("identifier") is True and kind != "entity":
                        fail(f"{where}: only entities can have identifier attributes")
                    continue
                target = resolve(entry.get("to", ""))
                if not target or target.get("stereotype") not in stereotypes:
                    fail(f"{where}: relationship target must resolve to a structured domain term")
                relation_kind = entry.get("kind")
                if relation_kind not in ("association", "aggregation", "composition", "generalization"):
                    fail(f"{where}: unknown relationship kind {relation_kind}")
                if relation_kind == "generalization" and target is data:
                    fail(f"{where}: a term cannot generalize itself")
                if relation_kind == "generalization" and "multiplicity" in entry:
                    fail(f"{where}: generalization does not carry multiplicity")


_FENCE = re.compile(r"^(`{3,}|~{3,})\s*([\w+-]*)")
_LINK = re.compile(r"\[\[([^\]#|]+)(?:[|#][^\]]*)?\]\]")


def fenced_languages(body: str) -> list[str]:
    """The info-string language of every fenced code block in a page body."""
    languages, open_fence = [], None
    for line in body.splitlines():
        match = _FENCE.match(line.strip())
        if not match:
            continue
        if open_fence is None:
            open_fence = match[1]
            languages.append(match[2].lower())
        elif match[1][0] == open_fence[0] and len(match[1]) >= len(open_fence) and not match[2]:
            open_fence = None
    return languages


def lint_diagrams(spec: dict, universal: list[str]) -> None:
    folder = ROOT / spec["folder"]
    fields = {f["name"]: f for f in spec.get("fields", [])}
    allowed = set(universal) | set(fields)
    prefixes = [str(spec["prefix"])] + [str(p) for p in spec.get("old-prefixes") or []]
    syntaxes = [str(v) for v in fields.get("syntax", {}).get("values") or []]
    stems = {path.stem for path in (ROOT / "wiki").rglob("*.md")} | \
            {path.stem for path in (ROOT / "raw" / "sources").glob("*.md")}
    for path in sorted(folder.glob("*.md")) if folder.is_dir() else []:
        where = path.relative_to(ROOT)
        data = frontmatter(path)
        page_id = str(data.get("id") or "")
        if not any(re.fullmatch(rf"{re.escape(p)}-\d{{3,}}", page_id) for p in prefixes) \
                or not path.stem.startswith(f"{page_id}-"):
            fail(f"{where}: ID and filename must use the prefix {' or '.join(prefixes)}")
        if data.get("type") != spec["name"]:
            fail(f"{where}: type must be {spec['name']}")
        for key in sorted(set(data) - allowed):
            fail(f"{where}: field {key} is not declared by {spec['name']}")
        for name, field in fields.items():
            value = data.get(name)
            if field.get("required") and empty(value):
                fail(f"{where}: required field {name} is missing or empty")
            elif field.get("kind") == "enum" and not empty(value) and value not in (field.get("values") or []):
                fail(f"{where}: {name} {value} is not one of {', '.join(map(str, field.get('values') or []))}")
        text = path.read_text(encoding="utf-8")
        body = text[_FM.match(text).end():] if _FM.match(text) else text
        blocks = [lang for lang in fenced_languages(body) if lang in syntaxes]
        if len(blocks) != 1:
            fail(f"{where}: needs exactly one diagram block ({' or '.join(syntaxes)}), found {len(blocks)}")
        elif data.get("syntax") in syntaxes and blocks[0] != data.get("syntax"):
            fail(f"{where}: the diagram block is {blocks[0]}, but syntax says {data.get('syntax')}")
        shows = data.get("shows") or []
        if not isinstance(shows, list):
            fail(f"{where}: shows must be a list of wikilinks")
            continue
        for link in shows:
            match = _LINK.fullmatch(str(link).strip())
            if not match:
                fail(f"{where}: shows entry {link} is not a wikilink")
            elif match[1].rsplit("/", 1)[-1] not in stems:
                fail(f"{where}: shows {match[1]}, which is no page")


def lint_quality_requirements(spec: dict) -> None:
    """Every quality requirement names one or more Q42 dimensions from the
    type's list. The ISO 25010 `attribute:` it replaced is a finding."""
    folder = ROOT / spec["folder"]
    field = next((f for f in spec.get("fields", []) if f.get("name") == "dimensions"), None)
    if field is None:
        return
    allowed = [str(v) for v in field.get("values") or []]
    for path in sorted(folder.glob("*.md")) if folder.is_dir() else []:
        where = path.relative_to(ROOT)
        data = frontmatter(path)
        if "attribute" in data:
            fail(f"{where}: attribute is replaced by dimensions (Q42)")
        dims = data.get("dimensions")
        dims = [dims] if isinstance(dims, str) else dims
        if not isinstance(dims, list) or not [d for d in dims if not empty(d)]:
            fail(f"{where}: dimensions must name one or more Q42 dimensions")
            continue
        for d in dims:
            if str(d) not in allowed:
                fail(f"{where}: dimension {d} is not one of {', '.join(allowed)}")


def lint_resources(spec: dict) -> None:
    folder = ROOT / spec["folder"]
    kinds = next((field.get("values", []) for field in spec.get("fields", [])
                  if field.get("name") == "kind"), [])
    wiki_pages = {path.stem for path in (ROOT / "wiki").rglob("*.md")}
    for path in sorted(folder.glob("*.md")):
        where = path.relative_to(ROOT)
        data = frontmatter(path)
        if not isinstance(data, dict):
            fail(f"{where}: frontmatter must be a mapping")
            continue
        kind = data.get("kind")
        if kind not in kinds:
            fail(f"{where}: kind is required and must be one of {', '.join(kinds)}")

        amount = data.get("amount")
        unit = data.get("unit")
        if (amount is None) != (unit is None):
            fail(f"{where}: amount and unit must be recorded together")
        if amount is not None and (type(amount) not in (int, float)
                                   or isinstance(amount, float) and not math.isfinite(amount)):
            fail(f"{where}: amount must be a finite number")
        if unit is not None and (not isinstance(unit, str) or not unit.strip()):
            fail(f"{where}: unit must be non-empty text")

        available = data.get("available")
        if available is not None:
            if not isinstance(available, dict) or set(available) - {"from", "until"}:
                fail(f"{where}: available must be a map with only from and until keys")
            else:
                for key, value in available.items():
                    if value is None:
                        continue
                    text = str(value)
                    try:
                        valid = date.fromisoformat(text).isoformat() == text
                    except ValueError:
                        valid = False
                    if not valid:
                        fail(f"{where}: available.{key} must be a date in YYYY-MM-DD format")

        members = data.get("members")
        if members is None or members == []:
            continue
        if kind != "team":
            fail(f"{where}: only a team can have members")
        if not isinstance(members, list):
            fail(f"{where}: members must be a list of wikilinks")
            continue
        for member in members:
            links = linked_pages(member) if isinstance(member, str) else []
            if not links:
                fail(f"{where}: member {member} is not a wikilink")
            elif links[0] not in wiki_pages:
                fail(f"{where}: member {links[0]} does not name an existing wiki page")


def lint_roadmap(model: mmodel.Metamodel) -> None:
    entries = {}
    targets = {}
    for type_name in (roadmap.TYPE, "functional-requirement", "building-block", "stakeholder", "resource"):
        spec = model.types.get(type_name)
        if not spec:
            continue
        for path in sorted((ROOT / spec["folder"]).glob("*.md")):
            where = path.relative_to(ROOT)
            try:
                page = roadmap.load_page(path.read_text(encoding="utf-8"))
            except (ValueError, yaml.YAMLError) as exc:
                if type_name == roadmap.TYPE:
                    fail(f"{where}: {exc}")
                continue
            if type_name == roadmap.TYPE:
                for field in sorted(set(page.fields) - model.allowed_keys(type_name)):
                    fail(f"{where}: field {field} is not declared by {type_name}")
                entries[where] = page
            else:
                targets[path.stem] = page
    for problem in roadmap.check_entries(entries, targets, model):
        fail(problem)


def check_translations(where, value) -> None:
    """One `translations:` map: ISO 639-1 codes to non-empty text."""
    if value is None:
        return
    if not isinstance(value, dict):
        fail(f"{where}: translations must map language codes to text, e.g. {{de: Schulungsanbieter}}")
        return
    for code, text in value.items():
        problem = mmodel.language_code_problem(code)
        if problem:
            fail(f"{where}: translations key {problem}")
        elif not isinstance(text, str) or not text.strip():
            fail(f"{where}: translations.{code} must be non-empty text")


def lint_translations() -> None:
    """`translations` maps ISO 639-1 codes to the page's title in that
    language (meta#143). Any page may carry it, metamodel pages and framework
    sections included (meta#65)."""
    paths = []
    for folder in (ROOT / "wiki", ROOT / "_system" / "metamodel", ROOT / "custom" / "stereotypes"):
        paths += sorted(folder.rglob("*.md")) if folder.is_dir() else []
    paths += sorted((ROOT / "raw" / "sources").glob("*.md")) if (ROOT / "raw" / "sources").is_dir() else []
    for path in paths:
        m = _FM.match(path.read_text(encoding="utf-8"))
        try:
            data = (yaml.safe_load(m.group(1)) or {}) if m else {}
        except (ValueError, yaml.YAMLError):
            data = {}
        if not isinstance(data, dict):
            continue
        where = path.relative_to(ROOT)
        check_translations(where, data.get("translations"))
        sections = data.get("sections") if data.get("construct") == "framework" else None
        for section in sections if isinstance(sections, list) else []:
            if isinstance(section, dict):
                check_translations(f"{where} section {section.get('id')}", section.get("translations"))


def lint_unique_ids() -> None:
    """Two pages must never share an ID (ISS-017). Branches that number in
    parallel can take the same `TYPE-NNN` under different slugs, and Git
    reports no conflict for that."""
    paths = sorted((ROOT / "wiki").rglob("*.md")) if (ROOT / "wiki").is_dir() else []
    paths += sorted((ROOT / "raw" / "sources").glob("*.md")) if (ROOT / "raw" / "sources").is_dir() else []
    seen: dict[str, Path] = {}
    for path in paths:
        # pages without frontmatter, or with broken YAML, are other checks'
        # concern: this one only compares the IDs it can read
        m = _FM.match(path.read_text(encoding="utf-8"))
        try:
            data = (yaml.safe_load(m.group(1)) or {}) if m else {}
        except (ValueError, yaml.YAMLError):
            data = {}
        page_id = str(data.get("id") or "").strip() if isinstance(data, dict) else ""
        if not page_id:
            continue
        if page_id in seen:
            fail(f"{path.relative_to(ROOT)}: duplicate ID {page_id}, also {seen[page_id].relative_to(ROOT)}")
        else:
            seen[page_id] = path


# Fields whose targets lint_domain_terms checks, and more strictly.
_TARGETS_CHECKED_ELSEWHERE = {("domain-term", "parent"), ("domain-term", "relationships")}


def linked_pages(value: object) -> list[str]:
    """The pages a relation field links: every entry that is one wikilink,
    and the `from` and `to` of every entry of a structured list."""
    stems: list[str] = []
    for entry in value if isinstance(value, list) else [value]:
        for end in [entry.get("from"), entry.get("to")] if isinstance(entry, dict) else [entry]:
            match = _LINK.fullmatch(str(end or "").strip())
            if match:
                stems.append(match[1].rsplit("/", 1)[-1])
    return stems


def lint_link_targets(types: dict, relations: dict, model: "mmodel.Metamodel", universal: list[dict]) -> None:
    """A relation's edges are a rule for every page (meta#154): a link in a
    relation field points at a page of a type the edges allow for the type of
    the linking page. A link to no page is Inspect's finding (broken links),
    and a value that is no wikilink (`raised-by: agent`) is none."""
    paths = sorted((ROOT / "wiki").rglob("*.md")) if (ROOT / "wiki").is_dir() else []
    paths += sorted((ROOT / "raw" / "sources").glob("*.md")) if (ROOT / "raw" / "sources").is_dir() else []
    pages: dict[Path, dict] = {}
    for path in paths:
        # as in lint_unique_ids: a page this check cannot read is another check's concern
        m = _FM.match(path.read_text(encoding="utf-8"))
        try:
            data = (yaml.safe_load(m.group(1)) or {}) if m else {}
        except (ValueError, yaml.YAMLError):
            data = {}
        if isinstance(data, dict) and data.get("type"):
            pages[path] = data
    type_of = {path.stem: str(data["type"]) for path, data in pages.items()}
    for path, data in pages.items():
        tn = str(data["type"])
        if tn not in types:
            continue
        fields = model.fields(tn, str(data.get("stereotype") or ""))
        if types[tn].get("universal", True):
            fields = fields + universal
        for f in fields:
            rel = relations.get(str(f.get("relation") or ""))
            if not rel or (tn, f["name"]) in _TARGETS_CHECKED_ELSEWHERE:
                continue
            allowed = [str(e.get("to")) for e in rel.get("edges", []) if e.get("from") in (tn, "any")]
            if not allowed or "any" in allowed:  # no edge from this type: the type check reports it
                continue
            for stem in linked_pages(data.get(f["name"])):
                target = type_of.get(stem)
                if target and target not in allowed:
                    fail(f"{path.relative_to(ROOT)}: {f['name']} links {stem} ({target}); "
                         f"relation {rel['name']} allows {', '.join(allowed)}")


_OLD_LINK_SCOPE = ("wiki", "_system", ".agents", "docs", "custom")
_CODE_SPAN = re.compile(r"(?<!`)(`+)(?!`).*?(?<!`)\1(?!`)")  # CommonMark: a run of n backticks closes with n


# A code span may run over lines, but not over a blank line (a new paragraph).
_CODE_SPAN_LINES = re.compile(r"(?<!`)(`+)(?!`)(?:(?!\n[ \t]*\n).)*?(?<!`)\1(?!`)", re.S)


def strip_code(text: str) -> str:
    """`text` without fenced blocks and code spans, which hold literal text."""
    out, in_fence = [], False
    for line in text.splitlines():
        if _FENCE.match(line.strip()):
            in_fence = not in_fence
            continue
        if not in_fence:
            out.append(line)
    return _CODE_SPAN_LINES.sub("", "\n".join(out))


def lint_old_names() -> None:
    """DR-044 point 28: no link to a metamodel file under its old name, and
    no `_templates/` path. Text in code spans and fenced blocks is no link."""
    pattern = mmodel.old_name_pattern()
    paths = [p for p in ROOT.glob("*.md") if p.name != "CHANGELOG.md"]
    for top in _OLD_LINK_SCOPE:
        base = ROOT / top
        if base.is_dir():
            paths += [p for p in base.rglob("*.md") if "superpowers" not in p.parts]
    for path in sorted(paths):
        text = path.read_text(encoding="utf-8")
        in_fence = False
        for line in text.splitlines():
            if _FENCE.match(line.strip()):
                in_fence = not in_fence
                continue
            if in_fence:
                continue
            line = _CODE_SPAN.sub("", line)
            m = pattern.search(line)
            old = m["stem"] if m else None
            new = mmodel.OLD_NAMES.get(old or "")
            if not m:
                m = re.search(r"(?<![\w.-])_templates/([\w-]+)\.md", line)
                old = m.group(0) if m else None
                new = mmodel.rewrite_old_names(old) if m else None
            if m:
                fail(f"{path.relative_to(ROOT)}: links {old}, now {new} "
                     "(run new-project.sh migrate-stereotypes)")
                break


def lint_page_stereotypes(spec: dict, stereotypes: dict, model: "mmodel.Metamodel") -> None:
    """A goal or domain-term page carries a known stereotype and only the
    fields of its type and stereotype."""
    folder = ROOT / spec["folder"]
    name = spec["name"]
    values = model.stereotype_values(name)
    field = model.stereotype_field(name) or {}
    for path in sorted(folder.glob("*.md")) if folder.is_dir() else []:
        where = path.relative_to(ROOT)
        data = frontmatter(path)
        kind = str(data.get("stereotype") or "")
        if kind and kind not in values:
            fail(f"{where}: unknown stereotype {kind}")
            continue
        if not kind and field.get("required"):
            fail(f"{where}: stereotype is required ({', '.join(values)})")
            continue
        allowed = model.allowed_keys(name, kind)
        for key in sorted(set(data) - allowed):
            fail(f"{where}: field {key} is not declared by {name}"
                 + (f" for stereotype {kind}" if kind else " without a stereotype"))


# Keys a metamodel page no longer carries (meta#140), and what replaced them.
REMOVED_KEYS: dict[str, dict[str, str]] = {
    "type": {"block": "is gone: the framework section that lists the type is its section",
             "naming": "is gone: the title rule is the first line of 'Writing a page'",
             "projections": "is gone: a projection's reads name the types it reads",
             "label_de": "is now translations: {de: …}", "old_prefixes": "is now old-prefixes"},
    "relation": {"reciprocity": "is gone: it follows from direction: symmetric",
                 "inverse_stored": "is gone: inverse naming a declared relation means stored",
                 "inverse_field": "is gone: the field is the relation that inverse names"},
    "framework": {"area": "is gone: the dashboard maps a framework to its area",
                  "blocks": "is now sections"},
    "projection": {"stored": "is gone: a projection is never stored",
                   "implemented": "is gone: the dashboard knows where it shows a projection",
                   "decision": "is gone: shipped metamodel pages cite no decision records"},
    "rule": {"applies_to": "is now applies-to", "source": "is now derived-from"},
    "stereotype": {"implementable_levels": "is now implementable-levels",
                   "delivery_states": "is now delivery-states"},
}
# What a projection shows, independent of how a tool draws it (meta#97).
SHAPES = ("list", "nested-list", "table", "matrix", "tree", "graph", "diagram")
_CITATION = re.compile(r"(?<![A-Za-z])((?:DR|FR)-\d{3})\b")


def main() -> int:
    parser = argparse.ArgumentParser(description="Lint _system/metamodel/ against the files that must agree with it.")
    parser.add_argument("--no-targets", action="store_true",
                        help="skip the check of link targets against the relations' edges")
    args = parser.parse_args()
    meta = frontmatter(MM / "meta-metamodel.md")
    universal = [f["name"] for f in meta.get("universal-fields", [])]
    # An optional universal field may sit on any page but need not be in a template.
    optional_universal = {f["name"] for f in meta.get("universal-fields", []) if f.get("optional")}
    kinds = set(meta.get("field-kinds", []))
    lifecycles = meta.get("lifecycles", {})

    types = load("type", "types")
    relations = load("relation", "relations")
    frameworks = load("framework", "frameworks")
    projections = load("projection", "projections")
    rules = load("rule", "rules")
    stereotypes = load_stereotypes()
    model = mmodel.Metamodel(ROOT)
    for error in model.errors:
        fail(error)
    anchors = anchor_names()
    langs = languages()
    if not langs:
        fail("_system/templates/ has no language folder")
    sections: dict[str, tuple[str, dict]] = {}
    for fw_name, fw in frameworks.items():
        for b in fw.get("sections", []):
            if b["id"] in sections:
                fail(f"section {b['id']} is declared by both {sections[b['id']][0]} and {fw_name}")
            sections[b["id"]] = (fw_name, b)

    def stereotype_fields(type_name: str) -> list[dict]:
        return [f for (tn, _), s in stereotypes.items() if tn == type_name
                for f in s.get("fields") or [] if isinstance(f, dict)]

    def check_field(where, owner: str, f: dict) -> None:
        if f.get("kind") not in kinds:
            fail(f"{where}: field {f.get('name')} has unknown kind {f.get('kind')}")
        if f.get("kind") in ("link", "link-list") and not f.get("relation"):
            fail(f"{where}: link field {f.get('name')} names no relation")
        rel = f.get("relation")
        if rel:
            if rel not in relations:
                fail(f"{where}: field {f['name']} names unknown relation {rel}")
            elif not any(e.get("from") in (owner, "any") for e in relations[rel].get("edges", [])):
                fail(f"{where}: relation {rel} has no edge from {owner}")
            if f.get("kind") not in ("link", "link-list", "structured-list"):
                fail(f"{where}: relation field {f['name']} must use link, link-list or structured-list")

    # --- types -------------------------------------------------------------
    bodyless: set[str] = set()
    for name, t in types.items():
        where = t["_path"].relative_to(ROOT)
        if "template" in t:
            fail(f"{where}: no template key; the template's path follows from the naming rule (DR-044)")
        values = [str(v) for v in ((model.stereotype_field(name) or {}).get("values") or [])]
        for f in t.get("fields", []):
            check_field(where, name, f)
            for s in f.get("stereotypes") or []:
                if s not in values:
                    fail(f"{where}: field {f['name']} names unknown stereotype {s}")
        default = t.get("default-stereotype")
        if default and default not in values:
            fail(f"{where}: default-stereotype {default} is not one of its stereotypes")
        if t.get("stereotypes-open") and not values:
            fail(f"{where}: stereotypes-open needs a stereotype field")
        declared = [f["name"] for f in t.get("fields", [])]
        expected_all = set(declared) | (set(universal) if t.get("universal", True) else set())
        for lang, tpl in template_files(name).items():
            if not tpl.is_file():
                fail(f"{where}: template {tpl.relative_to(ROOT)} missing")
                continue
            tfm, tbody = mmodel.split(tpl.read_text(encoding="utf-8"))
            if not tfm:
                fail(f"{tpl.relative_to(ROOT)}: no frontmatter")
                continue
            if not re.search(r"^id:\s*\{\{id\}\}\s*$", tfm, re.M):
                fail(f"{tpl.relative_to(ROOT)}: id is not {{{{id}}}}")
            if not re.search(rf"^type:\s*{re.escape(name)}\s*$", tfm, re.M):
                fail(f"{tpl.relative_to(ROOT)}: `type:` is not {name}")
            actual = set(mmodel.KEY.findall(tfm))
            expected = set(expected_all)
            if t.get("universal", True):
                expected -= optional_universal - actual
            if expected != actual:
                fail(f"{where}: fields differ from {tpl.relative_to(ROOT)} — only in metamodel: "
                     f"{sorted(expected - actual)}; only in template: {sorted(actual - expected)}")
            lint_template(tpl, stereotype=False, levels=None)
            if not tbody.strip():
                bodyless.add(name)
        folder = ROOT / str(t.get("folder", ""))
        if not folder.is_dir():
            fail(f"{where}: folder {t.get('folder')} does not exist")
        if t.get("lifecycle") not in lifecycles:
            fail(f"{where}: unknown lifecycle {t.get('lifecycle')}")
        for a in t.get("anchors", []):
            if a not in anchors:
                fail(f"{where}: anchor {a} not in _system/anchors/")
    for base, custom in ((TEMPLATES, False), (CUSTOM_TEMPLATES, True)):
        for tpl in sorted(base.glob("*/*.md")) if base.is_dir() else []:
            if tpl.name == "README.md":
                continue
            parts = tpl.name.split(".")
            if parts[0] != "template" or len(parts) not in (3, 4):
                fail(f"{tpl.relative_to(ROOT)}: file name must be template.<type>[.<stereotype>].md")
            elif parts[1] not in types:
                fail(f"{tpl.relative_to(ROOT)}: no type {parts[1]}")
            elif len(parts) == 3 and custom:
                fail(f"{tpl.relative_to(ROOT)}: a project adds stereotype templates, not type templates")
            elif len(parts) == 4 and (parts[1], parts[2]) not in stereotypes:
                fail(f"{tpl.relative_to(ROOT)}: no stereotype {parts[2]} of {parts[1]}")

    # --- stereotypes (DR-044 points 20 to 27) --------------------------------
    classifications = 0
    for name, t in types.items():
        values = [str(v) for v in ((model.stereotype_field(name) or {}).get("values") or [])]
        classifications += sum(1 for v in values if (name, v) not in stereotypes)
    for (extends, name), st in stereotypes.items():
        where = st["_path"].relative_to(ROOT)
        if extends not in types:
            fail(f"{where}: extends names no type ({extends})")
            continue
        t = types[extends]
        values = [str(v) for v in ((model.stereotype_field(extends) or {}).get("values") or [])]
        if st.get("_custom"):
            if not t.get("stereotypes-open"):
                fail(f"{where}: {extends} is not open to project stereotypes")
            elif name in values:
                fail(f"{where}: {name} is already a product stereotype of {extends}")
        elif name not in values:
            fail(f"{where}: {name} is not one of the stereotype values of {extends}")
        levels = st.get("levels")
        if levels is not None and (not levels or not all(isinstance(x, str) and x for x in levels)):
            fail(f"{where}: levels must be a non-empty list of names")
        level_list = [str(x) for x in levels] if levels else None
        for anchor in st.get("anchors") or []:
            scoped = anchor if isinstance(anchor, dict) else {"name": anchor}
            if str(scoped.get("name")) not in anchors:
                fail(f"{where}: anchor {scoped.get('name')} not in _system/anchors/")
            for level in scoped.get("levels") or []:
                if level not in (level_list or []):
                    fail(f"{where}: anchor {scoped.get('name')} names unknown level {level}")
        type_fields = {f["name"] for f in t.get("fields", [])}
        seen: set[str] = set()
        for field in st.get("fields") or []:
            if not isinstance(field, dict) or not field.get("name"):
                fail(f"{where}: each stereotype field needs a name")
                continue
            fname = str(field["name"])
            if fname in seen:
                fail(f"{where}: duplicate field {fname}")
            seen.add(fname)
            if fname in type_fields or fname in universal:
                fail(f"{where}: field {fname} is already declared by {extends}")
            check_field(where, extends, field)
        for level in st.get("implementable-levels") or []:
            if level not in (level_list or []):
                fail(f"{where}: implementable level {level} is not in levels")
        if "slice-format" in st and (extends != "functional-requirement" or st["slice-format"] != "cockburn"
                                     or "partial" not in (st.get("delivery-states") or [])):
            fail(f"{where}: slice-format cockburn requires a functional-requirement stereotype with partial delivery")
        delivery_values = next((f.get("values") or [] for f in t.get("fields", [])
                                if f.get("name") == "delivery"), [])
        for dstate in st.get("delivery-states") or []:
            if dstate not in delivery_values:
                fail(f"{where}: delivery state {dstate} is not a {extends} delivery value")
        needs_template = bool(seen) or extends in bodyless
        for lang, tpl in template_files(extends, name, custom=st.get("_custom", False)).items():
            if not tpl.is_file():
                if needs_template:
                    fail(f"{where}: template {tpl.relative_to(ROOT)} missing")
                continue
            keys = set(mmodel.template_keys(tpl))
            if keys != seen:
                fail(f"{where}: fields differ from {tpl.relative_to(ROOT)} — only in metamodel: "
                     f"{sorted(seen - keys)}; only in template: {sorted(keys - seen)}")
            lint_template(tpl, stereotype=True, levels=level_list)
            if level_list and not _LEVEL_MARK.search(tpl.read_text(encoding="utf-8")):
                fail(f"{tpl.relative_to(ROOT)}: no <!-- levels: … --> markers")
        if st.get("_custom") and needs_template:
            for lang in langs:
                if not (CUSTOM_TEMPLATES / lang / f"template.{extends}.{name}.md").is_file():
                    fail(f"{where}: template custom/templates/{lang}/template.{extends}.{name}.md missing")

    cfg = model.config
    if not (ROOT / "_system" / "wiki.yaml").is_file():
        pass  # no project here, only the schema (as in the lint's own tests)
    elif "language" not in cfg:
        fail("_system/wiki.yaml: names no project language; add language: <code> (ISO 639-1), e.g. language: en")
    else:
        problem = mmodel.language_code_problem(cfg["language"])
        if problem:
            fail(f"_system/wiki.yaml: language {problem}")
    if "default_notation" in cfg:
        fail("_system/wiki.yaml: default_notation is replaced by default_stereotypes (DR-044); "
             "run new-project.sh migrate-stereotypes")
    defaults = cfg.get("default_stereotypes") or {}
    if not isinstance(defaults, dict):
        fail("_system/wiki.yaml: default_stereotypes must map a type to a stereotype")
    else:
        for tn, sn in defaults.items():
            if tn not in types:
                fail(f"_system/wiki.yaml: default_stereotypes names unknown type {tn}")
            elif str(sn) not in model.stereotype_values(tn):
                fail(f"_system/wiki.yaml: default_stereotypes.{tn} {sn} is not one of its stereotypes")

    # --- relations ---------------------------------------------------------
    for name, r in relations.items():
        where = r["_path"].relative_to(ROOT)
        if r.get("direction") not in ("directed", "symmetric"):
            fail(f"{where}: direction must be directed | symmetric")
        for e in r.get("edges", []):
            for end in ("from", "to"):
                if e.get(end) != "any" and e.get(end) not in types:
                    fail(f"{where}: edge {end} {e.get(end)} is not a type")
            src = e.get("from")
            if src != "any":
                fields = [f["name"] for f in types[src].get("fields", [])] if src in types else []
                fields += [str(f.get("name")) for f in stereotype_fields(src)]
                if r["field"] not in fields and r["field"] not in universal:
                    fail(f"{where}: type {src} declares no field {r['field']}")

    # --- frameworks vs wiki folders ---------------------------------------
    folder_owner: dict[str, str] = {}
    listed_in: dict[str, list[str]] = {}
    for fw_name, fw in frameworks.items():
        where = fw["_path"].relative_to(ROOT)
        links = fw.get("links") or {}
        if not isinstance(links, dict):
            fail(f"{where}: links must be a map of name to URL")
        else:
            for key, url in links.items():
                if not (isinstance(url, str) and url.startswith("https://")):
                    fail(f"{where}: links.{key} is not an https:// URL")
        for b in fw.get("sections", []):
            docs = b.get("docs", [])
            if not isinstance(docs, list) or not all(
                    isinstance(u, str) and u.startswith("https://") for u in docs):
                fail(f"{where}: section {b['id']} docs must be a list of https:// URLs")
            for projection in b.get("projections", []):
                if projection not in projections:
                    fail(f"{where}: section {b['id']} lists unknown projection {projection}")
            for tn in b.get("types", []):
                if tn not in types:
                    fail(f"{where}: section {b['id']} lists unknown type {tn}")
                    continue
                folder = Path(types[tn]["folder"]).name
                if folder in folder_owner:
                    fail(f"{where}: folder {folder} is in {folder_owner[folder]} and {b['id']}")
                folder_owner[folder] = b["id"]
                listed_in.setdefault(tn, []).append(b["id"])
    wiki = ROOT / "wiki"
    for d in sorted(wiki.iterdir()) if wiki.is_dir() else []:
        if d.is_dir() and d.name not in folder_owner:
            fail(f"wiki/{d.name}/ belongs to no framework section")

    # --- projections -------------------------------------------------------
    for name, pr in projections.items():
        where = pr["_path"].relative_to(ROOT)
        if pr.get("output") not in SHAPES:
            fail(f"{where}: output {pr.get('output')} is no shape; name one of "
                 f"{', '.join(SHAPES)} and leave the format to the tool (meta#97)")
        for rd in pr.get("reads", []):
            tn = rd.get("type")
            if tn not in types:
                fail(f"{where}: reads unknown type {tn}")
                continue
            have = {f["name"] for f in types[tn].get("fields", [])} | set(universal) \
                | {str(f.get("name")) for f in stereotype_fields(tn)}
            for fld in rd.get("fields", []):
                if fld not in have:
                    fail(f"{where}: reads {tn}.{fld}, which is not declared")

    if "domain-term" in types:
        lint_domain_terms(types["domain-term"], universal)
        lint_page_stereotypes(types["domain-term"], stereotypes, model)
    if "goal" in types:
        lint_page_stereotypes(types["goal"], stereotypes, model)
    if "diagram" in types:
        lint_diagrams(types["diagram"], universal)
    if "quality-requirement" in types:
        lint_quality_requirements(types["quality-requirement"])
    if "resource" in types:
        lint_resources(types["resource"])
    if roadmap.TYPE in types:
        lint_roadmap(model)

    lint_unique_ids()
    lint_translations()
    lint_old_names()
    if not args.no_targets:
        lint_link_targets(types, relations, model,
                          [f for f in meta.get("universal-fields", []) if f.get("relation")])

    # --- functional-requirement instances -------------------------------
    fr_type = types.get("functional-requirement") or {}
    fr_fields = {f["name"]: f for f in fr_type.get("fields", [])}
    fr_dir = ROOT / str(fr_type.get("folder") or "wiki/functional-requirements")
    fr_values = model.stereotype_values("functional-requirement")
    fr_pages: dict[str, dict] = {}
    for page in sorted(fr_dir.glob("*.md")) if fr_dir.is_dir() else []:
        where = page.relative_to(ROOT)
        data = frontmatter(page)
        fr_pages[page.stem] = data
        if "notation" in data:
            fail(f"{where}: notation is now stereotype (DR-044); run new-project.sh migrate-stereotypes")
            continue
        sname = str(data.get("stereotype") or "")
        st = stereotypes.get(("functional-requirement", sname))
        if sname not in fr_values or not st:
            fail(f"{where}: stereotype {sname or '(missing)'} is not a functional-requirement stereotype")
            continue
        level = str(data.get("level") or "")
        if level not in (st.get("levels") or []):
            fail(f"{where}: level {level or '(missing)'} is not in stereotype {sname}")
        extra = [f for f in st.get("fields") or [] if isinstance(f, dict)]
        allowed = model.allowed_keys("functional-requirement", sname)
        for key in sorted(set(data) - allowed):
            fail(f"{where}: field {key} is not declared by functional-requirement or stereotype {sname}")
        for field in list(fr_fields.values()) + extra:
            if field.get("required") and empty(data.get(field["name"])):
                fail(f"{where}: required field {field['name']} is missing or empty")
        state = data.get("delivery")
        checked = data.get("delivery-checked")
        if state is not None:
            if state not in (fr_fields.get("delivery", {}).get("values") or []):
                fail(f"{where}: invalid delivery state {state}")
            elif state not in (st.get("delivery-states")
                               or fr_fields.get("delivery", {}).get("values") or []):
                fail(f"{where}: delivery {state} is not allowed in stereotype {sname}")
            if level not in (st.get("implementable-levels") or []):
                fail(f"{where}: delivery is not allowed at {sname} level {level}")
            if checked is None:
                fail(f"{where}: delivery requires delivery-checked")
        elif checked is not None:
            fail(f"{where}: delivery-checked without delivery")
        if checked is not None:
            # YAML turns these into date/datetime objects; str() gives ISO back.
            # A date alone, or a time without a zone, cannot order same-day checks.
            try:
                stamp = datetime.fromisoformat(str(checked).replace("Z", "+00:00"))
            except ValueError:
                stamp = None
            if stamp is None or stamp.tzinfo is None:  # a bare date parses as naive midnight
                fail(f"{where}: delivery-checked must be an ISO 8601 timestamp with time and timezone")
    # A use case refined by Agile features or stories (DR-038 amendment) is
    # `implemented` only when every refining story is (FR-031).
    children = fr_hierarchy.agile_children(fr_pages)
    for stem, d in fr_pages.items():
        if str(d.get("stereotype") or "") != "use-case" or d.get("delivery") != "implemented":
            continue
        stories, no_stories = fr_hierarchy.refining_stories(stem, fr_pages, children)
        for kid in no_stories:
            fail(f"wiki/functional-requirements/{stem}.md: delivery implemented, but refining {kid} has no stories")
        for st in stories:
            if fr_pages[st].get("delivery") != "implemented":
                fail(f"wiki/functional-requirements/{stem}.md: delivery implemented, but refining story "
                     f"{st} is {fr_pages[st].get('delivery') or 'without delivery'}; the use case is at most partial")

    for name, ru in rules.items():
        where = ru["_path"].relative_to(ROOT)
        tn = (ru.get("applies-to") or {}).get("type")
        if tn not in types and tn != "any":
            fail(f"{where}: applies-to unknown type {tn}")
        ap = ru.get("applies-to") or {}
        if ap.get("notation"):
            fail(f"{where}: applies-to.notation is now applies-to.stereotype (DR-044)")
        if ap.get("stereotype"):
            st = stereotypes.get((str(tn), str(ap["stereotype"])))
            if not st:
                fail(f"{where}: applies-to unknown stereotype {ap['stereotype']} of {tn}")
            else:
                lv = ap.get("level") or []
                for level in lv if isinstance(lv, list) else [lv]:
                    if level not in (st.get("levels") or []):
                        fail(f"{where}: applies-to unknown level {level} of {ap['stereotype']}")
        if ru.get("action") not in ("auto-fix", "ask", "issue"):
            fail(f"{where}: action must be auto-fix | ask | issue")

    # Keys from before metamodel 0.6 (meta#140), and citations of meta's own
    # decisions and requirements, which mean other pages in a derived project.
    for construct, pages in (("type", types), ("relation", relations), ("framework", frameworks),
                             ("projection", projections), ("rule", rules),
                             ("stereotype", {k: v for k, v in stereotypes.items()})):
        for page in pages.values():
            for key in sorted(REMOVED_KEYS.get(construct, {}).keys() & page.keys()):
                fail(f"{page['_path'].relative_to(ROOT)}: {key} {REMOVED_KEYS[construct][key]} (metamodel 0.6)")
    for path in sorted(MM.rglob("*.md")):
        for n, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
            for cited in _CITATION.findall(line):
                fail(f"{path.relative_to(ROOT)}:{n}: cites {cited}; a project numbers its own, "
                     "so state the rule or reason in words")

    for path in sorted((ROOT / "wiki").rglob("*.md")) if (ROOT / "wiki").is_dir() else []:
        text = _CODE_SPAN.sub("", re.sub(r"^(`{3,}|~{3,}).*?^\1", "", path.read_text(encoding="utf-8"), flags=re.M | re.S))
        if re.search(r"\{\{(id|title|date)\}\}", text):
            fail(f"{path.relative_to(ROOT)}: template variable left on the page")

    if findings:
        print(f"metamodel-lint: {len(findings)} finding(s)")
        for f in findings:
            print("  -", f)
        return 1
    print(f"metamodel-lint: OK — {len(types)} types, {len(stereotypes)} stereotypes "
          f"({classifications} classification values without a page), {len(relations)} relations, "
          f"{len(sections)} sections, {len(projections)} projections, {len(rules)} rules")
    return 0


if __name__ == "__main__":
    sys.exit(main())
