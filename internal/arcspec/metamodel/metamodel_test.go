// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package metamodel

import (
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"
)

const sourceRoot = "../../../architecture/arc"

// wiki is a copy of the shipped metamodel, templates and anchors with an empty
// wiki, so a test changes one thing and sees only the findings it causes.
func wiki(t *testing.T) fstest.MapFS {
	t.Helper()
	files := fstest.MapFS{"raw/sources": {Mode: fs.ModeDir}}
	source := os.DirFS(sourceRoot)
	for _, root := range []string{metamodelRoot, templateRoot, anchorRoot} {
		require.NoError(t, fs.WalkDir(source, root, func(filePath string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			data, err := fs.ReadFile(source, filePath)
			require.NoError(t, err)
			files[filePath] = &fstest.MapFile{Data: data}
			return nil
		}))
	}
	folders, err := fs.ReadDir(source, "wiki")
	require.NoError(t, err)
	for _, folder := range folders {
		files["wiki/"+folder.Name()] = &fstest.MapFile{Mode: fs.ModeDir}
	}
	files[wikiConfiguration] = &fstest.MapFile{Data: []byte("language: en\n")}
	return files
}

func write(files fstest.MapFS, filePath, content string) {
	files[filePath] = &fstest.MapFile{Data: []byte(content)}
}

func replace(t *testing.T, files fstest.MapFS, filePath, old, updated string) {
	t.Helper()
	require.Contains(t, files, filePath)
	require.Contains(t, string(files[filePath].Data), old, filePath)
	write(files, filePath, strings.Replace(string(files[filePath].Data), old, updated, 1))
}

// page adds a wiki page. Its folder and type follow from the file name.
func page(files fstest.MapFS, name, fields, body string) string {
	prefix, _, _ := strings.Cut(name, "-")
	kind := map[string][2]string{
		"FR": {"functional-requirement", "functional-requirements"}, "GOAL": {"goal", "goals"}, "STK": {"stakeholder", "stakeholders"},
		"BB": {"building-block", "building-blocks"}, "DT": {"domain-term", "domain-terms"}, "DIA": {"diagram", "diagrams"},
		"ACT": {"diagram", "diagrams"}, "QR": {"quality-requirement", "quality-requirements"}, "RES": {"resource", "resources"}, "RDM": {"roadmap-entry", "roadmap"},
	}[prefix]
	filePath := path.Join("wiki", kind[1], name+".md")
	id := strings.Join(strings.SplitN(name, "-", 3)[:2], "-")
	write(files, filePath, "---\nid: "+id+"\ntype: "+kind[0]+"\ntitle: x\nstatus: draft\n"+fields+"---\n"+body)
	return filePath
}

func check(t *testing.T, files fs.FS) []Finding {
	t.Helper()
	model, err := Load(files)
	require.NoError(t, err)
	findings, err := model.Check()
	require.NoError(t, err)
	return findings
}

// requireFindings expects exactly one finding for each entry, given as
// "path: start of the message", and no others.
func requireFindings(t *testing.T, files fs.FS, want ...string) {
	t.Helper()
	findings := check(t, files)
	for _, expected := range want {
		index := slices.IndexFunc(findings, func(finding Finding) bool { return strings.HasPrefix(finding.String(), expected) })
		require.GreaterOrEqual(t, index, 0, "no finding %q in %v", expected, findings)
		findings = slices.Delete(findings, index, index+1)
	}
	require.Empty(t, findings)
}

func TestShippedArchitectureHasNoFindings(t *testing.T) {
	t.Parallel()
	requireFindings(t, os.DirFS(sourceRoot))
	requireFindings(t, wiki(t))
}

