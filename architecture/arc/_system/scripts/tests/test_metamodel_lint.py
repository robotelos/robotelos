"""The metamodel (DR-035) and its consumers — templates, wiki folders,
anchors — must agree. `_system/scripts/metamodel-lint.py`
diffs them; this test just runs it so the drift shows up with the other
contract tests. No pytest dependency.

Run from the repository root:
    python3 _system/scripts/tests/test_metamodel_lint.py
"""
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
LINT = Path("_system") / "scripts" / "metamodel-lint.py"


def test_metamodel_lint_passes():
    r = subprocess.run([sys.executable, str(REPO / LINT)],
                       capture_output=True, text=True, cwd=REPO)
    assert r.returncode == 0, r.stdout + r.stderr
    print(r.stdout.strip())


def test_broken_input_is_a_finding_not_a_crash():
    # a copy of the files the lint reads, then broken on purpose: a template
    # without frontmatter, no wiki/, no Agile notation, a section declared twice
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        for rel in ("_system/metamodel", "_system/anchors", "_system/templates"):
            shutil.copytree(REPO / rel, root / rel)
        for rel in (LINT, LINT.with_name("fr_hierarchy.py"), LINT.with_name("metamodel.py"), LINT.with_name("roadmap.py")):
            (root / rel).parent.mkdir(parents=True, exist_ok=True)
            shutil.copy(REPO / rel, root / rel)
        (root / "_system" / "templates" / "en" / "template.goal.md").write_text("# no frontmatter\n", encoding="utf-8")
        (root / "_system" / "metamodel" / "stereotypes" / "stereotype.functional-requirement.agile.md").unlink()
        fw = root / "_system" / "metamodel" / "frameworks" / "framework.commons.md"
        fw.write_text(fw.read_text(encoding="utf-8").replace(
            "sections:\n", "sections:\n  - {id: R3, title: Functional Requirements, types: []}\n", 1),
            encoding="utf-8")
        r = subprocess.run([sys.executable, str(root / LINT)], capture_output=True, text=True, cwd=root)
    assert r.returncode == 1, r.stdout + r.stderr
    assert "Traceback" not in r.stderr, r.stderr
    assert "_system/templates/en/template.goal.md: no frontmatter" in r.stdout, r.stdout
    assert "section R3 is declared by both" in r.stdout, r.stdout


def _lint_copy(setup, *args: str) -> subprocess.CompletedProcess:
    """Run the lint, with `args`, on a copy of the schema plus whatever `setup(root)` adds."""
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        for rel in ("_system/metamodel", "_system/anchors", "_system/templates"):
            shutil.copytree(REPO / rel, root / rel)
        for rel in (LINT, LINT.with_name("fr_hierarchy.py"), LINT.with_name("metamodel.py"), LINT.with_name("roadmap.py")):
            (root / rel).parent.mkdir(parents=True, exist_ok=True)
            shutil.copy(REPO / rel, root / rel)
        (root / "wiki" / "functional-requirements").mkdir(parents=True)
        (root / "custom" / "stereotypes").mkdir(parents=True)
        (root / "custom" / "templates" / "en").mkdir(parents=True)
        setup(root)
        return subprocess.run([sys.executable, str(root / LINT), *args], capture_output=True, text=True, cwd=root)


def _fr(root: Path, name: str, extra: str) -> None:
    (root / "wiki" / "functional-requirements" / f"{name}.md").write_text(
        f"---\nid: {name[:6]}\ntype: functional-requirement\ntitle: x\n{extra}---\n", encoding="utf-8")


def _page(root: Path, folder: str, name: str, type_name: str, extra: str = "") -> None:
    """A page of the given type; `name` is `PREFIX-NNN-slug`."""
    (root / folder).mkdir(parents=True, exist_ok=True)
    (root / folder / f"{name}.md").write_text(
        f"---\nid: {'-'.join(name.split('-')[:2])}\ntype: {type_name}\ntitle: x\n{extra}---\n", encoding="utf-8")


def test_fr_pages_need_stereotype_level_and_filled_required_fields():
    def setup(root):
        _fr(root, "FR-001-no-stereotype", "level: story\n")
        _fr(root, "FR-006-old-notation", "notation: agile\nlevel: story\n")
        _fr(root, "FR-002-empty-actor",
            "stereotype: use-case\nlevel: sea\nprimary-actor:\nscope-building-block: \"[[BB-001-x]]\"\n")
        _fr(root, "FR-003-actor-on-agile", "stereotype: agile\nlevel: story\nprimary-actor: \"[[STK-001-x]]\"\n")
        _fr(root, "FR-004-ok", "stereotype: use-case\nlevel: sea\nprimary-actor: \"[[STK-001-x]]\"\n"
                               "scope-building-block: \"[[BB-001-x]]\"\nbuilding-blocks: [\"[[BB-002-y]]\"]\n")
        # `aliases` is an optional universal field: allowed on any page.
        _fr(root, "FR-005-aliases-ok", "stereotype: agile\nlevel: story\naliases: [Old title]\n")
    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    out = r.stdout
    assert "FR-001-no-stereotype.md: stereotype (missing) is not a functional-requirement stereotype" in out, out
    assert "FR-006-old-notation.md: notation is now stereotype (DR-044)" in out, out
    assert "FR-002-empty-actor.md: required field primary-actor is missing or empty" in out, out
    assert "FR-003-actor-on-agile.md: field primary-actor is not declared" in out, out
    assert "FR-004-ok" not in out, out
    assert "FR-005-aliases-ok" not in out, out


