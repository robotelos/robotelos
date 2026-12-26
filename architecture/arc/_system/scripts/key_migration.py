"""Carry a project's page keys over to metamodel 0.6 (meta#140).

Used by `migrate-keys.py`. Table-driven: a later key rename adds a row to
`PAGE_KEYS` or `STEREOTYPE_KEYS` and needs no new command.
"""
from __future__ import annotations

import re
from pathlib import Path

import metamodel as mm
import stereotype_migration as sm

# The first dashboard release that reads metamodel 0.6.
DASHBOARD_VERSION = "0.23.0"

# Frontmatter keys on wiki pages and in templates: old → new, None = removed.
PAGE_KEYS: dict[str, str | None] = {
    "short_title": "short-title",
    "context_role": "context-role",
    "tile_claim": None,
}
# Keys in a project's own stereotypes (custom/stereotypes/).
STEREOTYPE_KEYS: dict[str, str | None] = {
    "implementable_levels": "implementable-levels",
    "delivery_states": "delivery-states",
}


def _files(root: Path) -> list[Path]:
    out: list[Path] = []
    for folder in ("wiki", "custom/templates", "custom/stereotypes"):
        base = root / folder
        if base.is_dir():
            out += sorted(p for p in base.rglob("*.md") if p.name != "README.md")
    return out


def _table(root: Path, path: Path) -> dict[str, str | None]:
    if path.is_relative_to(root / "custom" / "stereotypes"):
        # a project stereotype's fields name page keys inside `{name: …}`
        return {**STEREOTYPE_KEYS, **PAGE_KEYS}
    return PAGE_KEYS


def migrate_text(text: str, table: dict[str, str | None]) -> tuple[str, list[str]]:
    """One file: renamed keys, removed keys with their value. Returns the new
    text and the values that were removed, as `key: value` lines."""
    fm, body = mm.split(text)
    if not fm:
        return text, []
    dropped: list[str] = []
    lines: list[str] = []
    for key, block in sm._blocks(fm):
        if key in table:
            new = table[key]
            if new is None:
                value = "\n".join(block)[len(key) + 1:].strip()
                if value and value not in ('""', "''", "[]", "{}", "null", "~"):
                    dropped.append(f"{key}: {value}")
                continue
            block = [new + block[0][len(key):]] + block[1:]
        lines += block
    new_fm = "\n".join(lines)
    for old, new in table.items():               # field names in `{name: …}` and `fields: [...]`
        pattern = re.compile(r"(\{\s*name:\s*)%s\b" % re.escape(old))
        if new is None:
            new_fm = "\n".join(l for l in new_fm.split("\n") if not pattern.search(l))
        else:
            new_fm = pattern.sub(r"\g<1>" + new, new_fm)
    if new_fm == fm:
        return text, dropped
    return text.replace(fm, new_fm, 1), dropped


def _version(v: str) -> tuple[int, ...]:
    try:
        return tuple(int(x) for x in v.split("."))
    except ValueError:
        return ()


def reasons(root: Path) -> list[str]:
    """Why a project still needs this migration; empty when it does not."""
    out = []
    n = 0
    for p in _files(root):
        text = p.read_text(encoding="utf-8")
        if migrate_text(text, _table(root, p))[0] != text:
            n += 1
    if n:
        out.append(f"{n} file(s) with keys from before metamodel 0.6 ({', '.join(PAGE_KEYS)}, …)")
    wiki_yaml = root / "_system" / "wiki.yaml"
    m = re.search(r'^dashboard_version:[ \t]*"?([^"#\s]*)', wiki_yaml.read_text(encoding="utf-8"), re.M)
    if m and _version(m.group(1)) < _version(DASHBOARD_VERSION):
        out.append(f"dashboard_version {m.group(1)} cannot read metamodel 0.6 (needs {DASHBOARD_VERSION})")
    return out


def migrate(root: Path, log=print) -> list[str]:
    """Run the migration on `root`. Returns notes for the human: the values
    of removed keys, so nothing goes unseen."""
    root = Path(root)
    writes: dict[Path, str] = {}
    notes: list[str] = []
    for p in _files(root):
        text = p.read_text(encoding="utf-8")
        new, dropped = migrate_text(text, _table(root, p))
        if new != text:
            writes[p] = new
        notes += [f"{p.relative_to(root)}: removed {d}" for d in dropped]
    wiki_yaml = root / "_system" / "wiki.yaml"
    cfg = wiki_yaml.read_text(encoding="utf-8")
    pinned = re.sub(r'^(dashboard_version:[ \t]*)"?[^"#\n]*"?', rf'\g<1>"{DASHBOARD_VERSION}"', cfg, flags=re.M)
    if pinned != cfg:
        writes[wiki_yaml] = pinned
    escaping = sorted(str(t.relative_to(root)) for t in writes if not sm._inside(root, t))
    if escaping:
        raise SystemExit("these files would be written through a symbolic link, so possibly outside "
                         "the project; replace the links with real files and run again:\n"
                         + "\n".join(f"  {e}" for e in escaping))
    for target, text in writes.items():
        sm._write(target, text)
    if wiki_yaml in writes:
        log(f"  updated _system/wiki.yaml: dashboard_version {DASHBOARD_VERSION}")
    log(f"  rewrote {len(writes) - (wiki_yaml in writes)} file(s): "
        + ", ".join(f"{k} → {v}" if v else f"{k} removed" for k, v in {**PAGE_KEYS, **STEREOTYPE_KEYS}.items()))
    return notes