func TestBrokenMetamodelPagesAreFindings(t *testing.T) {
	t.Parallel()
	files := wiki(t)
	write(files, "_system/templates/en/template.goal.md", "# no frontmatter\n")
	replace(t, files, "_system/metamodel/frameworks/framework.commons.md", "sections:\n", "sections:\n  - {id: R3, title: Models, types: []}\n")
	replace(t, files, "_system/metamodel/types/type.issue.md", "prefix: ISS\n", "prefix: ISS\nblock: R1\n")
	replace(t, files, "_system/metamodel/projections/projection.goal-tree.md", "output: tree\n", "output: mermaid\n")
	replace(t, files, "_system/metamodel/relations/relation.goal.md", "from: functional-requirement", "from: quality-requirement")
	replace(t, files, "_system/metamodel/types/type.resource.md", "\n# ", "\nSee DR-003, not ADR-0012.\n\n# ")
	replace(t, files, "_system/metamodel/types/type.context.md", "translations: {de:", "translations: {zz:")
	write(files, "wiki/leftovers/x.txt", "")
	requireFindings(t, files,
		"_system/templates/en/template.goal.md: no frontmatter",
		"_system/metamodel/frameworks/framework.req42.md: section R3 is declared by both commons and req42",
		"_system/metamodel/types/type.issue.md: frontmatter line 7: field block not found",
		"_system/metamodel/projections/projection.goal-tree.md: output mermaid is no shape",
		"_system/metamodel/types/type.functional-requirement.md: relation goal has no edge from functional-requirement",
		"_system/metamodel/relations/relation.goal.md: type quality-requirement declares no field goal",
		"_system/metamodel/types/type.resource.md: line ",
		"_system/metamodel/types/type.context.md: translations key zz is not a two-letter language code",
		"wiki/leftovers: belongs to no framework section",
	)
}

func TestStereotypeDeclarationsMustAgree(t *testing.T) {
	t.Parallel()
	files := wiki(t)
	replace(t, files, "_system/metamodel/types/type.domain-term.md", "stereotypes: [entity, value-object, sum-type], doc: \"a sum", "stereotypes: [entity, record], doc: \"a sum")
	files["_system/metamodel/stereotypes/stereotype.goal.visionary.md"] = files["_system/metamodel/stereotypes/stereotype.goal.vision.md"]
	delete(files, "_system/metamodel/stereotypes/stereotype.goal.vision.md")
	write(files, wikiConfiguration, "language: zz\ndefault_stereotypes: {goal: dream, nothing: x}\n")
	requireFindings(t, files,
		"_system/metamodel/types/type.domain-term.md: field parent names unknown stereotype record",
		"_system/metamodel/stereotypes/stereotype.goal.visionary.md: file name must be stereotype.goal.vision.md",
		"_system/wiki.yaml: language zz is not a two-letter language code",
		"_system/wiki.yaml: default_stereotypes.goal dream is not one of its stereotypes",
		"_system/wiki.yaml: default_stereotypes names unknown type nothing",
	)
}

func TestProjectStereotypesNeedAnOpenTypeAndATemplate(t *testing.T) {
	t.Parallel()
	files := wiki(t)
	custom := func(name, extends, extra string) string {
		filePath := "custom/stereotypes/stereotype." + extends + "." + name + ".md"
		write(files, filePath, "---\ntype: metamodel\nconstruct: stereotype\nname: "+name+"\nextends: "+extends+"\nfields: []\n"+extra+"---\n")
		return filePath
	}
	theme := custom("theme-story", "functional-requirement", "levels: [theme, story]\nanchors:\n  - user-story-format\n  - {name: acceptance-criteria, levels: [epic]}\n")
	write(files, "custom/templates/en/template.functional-requirement.theme-story.md", "# {{title}}\n\n<!-- levels: theme, story -->\n## Story\n\n<!-- levels: feature -->\n**Scope.**\n")
	page(files, "FR-001-under-theme", "stereotype: theme-story\nlevel: story\n", "")
	custom("shall", "functional-requirement", "levels: [requirement]\n")
	dream := custom("dream", "goal", "")
	requireFindings(t, files,
		theme+": anchor acceptance-criteria names unknown level epic",
		"custom/templates/en/template.functional-requirement.theme-story.md: levels marker names unknown level feature",
		"custom/templates/en/template.functional-requirement.shall.md: template is missing",
		dream+": goal is not open to project stereotypes",
	)
}

