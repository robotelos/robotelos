"""Carry a project over to types and stereotypes (DR-044, metamodel 0.5).

Used by `migrate-stereotypes.py` (the migration a project runs once) and by
`delivery.py` (which compares a page with its delivery baseline as this
migration would have rewritten it, so the migration's own changes are no
drift). The metamodel it reads is the one in `model_root`: the product's,
since the migration runs from meta before sync brings the new files.
"""
from __future__ import annotations

import re
import os
import subprocess
import tempfile
from pathlib import Path


import metamodel as mm

yaml = mm.yaml

FR_FOLDER = "wiki/functional-requirements"
LEGACY_LEVELS = ("epic", "feature", "story")
# The first dashboard release that reads the layout of metamodel 0.5. Step 2
# of DR-044 point 30 publishes it; the migration pins a project to it.
# 0.20.0 and 0.21.0 shipped without it (metamodel 0.3 and 0.4).
DASHBOARD_VERSION = "0.22.0"


# --- one page ----------------------------------------------------------------
def _blocks(fm: str) -> list[tuple[str | None, list[str]]]:
    """Frontmatter lines grouped by top-level key: (key, lines). A key's block
    runs over the indented or comment lines that follow it."""
    out: list[tuple[str | None, list[str]]] = []
    for line in fm.split("\n"):
        m = re.match(r"^([A-Za-z][\w-]*)\s*:", line)
        if m:
            out.append((m.group(1), [line]))
        elif out and (line.startswith((" ", "\t", "#")) or not line.strip()):
            out[-1][1].append(line)
        else:
            out.append((None, [line]))
    return out


def _empty(value: object) -> bool:
    return value is None or (isinstance(value, (str, list, dict)) and not value)


def migrate_page(text: str, model: mm.Metamodel) -> str:
    """One wiki page: `notation:` becomes `stereotype:` on a functional
    requirement, empty keys that belong neither to the page's type nor to its
    stereotype go, and links to old metamodel names are rewritten."""
    fm, body = mm.split(text)
    if fm:
        data = mm.load_yaml(text)
        type_name = str(data.get("type") or "")
        if type_name == "functional-requirement" and "notation" in data and "stereotype" not in data:
            fm = re.sub(r"^notation:", "stereotype:", fm, count=1, flags=re.M)
            data["stereotype"] = data.pop("notation")
        if type_name in model.types:
            allowed = model.allowed_keys(type_name, str(data.get("stereotype") or ""))
            kept = []
            for key, lines in _blocks(fm):
                if key and key not in allowed and key in data and _empty(data[key]) \
                        and key in model.all_type_keys(type_name):
                    continue
                kept.extend(lines)
            fm = "\n".join(kept)
        text = f"---\n{fm}\n---\n{body}"
    return mm.rewrite_old_names(text)


# --- the project ---------------------------------------------------------------
def legacy_requirements(root: Path) -> list[Path]:
    """FR pages from before DR-038: `stereotype:` holds a level, no `level:`."""
    folder = root / FR_FOLDER
    out = []
    for p in sorted(folder.glob("*.md")) if folder.is_dir() else []:
        fm, _ = mm.split(p.read_text(encoding="utf-8"))
        m = re.search(r"^stereotype:[ \t]*([^#\n]*)", fm, re.M)
        if m and m.group(1).strip().strip("\"'").lower() in LEGACY_LEVELS \
                and not re.search(r"^level:", fm, re.M):
            out.append(p)
    return out


def old_notation_files(root: Path) -> list[Path]:
    """A project's own notations and any file beside them: everything in
    custom/notations/ and _system/notations/ but the README. No project has
    any, so the migration stops when it finds one (DR-044 point 30)."""
    out = []
    for folder in (root / "custom" / "notations", root / "_system" / "notations"):
        out += [p for p in sorted(folder.rglob("*"))
                if (p.is_file() or p.is_symlink()) and p != folder / "README.md"] if folder.is_dir() else []
    return out


def old_product_files(root: Path) -> list[Path]:
    """`_templates/`, the metamodel files under their old names, and the old
    notation folders' READMEs, which sync would otherwise leave behind."""
    out: list[Path] = []
    for folder in (root / "_templates", root / "_system" / "metamodel" / "notations"):
        out += sorted(p for p in folder.rglob("*") if p.is_file()) if folder.is_dir() else []
    mmdir = root / "_system" / "metamodel"
    for p in sorted(mmdir.rglob("*.md")) if mmdir.is_dir() else []:
        if p.stem in mm.OLD_NAMES:
            out.append(p)
    for readme in (root / "custom" / "notations" / "README.md", root / "_system" / "notations" / "README.md"):
        if readme.is_file():
            out.append(readme)
    return sorted(set(out))