def test_custom_stereotype_with_level_scoped_anchors():
    page = """---
type: metamodel
construct: stereotype
name: theme-story
title: Theme and story
extends: functional-requirement
levels: [theme, story]
fields: []
anchors:
  - user-story-format
  - {name: INVEST, levels: [story]}
  - {name: acceptance-criteria, levels: [epic]}
---

# Stereotype: theme and story
"""
    template = """# {{title}}

<!-- levels: theme, story -->
## Story

<!-- levels: feature -->
**Scope.**
"""

    def setup(root):
        (root / "custom" / "stereotypes" / "stereotype.functional-requirement.theme-story.md").write_text(
            page, encoding="utf-8")
        (root / "custom" / "templates" / "en" / "template.functional-requirement.theme-story.md").write_text(
            template, encoding="utf-8")
        _fr(root, "FR-001-story-under-theme", "stereotype: theme-story\nlevel: story\n")
    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    assert "anchor acceptance-criteria names unknown level epic" in r.stdout, r.stdout
    assert "levels marker names unknown level feature" in r.stdout, r.stdout
    assert "FR-001-story-under-theme" not in r.stdout, r.stdout


def test_a_project_stereotype_needs_its_template():
    def setup(root):
        (root / "custom" / "stereotypes" / "stereotype.functional-requirement.shall.md").write_text(
            "---\ntype: metamodel\nconstruct: stereotype\nname: shall\nextends: functional-requirement\n"
            "levels: [requirement]\nfields: []\n---\n", encoding="utf-8")
        (root / "custom" / "stereotypes" / "stereotype.goal.dream.md").write_text(
            "---\ntype: metamodel\nconstruct: stereotype\nname: dream\nextends: goal\nfields: []\n---\n",
            encoding="utf-8")
    r = _lint_copy(setup)
    assert "template custom/templates/en/template.functional-requirement.shall.md missing" in r.stdout, r.stdout
    assert "stereotype.goal.dream.md: goal is not open to project stereotypes" in r.stdout, r.stdout


def test_templates_hold_only_the_page():
    """DR-044 points 22 to 27: keys match the fields, `super` only in a
    stereotype template and before the levels markers, no other comment, no
    placeholder in the frontmatter or nested in another."""
    def setup(root):
        en = root / "_system" / "templates" / "en"
        p = en / "template.goal.vision.md"
        p.write_text(p.read_text(encoding="utf-8").replace("---\n---\n", "---\nslogan:\n---\n", 1)
                     .replace("**Objectives.**", "<!-- fill this in -->\n{a {nested} placeholder}\n**Objectives.**"),
                     encoding="utf-8")
        p = en / "template.constraint.md"
        p.write_text(p.read_text(encoding="utf-8").replace("category: technical", "category: {one of five}")
                     + "\n<!-- super -->\n", encoding="utf-8")
        p = en / "template.functional-requirement.use-case.md"
        p.write_text(p.read_text(encoding="utf-8") + "\n<!-- super -->\n", encoding="utf-8")
        (en / "template.functional-requirement.prose.md").unlink()
    r = _lint_copy(setup)
    out = r.stdout
    assert "stereotype.goal.vision.md: fields differ from _system/templates/en/template.goal.vision.md" in out, out
    assert "template.goal.vision.md: comment other than an assembly marker" in out, out
    assert "template.goal.vision.md: nested placeholder" in out, out
    assert "template.constraint.md: placeholder in frontmatter" in out, out
    assert "template.constraint.md: <!-- super --> belongs only in a stereotype template" in out, out
    assert "template.functional-requirement.use-case.md: <!-- super --> must stand before the first levels marker" in out, out
    assert "template _system/templates/en/template.functional-requirement.prose.md missing" in out, out


def test_stereotype_declarations_agree():
    def setup(root):
        t = root / "_system" / "metamodel" / "types" / "type.domain-term.md"
        t.write_text(t.read_text(encoding="utf-8").replace("stereotypes: [entity, value-object, sum-type], doc: \"a sum",
                                                            "stereotypes: [entity, record], doc: \"a sum"), encoding="utf-8")
        s = root / "_system" / "metamodel" / "stereotypes" / "stereotype.goal.vision.md"
        s.rename(s.with_name("stereotype.goal.visionary.md"))
        (root / "_system" / "wiki.yaml").write_text(
            "default_stereotypes:\n  goal: dream\ndefault_notation: agile\n", encoding="utf-8")
    r = _lint_copy(setup)
    out = r.stdout
    assert "type.domain-term.md: field parent names unknown stereotype record" in out, out
    assert "stereotype.goal.visionary.md: file name must be stereotype.goal.vision.md" in out, out
    assert "default_stereotypes.goal dream is not one of its stereotypes" in out, out
    assert "default_notation is replaced by default_stereotypes" in out, out


def test_links_to_old_metamodel_names_are_flagged():
    def setup(root):
        (root / "wiki" / "goals").mkdir(parents=True)
        (root / "wiki" / "goals" / "GOAL-001-v.md").write_text(
            "---\nid: GOAL-001\ntype: goal\ntitle: v\nstereotype: vision\n---\n\n"
            "Written as [[notation-use-case|Cockburn use cases]], see `[[rel-goal]]` in code.\n", encoding="utf-8")
        (root / "wiki" / "goals" / "GOAL-002-o.md").write_text(
            "---\nid: GOAL-002\ntype: goal\ntitle: o\nstereotype: objective\n---\n\n"
            "See [the rule](https://github.com/x/y/blob/main/_system/metamodel/rules/rule-fr-traces-to-goal.md).\n",
            encoding="utf-8")
    r = _lint_copy(setup)
    out = r.stdout
    assert "GOAL-001-v.md: links notation-use-case, now stereotype.functional-requirement.use-case" in out, out
    assert "rel-goal" not in out, out
    assert "GOAL-002-o.md: links rule-fr-traces-to-goal, now rule.fr-traces-to-goal" in out, out


def test_notations_left_in_an_old_folder_are_flagged():
    def setup(root):
        (root / "_system" / "notations").mkdir()
        (root / "_system" / "notations" / "README.md").write_text("old readme\n", encoding="utf-8")
        (root / "_system" / "notations" / "shall.md").write_text("---\n---\n", encoding="utf-8")
    r = _lint_copy(setup)
    assert r.returncode != 0, r.stdout
    assert "_system/notations/shall.md: notations are stereotypes now (DR-044)" in r.stdout, r.stdout
    assert "README.md" not in r.stdout, r.stdout