func TestTemplatesHoldOnlyThePage(t *testing.T) {
	t.Parallel()
	files := wiki(t)
	templates := "_system/templates/en/template."
	replace(t, files, templates+"goal.vision.md", "---\n---\n", "---\nslogan:\n---\n")
	replace(t, files, templates+"goal.vision.md", "**Objectives.**", "<!-- fill this in -->\n{a {nested} placeholder}\n**Objectives.**")
	replace(t, files, templates+"constraint.md", "category: technical", "category: {one of five}")
	files[templates+"constraint.md"].Data = append(files[templates+"constraint.md"].Data, "\n<!-- super -->\n"...)
	files[templates+"functional-requirement.use-case.md"].Data = append(files[templates+"functional-requirement.use-case.md"].Data, "\n<!-- super -->\n"...)
	delete(files, templates+"functional-requirement.prose.md")
	files[templates+"issue.md"].Data = append(files[templates+"issue.md"].Data, "\n```json\n{\"a\": {\"b\": 1}}\n```\n\nInline `{\"x\": {\"y\": 2}}` and `{\"a\":\n{\"b\": 4}}` over two lines.\n"...)
	write(files, templates+"unused.md", "---\n---\n")
	requireFindings(t, files,
		templates+"goal.vision.md: field slogan is not declared by",
		templates+"goal.vision.md: comment other than an assembly marker",
		templates+"goal.vision.md: nested placeholder",
		templates+"constraint.md: placeholder in frontmatter",
		templates+"constraint.md: <!-- super --> belongs only in a stereotype template",
		templates+"functional-requirement.use-case.md: <!-- super --> must stand before the first levels marker",
		templates+"functional-requirement.prose.md: template is missing",
		templates+"unused.md: there is no type unused",
	)
}

func TestPagesCarryOnlyDeclaredFieldsWithValidValues(t *testing.T) {
	t.Parallel()
	files := wiki(t)
	page(files, "FR-001-ok", "stereotype: agile\nlevel: story\naliases: [Old title]\ntranslations: {de: Kasse, 'no': Kasse}\nlocal-authoring: true\n", "Literal `{{id}}` in code.\n")
	page(files, "ACT-001-ok", "diagram-type: activity\nsyntax: plantuml\n", "```plantuml\nstart\n```\n\n```yaml\nnot: a diagram\n```\n")
	want := []string{
		page(files, "FR-002-plain", "level: story\n", "") + ": required field stereotype is missing or empty",
		page(files, "FR-003-unknown", "stereotype: shall\n", "") + ": unknown stereotype shall",
		page(files, "FR-004-actor", "stereotype: use-case\nlevel: sea\nprimary-actor:\nscope-building-block: \"[[BB-001-x]]\"\n", "") + ": required field primary-actor is missing or empty",
		page(files, "FR-005-extra", "stereotype: agile\nlevel: story\nprimary-actor: \"[[STK-001-x]]\"\n", "") + ": field primary-actor is not declared by functional-requirement for stereotype agile",
		page(files, "FR-006-level", "stereotype: agile\nlevel: sea\n", "") + `: level "sea" is not one of epic, feature, story`,
		page(files, "FR-007-values", "stereotype: agile\nlevel: story\npriority: must\n", "Made from {{title}}.\n") + ": priority must is not one of Must",
		"wiki/functional-requirements/FR-007-values.md: template variable {{title}} left on the page",
		page(files, "QR-001-iso", "attribute: usability\n", "") + ": field attribute is not declared by quality-requirement",
		"wiki/quality-requirements/QR-001-iso.md: dimensions must name one or more Q42 dimensions",
		page(files, "QR-002-unknown", "dimensions: [usable, fast]\n", "") + ": dimensions fast is not one of reliable",
		page(files, "QR-003-scalar", "dimensions: usable\n", "") + ": dimensions must be a list",
		page(files, "DIA-001-two", "diagram-type: state\nsyntax: mermaid\n", "```mermaid\n```\n\n```plantuml\n```\n") + ": needs exactly one diagram block (plantuml or mermaid), found 2",
		page(files, "DIA-002-other", "diagram-type: state\nsyntax: plantuml\n", "```mermaid\n```\n") + ": the diagram block is mermaid, but syntax says plantuml",
		page(files, "DT-001-list", "translations: [Anbieter]\n", "") + ": translations must map language codes to text",
		page(files, "DT-002-empty", "translations: {de: ''}\n", "") + ": translations.de must be non-empty text",
		page(files, "DT-003-plain", "attributes: [{name: key}]\n", "") + ": field attributes is not declared by domain-term without a stereotype",
		page(files, "DT-004-value", "stereotype: value-object\nattributes: [{identifier: true}, {name: a, size: 1}]\nrelationships: [{to: \"[[DT-003-plain]]\", kind: generalization, multiplicity: \"1\"}]\n", "") + ": each attribute needs a name",
		"wiki/domain-terms/DT-004-value.md: only entities can have identifier attributes",
		"wiki/domain-terms/DT-004-value.md: attributes entry 2 must be a map with only name",
		"wiki/domain-terms/DT-004-value.md: generalization does not carry multiplicity",
	}
	write(files, "wiki/goals/STK-9.md", "---\nid: STK-9\ntype: stakeholder\nstatus: open\n---\n")
	want = append(want,
		"wiki/goals/STK-9.md: a stakeholder page belongs in wiki/stakeholders",
		"wiki/goals/STK-9.md: ID and file name must use the prefix STK",
		`wiki/goals/STK-9.md: status "open" is not one of draft`,
	)
	requireFindings(t, files, want...)
}