def reasons(root: Path) -> list[str]:
    """Why a project still needs this migration; empty when it does not."""
    out = []
    fr = root / FR_FOLDER
    pages = [p for p in sorted(fr.glob("*.md")) if re.search(r"^notation:", mm.split(
        p.read_text(encoding="utf-8"))[0], re.M)] if fr.is_dir() else []
    if pages:
        out.append(f"{len(pages)} functional requirement(s) with notation: instead of stereotype:")
    if (root / "_templates").is_dir():
        out.append("_templates/ instead of _system/templates/<language>/")
    if any((root / "_system" / "metamodel" / d).is_dir() for d in ("notations",)) or \
            any(p.stem in mm.OLD_NAMES for p in (root / "_system" / "metamodel").rglob("*.md")):
        out.append("metamodel files under their old names")
    if old_notation_files(root):
        out.append("project notations in custom/notations/ or _system/notations/")
    if re.search(r"^default_notation:", _read(root / "_system" / "wiki.yaml"), re.M):
        out.append("default_notation in _system/wiki.yaml")
    return out


def _read(path: Path) -> str:
    return path.read_text(encoding="utf-8") if path.is_file() else ""


def unsafe(root: Path, paths: list[Path]) -> list[str]:
    """Those of `paths` git could not bring back: uncommitted, untracked or
    ignored. Raises RuntimeError when git cannot answer."""
    if not paths:
        return []
    rel = [str(p.relative_to(root)) for p in paths]
    try:
        status = subprocess.run(["git", "-C", str(root), "-c", "core.quotePath=false", "status",
                                 "--porcelain", "--ignored", "--untracked-files=all", "--", *rel],
                                capture_output=True, text=True, check=True).stdout
    except (OSError, subprocess.CalledProcessError) as e:
        raise RuntimeError(f"git status failed in {root}: {e}") from e
    return sorted({line[3:] for line in status.splitlines() if line[3:]})


def _inside(root: Path, path: Path) -> bool:
    """`path` lies inside `root`, and neither it nor a folder between them is
    a symbolic link, so writing it cannot reach outside the project. `path`
    need not exist yet."""
    try:
        rel = path.relative_to(root)
    except ValueError:
        return False
    if any(part in ("..", ".") for part in rel.parts) or \
            not path.resolve().is_relative_to(root.resolve()):
        return False
    current = root
    for part in rel.parts:
        current = current / part
        if current.is_symlink():
            return False
    return True


def _write(path: Path, content: str) -> None:
    """Replace `path` in one step: an interrupted run leaves the old file or
    the new one, never a part of either. The file keeps its permissions; a
    new one gets the usual ones (umask)."""
    path.parent.mkdir(parents=True, exist_ok=True)
    if path.exists():
        mode = path.stat().st_mode & 0o7777
    else:
        umask = os.umask(0)
        os.umask(umask)
        mode = 0o666 & ~umask
    data = content.encode("utf-8")
    fd, tmp = tempfile.mkstemp(dir=path.parent, prefix=f".{path.name}.", suffix=".tmp")
    try:
        with os.fdopen(fd, "wb") as f:
            f.write(data)
        os.chmod(tmp, mode)
        os.replace(tmp, path)
    except BaseException:
        Path(tmp).unlink(missing_ok=True)
        raise