def test_domain_terms_enforce_the_structure_contract():
    def setup(root):
        folder = root / "wiki/domain-terms"
        folder.mkdir()
        for name, fields in {
            "DT-003-self": 'stereotype: entity\nrelationships: [{to: "[[DT-003-self]]", kind: generalization}]\n',
            "DT-001-plain": "attributes: [{name: key}]\n",
            "DT-002-model": 'stereotype: value-object\nparent: ["[[DT-001-plain]]"]\n'
                            'attributes: [{name: key, identifier: true}]\n'
                            'relationships: [{to: "[[DT-001-plain]]", kind: generalization, multiplicity: "1"}]\n',
        }.items():
            (folder / f"{name}.md").write_text(
                f"---\nid: {name[:6]}\ntype: domain-term\ntitle: {name}\n{fields}---\n", encoding="utf-8")

    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    for message in ("DT-001-plain.md: field attributes is not declared by domain-term without a stereotype",
                    "only entities can have identifier attributes",
                    "relationship target must resolve to a structured domain term",
                    "parent must resolve to another domain term with stereotype sum-type",
                    "a term cannot generalize itself",
                    "generalization does not carry multiplicity"):
        assert message in r.stdout, r.stdout


def test_delivery_states_per_stereotype_and_strict_timestamps():
    ok = "delivery-checked: 2026-10-28T10:00:00+01:00\n"
    def setup(root):
        _fr(root, "FR-001-partial-story", "stereotype: agile\nlevel: story\ndelivery: partial\n" + ok)
        _fr(root, "FR-002-partial-use-case", "stereotype: use-case\nlevel: sea\nprimary-actor: \"[[STK-001-x]]\"\n"
                                            "scope-building-block: \"[[BB-001-x]]\"\ndelivery: partial\n" + ok)
        _fr(root, "FR-003-date-only", "stereotype: agile\nlevel: story\ndelivery: implemented\n"
                                     "delivery-checked: 2026-10-28\n")
        _fr(root, "FR-004-no-zone", "stereotype: agile\nlevel: story\ndelivery: implemented\n"
                                   "delivery-checked: 2026-10-28T12:00:00\n")
        _fr(root, "FR-005-epic", "stereotype: agile\nlevel: epic\ndelivery: implemented\n" + ok)
    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    out = r.stdout
    assert "FR-001-partial-story.md: delivery partial is not allowed in stereotype agile" in out, out
    assert "FR-002-partial-use-case" not in out, out
    assert "FR-003-date-only.md: delivery-checked must be an ISO 8601 timestamp with time and timezone" in out, out
    assert "FR-004-no-zone.md: delivery-checked must be an ISO 8601 timestamp with time and timezone" in out, out
    assert "FR-005-epic.md: delivery is not allowed at agile level epic" in out, out


def test_use_case_implemented_only_with_its_refining_stories():
    ok = "delivery-checked: 2026-10-28T10:00:00+01:00\n"
    uc = ("stereotype: use-case\nlevel: sea\nprimary-actor: \"[[STK-001-x]]\"\n"
          "scope-building-block: \"[[BB-001-x]]\"\n")
    def setup(root):
        _fr(root, "UC-001-done", uc + "delivery: implemented\n" + ok)
        _fr(root, "FR-001-story-done", "stereotype: agile\nlevel: story\nparent: [\"[[UC-001-done]]\"]\n"
                                      "delivery: implemented\n" + ok)
        _fr(root, "UC-002-claims-done", uc + "delivery: implemented\n" + ok)
        _fr(root, "FR-002-story-unchecked", "stereotype: agile\nlevel: story\nparent: [\"[[UC-002-claims-done]]\"]\n")
        _fr(root, "FR-003-feature-empty", "stereotype: agile\nlevel: feature\nparent: [\"[[UC-002-claims-done]]\"]\n")
        _fr(root, "UC-003-partial", uc + "delivery: partial\n" + ok)
        _fr(root, "FR-004-story-open", "stereotype: agile\nlevel: story\nparent: [\"[[UC-003-partial]]\"]\n")
    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    out = r.stdout
    assert "UC-001-done" not in out, out
    assert "UC-002-claims-done.md: delivery implemented, but refining story FR-002-story-unchecked is without delivery" in out, out
    assert "UC-002-claims-done.md: delivery implemented, but refining FR-003-feature-empty has no stories" in out, out
    assert "UC-003-partial" not in out, out


def test_use_case_delivery_ignores_withdrawn_stories_and_resolves_path_links():
    ok = "delivery-checked: 2026-10-28T10:00:00+01:00\n"
    uc = ("stereotype: use-case\nlevel: sea\nprimary-actor: \"[[STK-001-x]]\"\n"
          "scope-building-block: \"[[BB-001-x]]\"\n")
    def setup(root):
        _fr(root, "UC-001-done", uc + "delivery: implemented\n" + ok)
        _fr(root, "FR-001-story-done", "stereotype: agile\nlevel: story\nparent: [\"[[UC-001-done]]\"]\n"
                                      "delivery: implemented\n" + ok)
        _fr(root, "FR-002-story-withdrawn", "stereotype: agile\nlevel: story\nstatus: deprecated\n"
                                          "parent: [\"[[UC-001-done]]\"]\ndelivery: removed\n" + ok)
        _fr(root, "UC-003-live-removed", uc + "delivery: implemented\n" + ok)
        _fr(root, "FR-004-story-removed-but-valid", "stereotype: agile\nlevel: story\nstatus: accepted\n"
                                                    "parent: [\"[[UC-003-live-removed]]\"]\ndelivery: removed\n" + ok)
        _fr(root, "UC-002-pathy", uc + "delivery: implemented\n" + ok)
        _fr(root, "FR-003-story-unchecked", "stereotype: agile\nlevel: story\n"
                                           "parent: [\"[[wiki/functional-requirements/UC-002-pathy|x]]\"]\n")
    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    assert "UC-001-done" not in r.stdout, r.stdout
    assert "UC-003-live-removed.md: delivery implemented, but refining story FR-004-story-removed-but-valid is removed" in r.stdout, r.stdout
    assert "UC-002-pathy.md: delivery implemented, but refining story FR-003-story-unchecked" in r.stdout, r.stdout