func TestResourcesNeedPairedAmountsDatesAndTeamMembers(t *testing.T) {
	t.Parallel()
	files := wiki(t)
	page(files, "RES-001-budget", "kind: budget\namount: 120000\nunit: EUR\navailable: {from: 2027-01-01, until: 2027-06-30}\nmembers: []\n", "")
	page(files, "RES-002-team", "kind: team\namount: 2.5\nunit: FTE\navailable: {from: 2027-03-01, until: }\nmembers: [\"[[STK-001-owner]]\"]\n", "")
	page(files, "RES-003-open", "kind: budget\namount:\nunit:\navailable: {}\n", "")
	requireFindings(t, files,
		page(files, "RES-004-no-kind", "", "")+": required field kind is missing or empty",
		page(files, "RES-005-half", "kind: budget\namount: 0\n", "")+": amount and unit must be recorded together",
		page(files, "RES-006-text", "kind: budget\namount: \"120,000\"\nunit: EUR\n", "")+": amount must be a finite number",
		page(files, "RES-007-nan", "kind: budget\namount: .nan\nunit: ''\n", "")+": amount must be a finite number",
		"wiki/resources/RES-007-nan.md: unit must be non-empty text",
		page(files, "RES-008-keys", "kind: time\navailable: {end: 2027-06-30}\n", "")+": available must be a map with only from and until keys",
		page(files, "RES-009-date", "kind: time\navailable: {until: June}\n", "")+": available.until must be a date in YYYY-MM-DD format",
		page(files, "RES-010-members", "kind: budget\nmembers: [\"[[STK-001-owner]]\"]\n", "")+": only a team can have members",
	)
}

