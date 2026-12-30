// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package metamodel

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	cockburnSlices = "cockburn"
	wholeScope     = "whole"
)

var (
	timingPattern    = regexp.MustCompile(`^(\d{4})(?:-(?:Q([1-4])|(\d{2})(?:-(\d{2}))?))?$`)
	mainStepPattern  = regexp.MustCompile(`(?m)^\d+\.\s+\S`)
	extensionPattern = regexp.MustCompile(`(?m)^[-*+]\s+(?:\*{1,2}|_{1,2})?(\d+[a-z])\.(?:[\s*_]|$)`)

	// unplannedReleases name open work in the backlog, so no release may use them.
	unplannedReleases = []string{"backlog", "unscheduled"}
)

// assignment puts a whole requirement, or one slice of it, into a release.
type assignment struct {
	path, release, target, scope string
}

func (model *Metamodel) checkRoadmap(pages []*wikiPage, index pageIndex) {
	releases := make(map[string]string)
	var assignments []assignment
	for _, page := range pages {
		if page.text("type") != "roadmap-entry" {
			continue
		}
		isRelease := page.text("kind") == "release"
		release, isText := page.fields["release-key"].(string)
		release = strings.TrimSpace(release)
		switch {
		case isRelease && (!isText || release == "" || slices.Contains(unplannedReleases, release)):
			model.report(page.path, "a release needs a non-empty release-key distinct from %s", strings.Join(unplannedReleases, " and "))
			release = ""
		case isRelease && releases[release] != "":
			model.report(page.path, "duplicate release-key %s, also used by %s", release, releases[release])
		case isRelease:
			releases[release] = page.path
		case page.fields["release-key"] != nil:
			model.report(page.path, "only a release may have a release-key")
		}
		if problem := timingProblem(page.text("target-date")); problem != "" {
			model.report(page.path, "%s", problem)
		}
		if responsible := page.fields["responsible"]; responsible != nil {
			party := index.resolve(responsible)
			if party == nil || party.text("type") != "stakeholder" && (party.text("type") != "resource" || party.text("kind") != "team") {
				model.report(page.path, "responsible must link an existing stakeholder or team resource")
			}
		}
		for _, used := range asList(page.fields["uses"]) {
			if resource := index.resolve(used); resource == nil || resource.text("type") != "resource" {
				model.report(page.path, "uses must list links to existing resources")
			}
		}
		assignments = append(assignments, model.checkRoadmapTargets(page, index, isRelease, release)...)
	}
	model.checkOverlaps(assignments)
}

func (model *Metamodel) checkRoadmapTargets(page *wikiPage, index pageIndex, isRelease bool, release string) []assignment {
	if isEmpty(page.fields["targets"]) {
		model.report(page.path, "targets must list at least one linked requirement or building block")
		return nil
	}
	var assignments []assignment
	types := make(map[string]bool)
	for _, entry := range model.entryMaps(page, "targets", "to", "slice") {
		target := index.resolve(entry["to"])
		if target == nil || target.text("type") != "functional-requirement" && target.text("type") != "building-block" {
			model.report(page.path, "target %s must link an existing requirement or building block", scalarText(entry["to"]))
			continue
		}
		types[target.text("type")] = true
		scope := wholeScope
		assigns := isRelease && target.text("type") == "functional-requirement"
		if entry["slice"] != nil {
			scope = scalarText(entry["slice"])
			if !assigns || scope == "" {
				model.report(page.path, "slice must be a name on a release requirement target")
				continue
			}
		}
		if !assigns {
			continue
		}
		if problem := model.assignmentProblem(target, scope); problem != "" {
			model.report(page.path, "%s: %s", target.text("id"), problem)
		} else if release != "" {
			assignments = append(assignments, assignment{page.path, release, target.text("id"), scope})
		}
	}
	if len(types) > 1 {
		model.report(page.path, "targets must refer to requirements or to building blocks, using one type per entry")
	}
	return assignments
}

func (model *Metamodel) assignmentProblem(target *wikiPage, scope string) string {
	stereotype, ok := model.stereotypes[stereotypeKey{target.text("type"), target.text("stereotype")}]
	switch {
	case !ok || !slices.Contains(stereotype.ImplementableLevel, target.text("level")):
		return "requirement level is not directly implementable"
	case scope == wholeScope:
		return ""
	case stereotype.SliceFormat != cockburnSlices:
		return "stereotype does not define a supported slice format"
	case !slices.Contains(useCaseSlices(target.body), scope):
		return "slice " + scope + " does not exist in the use case's main flow or direct extensions"
	default:
		return ""
	}
}

// useCaseSlices returns the parts of a use case that a release can deliver
// alone: the main flow and each directly numbered extension.
func useCaseSlices(body string) []string {
	var result []string
	for section := range strings.SplitSeq("\n"+body, "\n## ") {
		heading, content, _ := strings.Cut(section, "\n")
		switch strings.TrimSpace(heading) {
		case "Main flow":
			if mainStepPattern.MatchString(content) {
				result = append(result, "main")
			}
		case "Extensions":
			for _, extension := range extensionPattern.FindAllStringSubmatch(content, -1) {
				result = append(result, extension[1])
			}
		}
	}
	return result
}

func (model *Metamodel) checkOverlaps(assignments []assignment) {
	slices.SortFunc(assignments, func(left, right assignment) int {
		return cmp.Or(strings.Compare(left.target, right.target), strings.Compare(left.release, right.release), strings.Compare(left.scope, right.scope))
	})
	for index, left := range assignments {
		for _, right := range assignments[index+1:] {
			if left.target != right.target {
				break
			}
			if left.release != right.release && (left.scope == wholeScope || right.scope == wholeScope || left.scope == right.scope) {
				model.report(right.path, "%s: overlapping scope (%s, %s) in releases %s and %s", left.target, left.scope, right.scope, left.release, right.release)
			}
		}
	}
}

func timingProblem(value string) string {
	if value == "" {
		return ""
	}
	match := timingPattern.FindStringSubmatch(value)
	if match == nil {
		return "target-date must be YYYY-MM-DD, YYYY-MM, YYYY-Qn or YYYY"
	}
	month, day := cmp.Or(match[3], "01"), cmp.Or(match[4], "01")
	if _, err := time.Parse(time.DateOnly, match[1]+"-"+month+"-"+day); err != nil {
		return "target-date " + strconv.Quote(value) + " must name a valid date or period"
	}
	return ""
}