def test_diagram_pages_hold_one_block_in_their_syntax():
    def page(root, name, fields, body):
        (root / "wiki" / "diagrams" / f"{name}.md").write_text(
            f"---\nid: {name[:7]}\ntype: diagram\ntitle: x\n{fields}---\n\n# x\n\n{body}", encoding="utf-8")

    uml = "```plantuml\n@startuml\nstart\nstop\n@enduml\n```\n"
    mmd = "```mermaid\nflowchart LR\n  a --> b\n```\n"

    def setup(root):
        (root / "wiki" / "diagrams").mkdir(parents=True)
        (root / "wiki" / "stakeholders").mkdir(parents=True)
        (root / "wiki" / "stakeholders" / "STK-001-x.md").write_text("---\nid: STK-001\n---\n", encoding="utf-8")
        ok = 'diagram-type: activity\nsyntax: plantuml\nshows: ["[[STK-001-x]]"]\n'
        page(root, "DIA-001-ok", ok, uml)
        page(root, "ACT-001-old-prefix", ok, "Some text.\n\n" + uml + "\n```yaml\nnot: a diagram\n```\n")
        page(root, "DIA-002-two-blocks", ok, uml + mmd)
        page(root, "DIA-003-wrong-language", ok, mmd)
        page(root, "DIA-004-no-block", ok, "Only prose.\n")
        page(root, "DIA-005-bad-values", "diagram-type: picture\nsyntax: svg\n", uml)
        page(root, "DIA-006-missing-target", 'diagram-type: state\nsyntax: plantuml\nshows: ["[[FR-999-gone]]"]\n', uml)
        page(root, "DIA-007-actors", ok + "actors: []\n", uml)
        page(root, "XYZ-001-wrong-prefix", ok, uml)
    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    out = r.stdout
    assert "DIA-001-ok" not in out, out
    assert "ACT-001-old-prefix" not in out, out
    assert "DIA-002-two-blocks.md: needs exactly one diagram block (plantuml or mermaid), found 2" in out, out
    assert "DIA-003-wrong-language.md: the diagram block is mermaid, but syntax says plantuml" in out, out
    assert "DIA-004-no-block.md: needs exactly one diagram block (plantuml or mermaid), found 0" in out, out
    assert "DIA-005-bad-values.md: diagram-type picture is not one of" in out, out
    assert "DIA-005-bad-values.md: syntax svg is not one of plantuml, mermaid" in out, out
    assert "DIA-006-missing-target.md: shows FR-999-gone, which is no page" in out, out
    assert "DIA-007-actors.md: field actors is not declared by diagram" in out, out
    assert "XYZ-001-wrong-prefix.md: ID and filename must use the prefix DIA or ACT" in out, out


def test_shipped_metamodel_pages_cite_no_decisions_or_requirements():
    """A derived project numbers its own DRs and FRs, so a shipped metamodel
    page cites none of meta's (meta#140, decision 4). ADR-0012 is no citation."""
    def setup(root):
        p = root / "_system" / "metamodel" / "types" / "type.issue.md"
        p.write_text(p.read_text(encoding="utf-8") + "\nSee DR-003 and FR-005, not ADR-0012.\n", encoding="utf-8")
    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    assert "type.issue.md" in r.stdout and "cites DR-003" in r.stdout, r.stdout
    assert "cites FR-005" in r.stdout, r.stdout
    assert "ADR-0012" not in r.stdout, r.stdout


def test_keys_from_before_metamodel_0_6_are_findings():
    """meta#140: removed and renamed keys are named with what replaced them."""
    def setup(root):
        t = root / "_system" / "metamodel" / "types" / "type.goal.md"
        t.write_text(t.read_text(encoding="utf-8").replace("\nprefix: GOAL\n", "\nprefix: GOAL\nblock: R1\nnaming: x\n"), encoding="utf-8")
        p = root / "_system" / "metamodel" / "projections" / "projection.goal-tree.md"
        p.write_text(p.read_text(encoding="utf-8").replace("\noutput: tree\n", "\noutput: tree\nstored: false\n"), encoding="utf-8")
        r = root / "_system" / "metamodel" / "rules" / "rule.fr-traces-to-goal.md"
        r.write_text(r.read_text(encoding="utf-8").replace("applies-to:", "applies_to:"), encoding="utf-8")
    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    assert "type.goal.md: block is gone" in r.stdout, r.stdout
    assert "type.goal.md: naming is gone" in r.stdout, r.stdout
    assert "projection.goal-tree.md: stored is gone" in r.stdout, r.stdout
    assert "rule.fr-traces-to-goal.md: applies_to is now applies-to" in r.stdout, r.stdout


def test_a_projection_names_its_shape_not_a_format():
    """meta#97: `output` says what a projection shows, never how a tool draws it."""
    def setup(root):
        p = root / "_system" / "metamodel" / "projections" / "projection.goal-tree.md"
        p.write_text(p.read_text(encoding="utf-8").replace("\noutput: tree\n", "\noutput: mermaid\n"), encoding="utf-8")
    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    assert "projection.goal-tree.md: output mermaid is no shape" in r.stdout, r.stdout


def test_quality_requirements_name_q42_dimensions():
    """meta#35: Q42 dimensions, one or more, replace the ISO 25010 attribute."""
    def setup(root):
        qr = root / "wiki" / "quality-requirements"
        qr.mkdir(parents=True)
        head = "---\nid: {id}\ntype: quality-requirement\ntitle: x\n{extra}---\n"
        (qr / "QR-001-ok.md").write_text(head.format(id="QR-001", extra="dimensions: [usable, secure]\n"), encoding="utf-8")
        (qr / "QR-002-iso.md").write_text(head.format(id="QR-002", extra="attribute: usability\n"), encoding="utf-8")
        (qr / "QR-003-unknown.md").write_text(head.format(id="QR-003", extra="dimensions: [fast]\n"), encoding="utf-8")
    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    out = r.stdout
    assert "QR-002-iso.md: attribute is replaced by dimensions (Q42)" in out, out
    assert "QR-002-iso.md: dimensions must name one or more Q42 dimensions" in out, out
    assert "QR-003-unknown.md: dimension fast is not one of reliable" in out, out
    assert "QR-001-ok" not in out, out