func TestRoadmapAssignsEachPartOfARequirementToOneRelease(t *testing.T) {
	t.Parallel()
	files := wiki(t)
	page(files, "STK-001-owner", "", "")
	page(files, "BB-001-system", "", "")
	page(files, "RES-001-team", "kind: team\n", "")
	page(files, "RES-002-budget", "kind: budget\n", "")
	page(files, "FR-001-order", "stereotype: use-case\nlevel: sea\nprimary-actor: \"[[STK-001-owner]]\"\nscope-building-block: \"[[BB-001-system]]\"\n",
		"\n## Main flow\n\n1. The user orders.\n\n## Extensions\n\n- *1a.* Ordering fails.\n  - *1a1.* A nested branch.\n")
	page(files, "FR-002-story", "stereotype: agile\nlevel: story\n", "")
	page(files, "FR-003-epic", "stereotype: agile\nlevel: epic\n", "")
	page(files, "RDM-001-main", "kind: release\nrelease-key: v1\ntarget-date: 2027-06\nresponsible: \"[[RES-001-team]]\"\ntargets: [{to: \"[[FR-001-order]]\", slice: main}]\nuses: [\"[[RES-002-budget]]\"]\n", "")
	page(files, "RDM-002-extension", "kind: release\nrelease-key: v2\ntarget-date: 2027-Q3\ntargets: [{to: \"[[wiki/functional-requirements/FR-001-order|Order]]\", slice: 1a}, {to: \"[[FR-002-story]]\"}]\n", "")
	page(files, "RDM-003-deliverable", "kind: deliverable\ntarget-date: 2027\nresponsible: \"[[STK-001-owner]]\"\ntargets: [{to: \"[[BB-001-system]]\"}]\n", "")
	page(files, "RDM-004-plan", "kind: deliverable\ntargets: [{to: \"[[FR-003-epic]]\"}]\n", "")
	requireFindings(t, files)

	want := []string{
		page(files, "RDM-005-whole", "kind: release\nrelease-key: v5\ntargets: [{to: \"[[FR-001-order]]\"}]\n", "") + ": FR-001: overlapping scope (main, whole) in releases v1 and v5",
		"wiki/roadmap/RDM-005-whole.md: FR-001: overlapping scope (1a, whole) in releases v2 and v5",
		page(files, "RDM-006-slices", "kind: release\nrelease-key: v2\ntarget-date: 2027-02-29\ntargets: [{to: \"[[FR-001-order]]\", slice: 1a1}, {to: \"[[FR-002-story]]\", slice: main}, {to: \"[[FR-003-epic]]\"}, {to: \"[[BB-001-system]]\"}]\n", "") + ": duplicate release-key v2",
		"wiki/roadmap/RDM-006-slices.md: target-date \"2027-02-29\" must name a valid date",
		"wiki/roadmap/RDM-006-slices.md: FR-001: slice 1a1 does not exist",
		"wiki/roadmap/RDM-006-slices.md: FR-002: stereotype does not define a supported slice format",
		"wiki/roadmap/RDM-006-slices.md: FR-003: requirement level is not directly implementable",
		"wiki/roadmap/RDM-006-slices.md: targets must refer to requirements or to building blocks",
		page(files, "RDM-007-links", "kind: deliverable\nrelease-key: v7\ntarget-date: soon\nresponsible: \"[[RES-002-budget]]\"\nuses: [\"[[BB-001-system]]\"]\ntargets: [{to: \"[[FR-002-story]]\", slice: main}, {to: \"[[STK-001-owner]]\"}, {of: x}]\n", "") + ": only a release may have a release-key",
		"wiki/roadmap/RDM-007-links.md: target-date must be YYYY-MM-DD",
		"wiki/roadmap/RDM-007-links.md: responsible must link an existing stakeholder or team resource",
		"wiki/roadmap/RDM-007-links.md: uses must list links to existing resources",
		"wiki/roadmap/RDM-007-links.md: slice must be a name on a release requirement target",
		"wiki/roadmap/RDM-007-links.md: target [[STK-001-owner]] must link an existing requirement or building block",
		"wiki/roadmap/RDM-007-links.md: targets entry 3 must be a map with only to, slice",
		page(files, "RDM-008-backlog", "kind: release\nrelease-key: backlog\ntargets: []\n", "") + ": a release needs a non-empty release-key",
		"wiki/roadmap/RDM-008-backlog.md: targets must list at least one linked requirement or building block",
	}
	requireFindings(t, files, want...)
}

