"""Read the metamodel: types, stereotypes and the templates that go with them.

Shared by metamodel-lint.py, new-page.py, delivery.py and the
migrate-stereotypes migration, so they agree on where the files are and which
fields a page of a given type and stereotype carries (DR-044).

File names follow `<construct>.<name>.md`, and a stereotype's
`stereotype.<type>.<name>.md`. Templates live in
`_system/templates/<language>/template.<type>.md` and
`template.<type>.<stereotype>.md`; a project's own stereotypes and their
templates in `custom/stereotypes/` and `custom/templates/<language>/`.
Requires PyYAML, except for the old-name table and `split`.
"""
from __future__ import annotations

import re
import subprocess
import unicodedata
from pathlib import Path

try:
    import yaml
except ImportError:  # the light checks (old names, reasons) run without it
    yaml = None

FM = re.compile(r"^---[ \t]*\n(.*?)\n?---[ \t]*(?:\n|$)", re.DOTALL)
KEY = re.compile(r"^([a-zA-Z][a-zA-Z0-9_-]*)\s*:", re.MULTILINE)
LEVEL_MARK = re.compile(r"^<!--\s*levels:\s*(.*?)\s*-->\s*$", re.M)
SUPER_MARK = "<!-- super -->"
DEFAULT_LANGUAGE = "en"
# The two-letter codes of ISO 639-1, for the project language and `translations`.
ISO_639_1 = frozenset("""
    aa ab ae af ak am an ar as av ay az ba be bg bi bm bn bo br bs ca ce ch co cr
    cs cu cv cy da de dv dz ee el en eo es et eu fa ff fi fj fo fr fy ga gd gl gn
    gu gv ha he hi ho hr ht hu hy hz ia id ie ig ii ik io is it iu ja jv ka kg ki
    kj kk kl km kn ko kr ks ku kv kw ky la lb lg li ln lo lt lu lv mg mh mi mk ml
    mn mr ms mt my na nb nd ne ng nl nn no nr nv ny oc oj om or os pa pi pl ps pt
    qu rm rn ro ru rw sa sc sd se sg si sk sl sm sn so sq sr ss st su sv sw ta te
    tg th ti tk tl tn to tr ts tt tw ty ug uk ur uz ve vi vo wa wo xh yi yo za zh
    zu
""".split())


def language_code_problem(code) -> str | None:
    """Why `code` is not an ISO 639-1 language code, or None if it is one."""
    if code is False:  # YAML reads an unquoted `no` (Norwegian) as false
        return "is false: quote Norwegian as 'no', since YAML reads an unquoted no as false"
    if not isinstance(code, str) or code not in ISO_639_1:
        return f"{code} is not a two-letter language code (ISO 639-1)"
    return None

# Construct folder and file prefix under _system/metamodel/.
CONSTRUCTS = {
    "type": "types",
    "relation": "relations",
    "framework": "frameworks",
    "projection": "projections",
    "rule": "rules",
    "stereotype": "stereotypes",
}

# Metamodel file names before DR-044 (metamodel 0.5) and after. The migration
# rewrites links with this table, and the check reports links still using an
# old name. Notations became stereotypes of functional-requirement.
_OLD = {
    "fw": ("framework", ["arc42", "commons", "req42"]),
    "notation": ("stereotype.functional-requirement", ["agile", "ears", "prose", "use-case"]),
    "proj": ("projection", ["addressed-by", "backlog-ranking", "bb-tree", "concepts-applied",
                            "context-diagram", "deployment-diagram", "entity-diagram",
                            "goal-coverage", "goal-tree", "sequence-diagram", "story-map",
                            "terminology-graph", "whitebox"]),
    "rel": ("relation", ["amends", "applies-to", "beneficiary", "concerns", "connects", "drivers",
                         "goal", "hosts", "ingested-pages", "owner", "parent", "primary-actor",
                         "raised-by", "realizes", "related", "relationships",
                         "scope-building-block", "shaped-by", "shows", "sources", "steps",
                         "superseded-by", "uses"]),
    "rule": ("rule", ["fr-traces-to-goal", "one-term-per-meaning", "related-reciprocal",
                      "runtime-matches-uses", "same-slug-same-concept",
                      "structure-needs-stereotype"]),
    "type": ("type", ["building-block", "constraint", "context", "crosscutting-concept",
                      "decision-record", "deployment-node", "diagram", "domain-term",
                      "external-interface", "functional-requirement", "goal", "issue",
                      "quality-requirement", "runtime-scenario", "solution-strategy", "source",
                      "stakeholder"]),
}
OLD_NAMES: dict[str, str] = {
    f"{old}-{name}": f"{new}.{name}" for old, (new, names) in _OLD.items() for name in names
}
OLD_FOLDERS = {"notations": "stereotypes"}  # _system/metamodel/notations/ → stereotypes/