def migrate(root: Path, model_root: Path, log=print) -> list[str]:
    """Run the migration on `root`. Returns notes for the human; raises
    SystemExit with a message when it must not run."""
    root, model_root = Path(root), Path(model_root)
    if yaml is None:
        raise SystemExit("the migration needs PyYAML: pip install pyyaml")
    legacy = legacy_requirements(root)
    if legacy or (root / "wiki" / "use-cases").is_dir():
        raise SystemExit("functional requirements from before DR-038 (stereotype: epic|feature|story "
                         "and no level:) or wiki/use-cases/ remain; run migrate-requirements first:\n"
                         + "\n".join(f"  {p.relative_to(root)}" for p in legacy))
    model = mm.Metamodel(model_root)
    if not model.types:
        raise SystemExit(f"no metamodel 0.5 types in {model_root}")
    notations = old_notation_files(root)
    if notations:
        raise SystemExit("this project has its own notations (or files beside them). The migration "
                         "does not carry them over; no project had any when it was written. Create "
                         "each as a stereotype page in custom/stereotypes/ and a template in "
                         "custom/templates/<language>/ by hand (see custom/stereotypes/README.md), "
                         "delete the old files, commit, and run again:\n"
                         + "\n".join(f"  {p.relative_to(root)}" for p in notations))

    # Everything is worked out and checked before the first write, so a
    # refusal leaves the project as it was.
    writes: dict[Path, str] = {}

    # Nothing may be lost that git could not bring back.
    doomed = old_product_files(root)
    at_risk = unsafe(root, doomed)
    if at_risk:
        raise SystemExit("these files would be deleted, but they are uncommitted, untracked or "
                         "ignored by git, so git could not bring them back:\n"
                         + "\n".join(f"  {p}" for p in at_risk)
                         + "\nCommit them (or move them away) and run again.")

    # The project's own stereotypes count for the pages that use them.
    model = mm.Metamodel(model_root)
    model.stereotypes.update(mm.Metamodel(root).stereotypes)

    texts = [p for p in sorted((root / "wiki").rglob("*.md"))] if (root / "wiki").is_dir() else []
    texts += sorted((root / "raw" / "sources").glob("*.md")) if (root / "raw" / "sources").is_dir() else []
    for folder in ("docs", "custom", ".agents"):
        base = root / folder
        texts += [p for p in sorted(base.rglob("*.md")) if "superpowers" not in p.parts] if base.is_dir() else []
    texts += [p for p in sorted(root.glob("*.md")) if p.name not in ("CHANGELOG.md",)]
    texts += [root / "_system" / "index.md"]
    outside, broken = [], []
    for p in texts:
        if not p.exists() or p in doomed or p in writes:
            continue
        if not _inside(root, p):
            outside.append(str(p.relative_to(root)))
            continue
        old = p.read_text(encoding="utf-8")
        try:
            if p.is_relative_to(root / "wiki"):
                new = migrate_page(old, model)
            else:
                new = mm.rewrite_old_names(old)
        except yaml.YAMLError as e:
            broken.append(f"{p.relative_to(root)}: {' '.join(str(e).split())}")
            continue
        if new != old:
            writes[p] = new
    if broken:
        raise SystemExit("these pages have frontmatter that is not valid YAML; fix them and run again:\n"
                         + "\n".join(f"  {b}" for b in broken))

    wiki_yaml = root / "_system" / "wiki.yaml"
    cfg = _read(wiki_yaml)
    if cfg:
        new = cfg
        m = re.search(r"^default_notation:[ \t]*([^#\n]*)(.*)$", new, re.M)
        if m and m.group(1).strip():
            new = new[:m.start()] + ("default_stereotypes:  # the stereotype new pages get, per type\n"
                                     f"  functional-requirement: {m.group(1).strip()}") + new[m.end():]
        elif m:
            new = new[:m.start()] + new[m.end() + 1:]
        new = re.sub(r"^# default_notation:.*$",
                     "# default_stereotypes: {functional-requirement: agile}  # optional: the stereotype new pages get, per type (FR-004)",
                     new, flags=re.M)
        new = re.sub(r'^(dashboard_version:[ \t]*)"?[^"#\n]*"?', rf'\g<1>"{DASHBOARD_VERSION}"', new, flags=re.M)
        if new != cfg:
            writes[wiki_yaml] = new

    escaping = sorted(str(t.relative_to(root)) if t.is_relative_to(root) else str(t)
                      for t in writes if not _inside(root, t))
    if escaping:
        raise SystemExit("these files would be written through a symbolic link, so possibly outside "
                         "the project; replace the links with real files or folders and run again:\n"
                         + "\n".join(f"  {e}" for e in escaping))

    for target, text in writes.items():
        _write(target, text)
    notes: list[str] = []
    if wiki_yaml in writes:
        log("  updated _system/wiki.yaml: default_stereotypes, dashboard_version")
    changed = len(writes) - (wiki_yaml in writes)
    log(f"  rewrote {changed} file(s): notation: → stereotype:, empty keys outside type and stereotype, old metamodel links")
    if outside:
        notes.append("left alone, because they are symbolic links or lie outside the project; "
                     "rewrite old metamodel links in them by hand: " + ", ".join(outside))

    for p in doomed:
        if p.exists():
            p.unlink()
    for folder in (root / "_templates", root / "_system" / "metamodel" / "notations",
                   root / "_system" / "notations", root / "custom" / "notations"):
        if folder.is_dir():
            for d in sorted(folder.rglob("*"), reverse=True):
                if d.is_dir() and not any(d.iterdir()):
                    d.rmdir()
            if not any(folder.iterdir()):
                folder.rmdir()
    log(f"  deleted {len(doomed)} old file(s): _templates/, old metamodel names, notation READMEs")
    return notes