func TestEveryTypeStereotypeAndLevelAssembles(t *testing.T) {
	t.Parallel()
	model, err := Load(wiki(t))
	require.NoError(t, err)
	assembled := 0
	for _, typeName := range model.TypeNames() {
		stereotypes := model.stereotypeValues(typeName)
		if len(stereotypes) == 0 {
			stereotypes = []string{""}
		}
		for _, stereotype := range stereotypes {
			levels := []string{""}
			if own, ok := model.stereotypes[stereotypeKey{typeName, stereotype}]; ok && len(own.Levels) > 0 {
				levels = own.Levels
			}
			for _, level := range levels {
				name := typeName + "/" + stereotype + "/" + level
				content, err := model.Assemble(typeName, stereotype, level)
				require.NoError(t, err, name)
				page, problem := parsePage(name, []byte(strings.NewReplacer("{{id}}", "X-001", "{{title}}", "A page", "{{date}}", "2026-12-28").Replace(content)))
				require.Empty(t, problem, name)
				require.Equal(t, stereotype, page.text("stereotype"), name)
				require.Equal(t, level, page.text("level"), name)
				require.NotContains(t, content, "<!--", name)
				var allowed []string
				for _, field := range model.Fields(typeName, stereotype) {
					allowed = append(allowed, field.Name)
				}
				require.Subset(t, allowed, slices.Collect(maps.Keys(page.fields)), name)
				assembled++
			}
		}
	}
	require.Greater(t, assembled, len(model.TypeNames()))
}

func TestAssembleChoosesDefaultsLevelsAndLanguage(t *testing.T) {
	t.Parallel()
	files := wiki(t)
	model, err := Load(files)
	require.NoError(t, err)
	epic, err := model.Assemble("functional-requirement", "", "")
	require.NoError(t, err)
	require.Contains(t, epic, "\nstereotype: agile\nlevel: epic\n")
	require.NotContains(t, epic, "Acceptance criteria")
	story, err := model.Assemble("functional-requirement", "agile", "story")
	require.NoError(t, err)
	require.Contains(t, story, "Acceptance criteria")
	objective, err := model.Assemble("goal", "objective", "")
	require.NoError(t, err)
	require.Contains(t, objective, "\nmetric:\n")
	require.Contains(t, objective, "## Impact", "the stereotype inserts the body of its type")
	term, err := model.Assemble("domain-term", "", "")
	require.NoError(t, err)
	require.NotContains(t, term, "attributes:")

	for _, input := range [][3]string{{"nothing", "", ""}, {"goal", "", ""}, {"goal", "dream", ""}, {"functional-requirement", "agile", "sea"}, {"constraint", "", "story"}} {
		_, err := model.Assemble(input[0], input[1], input[2])
		require.Error(t, err, input)
	}

	write(files, wikiConfiguration, "language: de\ndefault_stereotypes: {domain-term: entity}\n")
	write(files, "_system/templates/de/template.domain-term.md", "---\nid: {{id}}\ntype: domain-term\ntitle: {{title}}\nstereotype:\nattributes: []\n---\n# {{title}}\n\nDeutsch\n")
	model, err = Load(files)
	require.NoError(t, err)
	term, err = model.Assemble("domain-term", "", "")
	require.NoError(t, err)
	require.Contains(t, term, "\nstereotype: entity\nattributes: []\nsource-of-truth:\n", "English fills in for the missing German stereotype template")
	require.Contains(t, term, "Deutsch\n\n**Identity.**")

	write(files, wikiConfiguration, "language: ../../raw\n")
	model, err = Load(files)
	require.NoError(t, err)
	_, err = model.Assemble("domain-term", "", "")
	require.ErrorContains(t, err, "ISO 639-1")
}