def old_name_pattern() -> re.Pattern:
    """Matches an old metamodel file name used as a link target or a path:
    `[[type-goal]]`, `[[rel-goal|goal]]`, `types/type-goal.md`, and the same
    inside a URL. Group `dir` is an optional `notations/` before it."""
    names = "|".join(re.escape(n) for n in sorted(OLD_NAMES, key=len, reverse=True))
    return re.compile(rf"(?<![\w.-])(?P<dir>notations/)?(?P<stem>{names})(?=\.md\b|\]\]|\||#)")


def rewrite_old_names(text: str) -> str:
    """Rewrite links and paths that use an old metamodel file name, and
    `_templates/<type>.md` paths, to the DR-044 names."""
    text = old_name_pattern().sub(lambda m: ("stereotypes/" if m["dir"] else "") + OLD_NAMES[m["stem"]], text)
    return re.sub(r"(?<![\w.-])_templates/([a-z0-9-]+)\.md\b",
                  lambda m: f"_system/templates/{DEFAULT_LANGUAGE}/template.{m[1]}.md", text)


def split(text: str) -> tuple[str, str]:
    """Frontmatter text and body; ("", text) when there is no frontmatter."""
    m = FM.match(text)
    return (m.group(1), text[m.end():]) if m else ("", text)


def load_yaml(text: str) -> dict:
    fm, _ = split(text)
    data = yaml.safe_load(fm) if fm else {}
    return data if isinstance(data, dict) else {}


def template_keys(path: Path) -> list[str]:
    fm, _ = split(path.read_text(encoding="utf-8"))
    return KEY.findall(fm)


def slug(title: str) -> str:
    text = unicodedata.normalize("NFKD", title).encode("ascii", "ignore").decode()
    return re.sub(r"[^a-z0-9]+", "-", text.lower()).strip("-")[:60].rstrip("-") or "page"


def used_ids(model: Metamodel, type_name: str) -> dict[str, str]:
    """Every ID of the type in use or once used, with a file that had it."""
    spec = model.types[type_name]
    prefix = str(spec["prefix"])
    folder = model.root / str(spec["folder"])
    names = [p.name for p in folder.glob("*.md")] if folder.is_dir() else []
    # IDs are never reused: Git also knows pages that were deleted or renamed.
    try:
        names += subprocess.run(["git", "-C", str(model.root), "log", "--all", "--name-only",
                                 "--format=", "--", str(spec["folder"])],
                                capture_output=True, text=True, check=True).stdout.split()
    except (OSError, subprocess.CalledProcessError):
        pass
    out: dict[str, str] = {}
    for name in names:
        base = name.rsplit("/", 1)[-1]
        if m := re.match(rf"({re.escape(prefix)}-\d+)(?:-|\.md$)", base):
            out.setdefault(m.group(1), base)
    return out