def test_resource_pages_accept_budget_deadline_team_and_unquantified_funding():
    def setup(root):
        _page(root, "wiki/stakeholders", "STK-001-owner", "stakeholder")
        _page(root, "wiki/resources", "RES-001-budget", "resource",
              "kind: budget\namount: 120000\nunit: EUR\n"
              "available: {from: 2027-01-01, until: 2027-06-30}\nmembers: []\n")
        _page(root, "wiki/resources", "RES-002-deadline", "resource",
              "kind: time\navailable: {until: 2027-06-30}\n")
        _page(root, "wiki/resources", "RES-003-team", "resource",
              'kind: team\namount: 2.5\nunit: FTE\navailable: {from: 2027-03-01}\n'
              'members: ["[[STK-001-owner]]"]\n')
        _page(root, "wiki/resources", "RES-004-funding", "resource",
              "kind: budget\namount:\nunit:\navailable: {}\nmembers: []\n")

    result = _lint_copy(setup)
    assert "wiki/resources/" not in result.stdout, result.stdout
    assert "Traceback" not in result.stderr, result.stderr


def test_resource_pages_reject_invalid_fields_and_member_links():
    def setup(root):
        _page(root, "wiki/resources", "RES-001-missing-kind", "resource")
        _page(root, "wiki/resources", "RES-002-bad-kind", "resource", "kind: staff\n")
        _page(root, "wiki/resources", "RES-003-amount-only", "resource", "kind: budget\namount: 0\n")
        _page(root, "wiki/resources", "RES-004-unit-only", "resource", "kind: budget\nunit: EUR\n")
        _page(root, "wiki/resources", "RES-005-not-number", "resource", 'kind: budget\namount: "120,000"\nunit: EUR\n')
        _page(root, "wiki/resources", "RES-006-bad-date-keys", "resource", "kind: time\navailable: {end: 2027-06-30}\n")
        _page(root, "wiki/resources", "RES-007-bad-date-value", "resource", "kind: time\navailable: {until: June}\n")
        _page(root, "wiki/stakeholders", "STK-001-owner", "stakeholder")
        _page(root, "wiki/resources", "RES-008-non-team", "resource",
              'kind: budget\nmembers: ["[[STK-001-owner]]"]\n')
        _page(root, "wiki/resources", "RES-009-wrong-member", "resource",
              'kind: team\nmembers: ["[[RES-008-non-team]]", "[[STK-002-missing]]", Alice]\n')

    result = _lint_copy(setup)
    assert "Traceback" not in result.stderr, result.stderr
    for name, finding in (
        ("RES-001-missing-kind", "kind is required"),
        ("RES-002-bad-kind", "kind is required"),
        ("RES-003-amount-only", "amount and unit must be recorded together"),
        ("RES-004-unit-only", "amount and unit must be recorded together"),
        ("RES-005-not-number", "amount must be a finite number"),
        ("RES-006-bad-date-keys", "available must be a map with only from and until keys"),
        ("RES-007-bad-date-value", "available.until must be a date in YYYY-MM-DD format"),
        ("RES-008-non-team", "only a team can have members"),
        ("RES-009-wrong-member", "members links RES-008-non-team (resource); relation members allows stakeholder"),
        ("RES-009-wrong-member", "member STK-002-missing does not name an existing wiki page"),
        ("RES-009-wrong-member", "member Alice is not a wikilink"),
    ):
        assert f"{name}.md: {finding}" in result.stdout, result.stdout


def _roadmap_fixtures(root):
    for folder in (REPO / "wiki").iterdir():
        if folder.is_dir():
            (root / "wiki" / folder.name).mkdir(exist_ok=True)
    (root / "raw/sources").mkdir(parents=True)
    (root / "_system/wiki.yaml").write_text("language: en\n", encoding="utf-8")
    _page(root, "wiki/stakeholders", "STK-001-owner", "stakeholder")
    _page(root, "wiki/building-blocks", "BB-001-system", "building-block")
    _page(root, "wiki/resources", "RES-001-team", "resource", "kind: team\n")
    _page(root, "wiki/resources", "RES-002-budget", "resource", "kind: budget\n")
    _fr(root, "FR-001-use-case", 'stereotype: use-case\nlevel: sea\nprimary-actor: "[[STK-001-owner]]"\n'
        'scope-building-block: "[[BB-001-system]]"\n')
    use_case = root / "wiki/functional-requirements/FR-001-use-case.md"
    use_case.write_text(use_case.read_text(encoding="utf-8") +
                        "\n## Main flow\n\n1. The user orders a product.\n\n"
                        "## Extensions\n\n- *1a.* Ordering fails.\n  - *1a1.* A nested branch.\n", encoding="utf-8")
    (root / "custom/stereotypes/stereotype.functional-requirement.scenario.md").write_text(
        "---\ntype: metamodel\nconstruct: stereotype\nname: scenario\nextends: functional-requirement\n"
        "levels: [requirement]\nimplementable-levels: [requirement]\nfields: []\n---\n", encoding="utf-8")
    (root / "custom/templates/en/template.functional-requirement.scenario.md").write_text(
        "# {{title}}\n\n<!-- levels: requirement -->\n\nA project requirement.\n", encoding="utf-8")
    _fr(root, "FR-002-scenario", "stereotype: scenario\nlevel: requirement\n")
    _fr(root, "FR-003-epic", "stereotype: agile\nlevel: epic\n")
    _fr(root, "FR-004-prose", "stereotype: prose\nlevel: requirement\n")
    _fr(root, "FR-005-ears", "stereotype: ears\nlevel: requirement\n")
    _fr(root, "FR-006-story", "stereotype: agile\nlevel: story\n")