class Metamodel:
    """The metamodel of one wiki, rooted at `root`."""

    def __init__(self, root: Path, *, product_root: Path | None = None):
        self.root = Path(root)
        self.product_root = Path(product_root) if product_root is not None else self.root
        self.mm = self.product_root / "_system" / "metamodel"
        self.meta = load_yaml((self.mm / "meta-metamodel.md").read_text(encoding="utf-8")) \
            if (self.mm / "meta-metamodel.md").is_file() else {}
        self.universal = [f["name"] for f in self.meta.get("universal-fields", [])]
        self.optional_universal = {f["name"] for f in self.meta.get("universal-fields", [])
                                   if f.get("optional")}
        self.errors: list[str] = []
        self.types = self._load("type")
        self.stereotypes = self._load_stereotypes()
        self.config = self._wiki_yaml()

    # --- loading ---------------------------------------------------------
    def _page(self, path: Path) -> dict | None:
        try:
            data = load_yaml(path.read_text(encoding="utf-8"))
        except yaml.YAMLError as e:
            self.errors.append(f"{self.rel(path)}: YAML error: {e}")
            return None
        data["_path"] = path
        return data

    def _load(self, construct: str) -> dict[str, dict]:
        out: dict[str, dict] = {}
        folder = self.mm / CONSTRUCTS[construct]
        for p in sorted(folder.glob("*.md")) if folder.is_dir() else []:
            data = self._page(p)
            if data is not None and data.get("name"):
                out[str(data["name"])] = data
        return out

    def _load_stereotypes(self) -> dict[tuple[str, str], dict]:
        """Product stereotypes, then a project's own under custom/stereotypes/."""
        out: dict[tuple[str, str], dict] = {}
        for folder, custom in ((self.mm / "stereotypes", False),
                               (self.root / "custom" / "stereotypes", True)):
            for p in sorted(folder.glob("*.md")) if folder.is_dir() else []:
                if p.name == "README.md":
                    continue
                data = self._page(p)
                if data is None:
                    continue
                data["_custom"] = custom
                key = (str(data.get("extends") or ""), str(data.get("name") or ""))
                if key in out:
                    self.errors.append(f"{self.rel(p)}: duplicate stereotype {key[1]} of {key[0]}")
                    continue
                out[key] = data
        return out

    def _wiki_yaml(self) -> dict:
        path = self.root / "_system" / "wiki.yaml"
        try:
            data = yaml.safe_load(path.read_text(encoding="utf-8")) if path.is_file() else {}
        except yaml.YAMLError:
            data = {}
        return data if isinstance(data, dict) else {}

    def rel(self, path: Path) -> str:
        try:
            return str(Path(path).relative_to(self.root))
        except ValueError:
            return str(path)

    # --- questions -------------------------------------------------------
    @property
    def language(self) -> str:
        return str(self.config.get("language") or DEFAULT_LANGUAGE)

    def stereotype_field(self, type_name: str) -> dict | None:
        t = self.types.get(type_name) or {}
        return next((f for f in t.get("fields", []) if f.get("name") == "stereotype"), None)

    def stereotype_values(self, type_name: str) -> list[str]:
        """The type's stereotypes: the `stereotype` field's values, plus a
        project's own on an open type."""
        field = self.stereotype_field(type_name) or {}
        values = [str(v) for v in field.get("values") or []]
        if (self.types.get(type_name) or {}).get("stereotypes-open"):
            values += [n for (t, n), s in self.stereotypes.items()
                       if t == type_name and s.get("_custom") and n not in values]
        return values

    def project_default_stereotype(self, type_name: str) -> str:
        """The project's default from `default_stereotypes` in wiki.yaml."""
        project = self.config.get("default_stereotypes") or {}
        return str(project.get(type_name) or "") if isinstance(project, dict) else ""

    def default_stereotype(self, type_name: str) -> str:
        """An explicit project default from wiki.yaml, else the type's."""
        return self.project_default_stereotype(type_name) or \
            str((self.types.get(type_name) or {}).get("default-stereotype") or "")

    def fields(self, type_name: str, stereotype: str = "") -> list[dict]:
        """The type's fields that apply to this stereotype, then the
        stereotype's own. A field with `stereotypes:` applies only to those."""
        t = self.types.get(type_name) or {}
        out = [f for f in t.get("fields", [])
               if not f.get("stereotypes") or stereotype in f["stereotypes"]]
        s = self.stereotypes.get((type_name, stereotype))
        if s:
            out += [f for f in s.get("fields") or [] if isinstance(f, dict)]
        return out

    def allowed_keys(self, type_name: str, stereotype: str = "") -> set[str]:
        keys = {str(f["name"]) for f in self.fields(type_name, stereotype)}
        if (self.types.get(type_name) or {}).get("universal", True):
            keys |= set(self.universal)
        return keys

    def all_type_keys(self, type_name: str) -> set[str]:
        """Every key a page of this type may carry under any stereotype."""
        keys = self.allowed_keys(type_name)
        t = self.types.get(type_name) or {}
        keys |= {str(f["name"]) for f in t.get("fields", [])}
        for (tn, _), s in self.stereotypes.items():
            if tn == type_name:
                keys |= {str(f["name"]) for f in s.get("fields") or [] if isinstance(f, dict)}
        return keys

    def template_dirs(self, language: str | None = None) -> list[Path]:
        lang = language or self.language
        # English is the fallback for a template the language lacks, as in the dashboard.
        return [base / "templates" / code for code in dict.fromkeys([lang, "en"])
                for base in (self.product_root / "_system", self.root / "custom")]

    def template(self, type_name: str, stereotype: str = "", language: str | None = None) -> Path | None:
        name = f"template.{type_name}.{stereotype}.md" if stereotype else f"template.{type_name}.md"
        for d in self.template_dirs(language):
            if (d / name).is_file():
                return d / name
        return None

    def languages(self) -> list[str]:
        base = self.product_root / "_system" / "templates"
        return sorted(p.name for p in base.iterdir() if p.is_dir()) if base.is_dir() else []