def test_roadmap_accepts_disjoint_slices_and_whole_custom_requirements():
    def setup(root):
        _roadmap_fixtures(root)
        _page(root, "wiki/roadmap", "RDM-001-main", "roadmap-entry",
              'kind: release\nrelease-key: v1.0\ntarget-date: 2027-06\nresponsible: "[[RES-001-team]]"\n'
              'targets: [{to: "[[FR-001-use-case]]", slice: main}]\nuses: ["[[RES-002-budget]]"]\n')
        _page(root, "wiki/roadmap", "RDM-002-extension", "roadmap-entry",
              'kind: release\nrelease-key: v1.1\ntarget-date: 2027-Q3\n'
              'targets: [{to: "[[FR-001-use-case]]", slice: 1a}, {to: "[[FR-002-scenario]]"}, '
              '{to: "[[FR-004-prose]]"}, {to: "[[FR-005-ears]]"}, {to: "[[FR-006-story]]"}]\n')
        _page(root, "wiki/roadmap", "RDM-003-deliverable", "roadmap-entry",
              'kind: deliverable\nresponsible: "[[STK-001-owner]]"\ntargets: [{to: "[[BB-001-system]]"}]\n')
        _page(root, "wiki/roadmap", "RDM-004-plan", "roadmap-entry",
              'kind: deliverable\ntargets: [{to: "[[FR-003-epic]]"}, {to: "[[FR-002-scenario]]"}]\n')

    result = _lint_copy(setup)
    assert result.returncode == 0, result.stdout + result.stderr


def test_roadmap_reports_overlap_and_invalid_release_targets():
    def setup(root):
        _roadmap_fixtures(root)
        for number, scope in enumerate((", slice: main", "", ", slice: 1a1", ", slice: 3c"), start=1):
            _page(root, "wiki/roadmap", f"RDM-00{number}-release", "roadmap-entry",
                  f'kind: release\nrelease-key: v{number}\ntargets: [{{to: "[[FR-001-use-case]]"{scope}}}]\n')
        _page(root, "wiki/roadmap", "RDM-005-bad", "roadmap-entry",
              'kind: release\nrelease-key: v2\ntarget-date: "2027-02-29"\nresponsible: "[[RES-002-budget]]"\n'
              'targets: [{to: "[[FR-003-epic]]"}, {to: "[[FR-002-scenario]]", slice: main}, '
              '{to: "[[BB-001-system]]"}]\nuses: ["[[BB-001-system]]"]\n')
        _page(root, "wiki/roadmap", "RDM-006-invalid-yaml-date", "roadmap-entry",
              'kind: deliverable\ntarget-date: 2027-02-29\ntargets: [{to: "[[FR-003-epic]]"}]\n')
        _page(root, "wiki/roadmap", "RDM-007-repeated-slice", "roadmap-entry",
              'kind: release\nrelease-key: v7\ntargets: [{to: "[[FR-001-use-case]]", slice: main}]\n')
        _page(root, "wiki/roadmap", "RDM-008-repeated-whole", "roadmap-entry",
              'kind: release\nrelease-key: v8\ntargets: [{to: "[[FR-001-use-case]]"}]\n')

    result = _lint_copy(setup)
    assert result.returncode == 1, result.stdout + result.stderr
    assert "Traceback" not in result.stderr, result.stderr
    for finding in (
        "FR-001-use-case: overlapping scope (main, whole) in releases v1 and v2",
        "FR-001-use-case: overlapping scope (main, main) in releases v1 and v7",
        "FR-001-use-case: overlapping scope (whole, whole) in releases v2 and v8",
        "slice 1a1 does not exist",
        "slice 3c does not exist",
        "duplicate release-key v2",
        "target-date must name a valid date or period",
        # datetime's exact wording differs between supported Python runtimes.
        # The stable contract is that the page is rejected with a date finding.
        "RDM-006-invalid-yaml-date.md:",
        "responsible must link an existing stakeholder or team resource",
        "uses must list links to existing resources",
        "requirement level is not directly implementable",
        "stereotype does not define a supported slice format",
        "targets must refer to requirements or to building blocks, using one type per entry",
    ):
        assert finding in result.stdout, result.stdout


def test_two_pages_never_share_an_id():
    """ISS-017: parallel branches can take the same number under different
    slugs. Git stays silent, the lint does not."""
    def setup(root):
        _fr(root, "FR-001-checkout", "stereotype: agile\nlevel: story\n")
        _fr(root, "FR-001-living-spec", "stereotype: agile\nlevel: story\n")
        _fr(root, "FR-002-ok", "stereotype: agile\nlevel: story\n")
    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    assert ("FR-001-living-spec.md: duplicate ID FR-001, also "
            "wiki/functional-requirements/FR-001-checkout.md") in r.stdout, r.stdout
    assert "FR-002-ok" not in r.stdout, r.stdout



def test_translations_map_language_codes_to_text():
    """meta#143: the title in other languages, keyed by ISO 639-1 code."""
    def setup(root):
        dt = root / "wiki" / "domain-terms"
        dt.mkdir(parents=True)
        head = "---\nid: {id}\ntype: domain-term\ntitle: x\n{extra}---\n"
        cases = {"DT-001-ok": "translations: {de: Schulungsanbieter, fr: Organisme}\n",
                 "DT-002-list": "translations: [Schulungsanbieter]\n",
                 "DT-003-code": "translations: {german: Schulungsanbieter}\n",
                 "DT-004-empty": "translations: {de: ''}\n",
                 "DT-005-none": "translations: {}\n",
                 "DT-006-made-up": "translations: {zz: Schulungsanbieter}\n",
                 "DT-007-norwegian": "translations: {no: Kursleverandør, nb: Kursleverandør}\n",
                 "DT-008-quoted": "translations: {'no': Kursleverandør}\n"}
        for i, (stem, extra) in enumerate(cases.items(), 1):
            (dt / f"{stem}.md").write_text(head.format(id=f"DT-00{i}", extra=extra), encoding="utf-8")
        _fr(root, "FR-001-ok", "stereotype: agile\nlevel: story\ntranslations: {de: Kasse}\n")
    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    out = r.stdout
    assert "DT-002-list.md: translations must map language codes to text" in out, out
    assert "DT-003-code.md: translations key german is not a two-letter language code" in out, out
    assert "DT-004-empty.md: translations.de must be non-empty text" in out, out
    assert "DT-006-made-up.md: translations key zz is not a two-letter language code" in out, out
    assert "DT-007-norwegian.md: translations key is false: quote Norwegian as 'no'" in out, out
    for ok in ("DT-001-ok", "DT-005-none", "DT-008-quoted", "FR-001-ok"):
        assert ok not in out, out


def test_metamodel_translations_are_checked_too():
    """meta#65: a type page's and a framework section's translations keys are ISO 639-1 codes."""
    def setup(root):
        t = root / "_system" / "metamodel" / "types" / "type.goal.md"
        t.write_text(t.read_text(encoding="utf-8").replace("translations: {de: Ziel}", "translations: {zz: Ziel}"),
                     encoding="utf-8")
        f = root / "_system" / "metamodel" / "frameworks" / "framework.req42.md"
        f.write_text(f.read_text(encoding="utf-8").replace('translations: {de: "Visionen und Ziele"}',
                                                          'translations: {no: "Visjoner og mål"}'), encoding="utf-8")
    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    assert "type.goal.md: translations key zz is not a two-letter language code" in r.stdout, r.stdout
    assert "framework.req42.md section R1: translations key is false" in r.stdout, r.stdout


def test_wiki_yaml_names_the_project_language():
    """meta#65: the project language is set, as an ISO 639-1 code."""
    for line, finding in (("", "_system/wiki.yaml: names no project language"),
                          ("language: zz\n", "_system/wiki.yaml: language zz is not a two-letter language code"),
                          ("language: no\n", "_system/wiki.yaml: language is false: quote Norwegian as 'no'"),
                          ("language: de\n", None), ("language: 'no'\n", None)):
        r = _lint_copy(lambda root: (root / "_system" / "wiki.yaml").write_text(
            f'system_name: "x"\n{line}', encoding="utf-8"))
        assert "Traceback" not in r.stderr, r.stderr
        if finding:
            assert finding in r.stdout, (line, r.stdout)
        else:
            assert "wiki.yaml" not in r.stdout, (line, r.stdout)


def test_code_in_a_template_is_no_placeholder():
    def setup(root):
        t = root / "_system" / "templates" / "en" / "template.constraint.md"
        t.write_text(t.read_text(encoding="utf-8")
                     + '\n```json\n{"a": {"b": 1}}\n```\n\nInline `{"x": {"y": 2}}` too, ``{"z": {"w": `3`}}``, and `{"a":\n{"b": 4}}` over two lines.\n',
                     encoding="utf-8")
    r = _lint_copy(setup)
    assert "nested placeholder" not in r.stdout, r.stdout


_STORY = "stereotype: agile\nlevel: story\n"


def test_a_link_points_at_a_type_its_relation_allows():
    # meta#154: a relation's pairings are a rule for every page. `goal`
    # connects a functional requirement to a goal, so a stakeholder is a finding.
    def setup(root):
        _page(root, "wiki/goals", "GOAL-001-x", "goal", "stereotype: vision\n")
        _page(root, "wiki/stakeholders", "STK-001-x", "stakeholder")
        _fr(root, "FR-001-goal-ok", _STORY + 'goal: ["[[GOAL-001-x]]", "[[wiki/goals/GOAL-001-x|the goal]]"]\n')
        _fr(root, "FR-002-goal-wrong", _STORY + 'goal: ["[[GOAL-001-x]]", "[[STK-001-x]]"]\n')
        _fr(root, "FR-003-path-and-label", _STORY + 'goal: ["[[wiki/stakeholders/STK-001-x|someone]]"]\n')
    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    out = r.stdout
    assert ("wiki/functional-requirements/FR-002-goal-wrong.md: goal links STK-001-x (stakeholder); "
            "relation goal allows goal") in out, out
    assert "FR-003-path-and-label.md: goal links STK-001-x (stakeholder)" in out, out
    assert "FR-001-goal-ok" not in out, out
    assert "links GOAL-001-x" not in out, out


def test_any_in_a_pairing_allows_every_type():
    # `related` connects any type to any type, `sources` any type to a source,
    # `ingested-pages` a source to any type.
    def setup(root):
        _page(root, "wiki/stakeholders", "STK-001-x", "stakeholder")
        _page(root, "raw/sources", "SRC-001-x", "source", 'ingested-pages: ["[[STK-001-x]]"]\n')
        _fr(root, "FR-001-ok", _STORY + 'sources: ["[[SRC-001-x]]"]\nrelated: ["[[STK-001-x]]", "[[SRC-001-x]]"]\n')
        _fr(root, "FR-002-source-wrong", _STORY + 'sources: ["[[STK-001-x]]"]\n')
    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    out = r.stdout
    assert "FR-002-source-wrong.md: sources links STK-001-x (stakeholder); relation sources allows source" in out, out
    assert "FR-001-ok" not in out, out
    assert "SRC-001-x.md" not in out, out


def test_a_broken_link_and_a_plain_value_are_no_target_findings():
    # A link to no page is Inspect's finding (broken links). `raised-by: agent`
    # is no link at all.
    def setup(root):
        _page(root, "wiki/goals", "GOAL-001-x", "goal", "stereotype: vision\n")
        _page(root, "wiki/issues", "ISS-001-x", "issue", 'raised-by: agent\nowner: "[[GOAL-001-x]]"\n')
        _fr(root, "FR-001-broken-link", _STORY + 'goal: ["[[GOAL-999-gone]]"]\n')
    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    out = r.stdout
    assert "ISS-001-x.md: owner links GOAL-001-x (goal); relation owner allows stakeholder" in out, out
    assert "raised-by links" not in out, out
    assert "FR-001-broken-link" not in out, out


def test_a_structured_list_is_checked_at_from_and_to():
    def setup(root):
        _page(root, "wiki/goals", "GOAL-001-x", "goal", "stereotype: vision\n")
        _page(root, "wiki/stakeholders", "STK-001-x", "stakeholder")
        _page(root, "wiki/building-blocks", "BB-001-x", "building-block")
        _page(root, "wiki/runtime-scenarios", "RS-001-steps", "runtime-scenario",
              'steps:\n'
              '  - {from: "[[STK-001-x]]", to: "[[BB-001-x]]", message: "[[GOAL-001-x]]"}\n'
              '  - {from: "[[BB-001-x]]", to: "[[GOAL-001-x]]", message: answers}\n')
        _page(root, "wiki/deployment-nodes", "DN-001-connects", "deployment-node",
              'connects:\n  - {to: "[[BB-001-x]]", protocol: https}\n')
    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    out = r.stdout
    assert ("RS-001-steps.md: steps links GOAL-001-x (goal); relation steps allows "
            "building-block, external-interface, deployment-node, stakeholder") in out, out
    # the stakeholder and the block are allowed, and a link in `message` is prose
    assert out.count("RS-001-steps.md: steps links") == 1, out
    assert ("DN-001-connects.md: connects links BB-001-x (building-block); relation connects allows "
            "deployment-node, external-interface") in out, out


def test_a_stereotypes_link_field_is_checked():
    def setup(root):
        _page(root, "wiki/goals", "GOAL-001-x", "goal", "stereotype: vision\n")
        _page(root, "wiki/building-blocks", "BB-001-x", "building-block")
        _fr(root, "FR-001-actor-wrong", 'stereotype: use-case\nlevel: sea\n'
                                        'primary-actor: "[[GOAL-001-x]]"\nscope-building-block: "[[BB-001-x]]"\n')
    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    out = r.stdout
    assert ("FR-001-actor-wrong.md: primary-actor links GOAL-001-x (goal); "
            "relation primary-actor allows stakeholder") in out, out
    assert "scope-building-block links" not in out, out


def test_domain_term_links_stay_with_the_stricter_domain_term_check():
    # One defect, one finding: the domain-term check already demands a sum
    # type in `parent` and a structured domain term in `relationships`.
    def setup(root):
        _page(root, "wiki/stakeholders", "STK-001-x", "stakeholder")
        _page(root, "wiki/domain-terms", "DT-001-x", "domain-term",
              'stereotype: entity\nparent: ["[[STK-001-x]]"]\n'
              'relationships: [{to: "[[STK-001-x]]", kind: association}]\n')
    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    out = r.stdout
    assert "DT-001-x.md: parent must resolve to another domain term with stereotype sum-type" in out, out
    assert "DT-001-x.md: relationship target must resolve to a structured domain term" in out, out
    assert "DT-001-x.md: parent links" not in out, out
    assert "DT-001-x.md: relationships links" not in out, out


def test_a_relation_without_an_edge_from_the_type_is_one_finding():
    # The metamodel finding says it once. The links on the pages do not repeat it.
    def setup(root):
        rel = root / "_system" / "metamodel" / "relations" / "relation.goal.md"
        rel.write_text(rel.read_text(encoding="utf-8").replace(
            "from: functional-requirement", "from: quality-requirement"), encoding="utf-8")
        _page(root, "wiki/stakeholders", "STK-001-x", "stakeholder")
        _fr(root, "FR-001-x", _STORY + 'goal: ["[[STK-001-x]]"]\n')
    r = _lint_copy(setup)
    assert "Traceback" not in r.stderr, r.stderr
    out = r.stdout
    assert "relation goal has no edge from functional-requirement" in out, out
    assert "goal links" not in out, out


def test_no_targets_skips_the_target_check():
    # for a project that syncs first and repairs its links in a second step
    def setup(root):
        _page(root, "wiki/stakeholders", "STK-001-x", "stakeholder")
        _fr(root, "FR-001-goal-wrong", _STORY + 'goal: ["[[STK-001-x]]"]\n')
    assert "FR-001-goal-wrong.md: goal links STK-001-x" in _lint_copy(setup).stdout
    r = _lint_copy(setup, "--no-targets")
    assert "Traceback" not in r.stderr, r.stderr
    assert "goal links" not in r.stdout, r.stdout
    assert "metamodel-lint:" in r.stdout, r.stdout


if __name__ == "__main__":
    test_metamodel_lint_passes()
    test_broken_input_is_a_finding_not_a_crash()
    test_fr_pages_need_stereotype_level_and_filled_required_fields()
    test_custom_stereotype_with_level_scoped_anchors()
    test_a_project_stereotype_needs_its_template()
    test_templates_hold_only_the_page()
    test_stereotype_declarations_agree()
    test_links_to_old_metamodel_names_are_flagged()
    test_notations_left_in_an_old_folder_are_flagged()
    test_domain_terms_enforce_the_structure_contract()
    test_delivery_states_per_stereotype_and_strict_timestamps()
    test_use_case_implemented_only_with_its_refining_stories()
    test_use_case_delivery_ignores_withdrawn_stories_and_resolves_path_links()
    test_diagram_pages_hold_one_block_in_their_syntax()
    test_shipped_metamodel_pages_cite_no_decisions_or_requirements()
    test_keys_from_before_metamodel_0_6_are_findings()
    test_quality_requirements_name_q42_dimensions()
    test_resource_pages_accept_budget_deadline_team_and_unquantified_funding()
    test_resource_pages_reject_invalid_fields_and_member_links()
    test_roadmap_accepts_disjoint_slices_and_whole_custom_requirements()
    test_roadmap_reports_overlap_and_invalid_release_targets()
    test_two_pages_never_share_an_id()
    test_translations_map_language_codes_to_text()
    test_wiki_yaml_names_the_project_language()
    test_metamodel_translations_are_checked_too()
    test_code_in_a_template_is_no_placeholder()
    test_a_link_points_at_a_type_its_relation_allows()
    test_any_in_a_pairing_allows_every_type()
    test_a_broken_link_and_a_plain_value_are_no_target_findings()
    test_a_structured_list_is_checked_at_from_and_to()
    test_a_stereotypes_link_field_is_checked()
    test_domain_term_links_stay_with_the_stricter_domain_term_check()
    test_a_relation_without_an_edge_from_the_type_is_one_finding()
    test_no_targets_skips_the_target_check()
    print("ALL PASSED")
