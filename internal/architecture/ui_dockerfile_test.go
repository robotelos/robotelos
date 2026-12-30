// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The web UI image (ui/Dockerfile, issue #660, plan R5.4): a build stage and a runtime stage that holds only the
// Next.js standalone output, no native file in it, every base pinned by digest, a numeric non-root user, and a version that comes from
// one required build argument (VERSION) and reaches the page through NEXT_PUBLIC_ROBOTELOS_VERSION.

type uiStage struct {
	from  string   // the FROM line
	lines []string // the logical instructions after FROM
}

var (
	uiFromLine    = regexp.MustCompile(`^FROM\s+[^\s$]+@sha256:[0-9a-f]{64}(\s+AS\s+[a-z0-9-]+)?$`)
	uiBuildFrom   = regexp.MustCompile(`^FROM\s+--platform=\$BUILDPLATFORM\s+[^\s$]+@sha256:[0-9a-f]{64}\s+AS\s+[a-z0-9-]+$`)
	uiNumericUser = regexp.MustCompile(`^USER\s+(\d+)(:\d+)?$`)
	uiPackageMgr  = regexp.MustCompile(`"packageManager":\s*"pnpm@[0-9]+\.[0-9]+\.[0-9]+\+sha512\.[0-9a-f]{128}"`)
	// corepack comes as a tarball fetched by `npm pack` and checked with `sha512sum -c` before it is installed.
	uiCorepackPack   = regexp.MustCompile(`npm pack .*corepack@\d+\.\d+\.\d+`)
	uiCorepackSum    = regexp.MustCompile(`[0-9a-f]{128}\s+\S*corepack-\d+\.\d+\.\d+\.tgz.*\|\s*sha512sum\s+-c`)
	uiCorepackRemote = regexp.MustCompile(`npm (install|i)\b[^&;]*\bcorepack@`)
	uiCSSImport      = regexp.MustCompile(`(?m)^\s*@import\s+['"]([^'"]+)['"]`)
	uiRequiredArg    = []string{"VERSION", "REVISION", "CREATED"}
	uiOCILabels      = map[string]string{
		"org.opencontainers.image.title":    "robotelos-ui",
		"org.opencontainers.image.version":  "${VERSION}",
		"org.opencontainers.image.revision": "${REVISION}",
		"org.opencontainers.image.source":   "https://github.com/robotelos/robotelos",
		"org.opencontainers.image.licenses": "Apache-2.0",
		"org.opencontainers.image.created":  "${CREATED}",
	}
)

// uiStages splits a Dockerfile into stages of logical instructions (continuations joined, comments dropped).
func uiStages(text string) []uiStage {
	var stages []uiStage
	cur := ""
	add := func(l string) {
		l = strings.Join(strings.Fields(l), " ")
		if l == "" {
			return
		}
		if strings.HasPrefix(strings.ToUpper(l), "FROM ") {
			stages = append(stages, uiStage{from: l})
			return
		}
		if len(stages) > 0 {
			stages[len(stages)-1].lines = append(stages[len(stages)-1].lines, l)
		}
	}
	for line := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		if before, ok := strings.CutSuffix(trimmed, `\`); ok {
			cur += before + " "
			continue
		}
		add(cur + trimmed)
		cur = ""
	}
	add(cur)
	return stages
}

// uiDockerfileViolations returns one message per rule that the UI Dockerfile text breaks.
func uiDockerfileViolations(text string) []string {
	var out []string
	stages := uiStages(text)
	if len(stages) < 2 {
		return append(out, "want a build stage and a runtime stage, got "+strconv.Itoa(len(stages))+" stage(s)")
	}
	build, final := stages[:len(stages)-1], stages[len(stages)-1]
	// The build runs once, on the platform of the builder; the runtime stage runs on the target platform. That is sound
	// only while the output holds no native file, which check-native-files.mjs proves (uiCheckViolations).
	for _, s := range build {
		if !uiBuildFrom.MatchString(s.from) {
			out = append(out, "a build stage must be FROM --platform=$BUILDPLATFORM <image>@sha256:<64 hex> AS <name>: "+s.from)
		}
	}
	if !uiFromLine.MatchString(final.from) {
		out = append(out, "the runtime stage must be FROM <image>@sha256:<64 hex>, without a variable or flag (no BUILDPLATFORM): "+final.from)
	}

	// Required build arguments: declared and refused when empty, in a stage the runtime stage copies from.
	var buildLines []string
	for _, s := range build {
		buildLines = append(buildLines, s.lines...)
	}
	for _, a := range uiRequiredArg {
		if !slices.Contains(buildLines, "ARG "+a) {
			out = append(out, "the build stage does not declare ARG "+a)
		}
		if !slices.ContainsFunc(buildLines, func(l string) bool {
			return strings.HasPrefix(l, "RUN ") && strings.Contains(l, "${"+a+":?")
		}) {
			out = append(out, "no RUN of the build stage fails on an empty "+a+` (want "${`+a+`:?...}")`)
		}
	}
	// corepack (which provides the pinned pnpm) is fetched, checked against its sha512 and installed from the file.
	if run := strings.Join(buildLines, "\n"); strings.Contains(run, "corepack") {
		if !uiCorepackPack.MatchString(run) || !uiCorepackSum.MatchString(run) {
			out = append(out, "the build stage must fetch corepack with npm pack and check it with sha512sum -c against a pinned sha512")
		}
		if uiCorepackRemote.MatchString(run) {
			out = append(out, "the build stage installs corepack from the registry instead of the checked tarball")
		}
	}
	// The project licence reaches /licenses/LICENSE through the build stage (the runtime stage copies no context).
	if !slices.Contains(buildLines, "COPY LICENSE /out/licenses/LICENSE") {
		out = append(out, "the build stage does not COPY LICENSE /out/licenses/LICENSE")
	}
	if !slices.Contains(final.lines, "COPY --from=build /out/licenses /licenses") {
		out = append(out, "the runtime stage does not COPY --from=build /out/licenses /licenses")
	}

	// One source for the version: NEXT_PUBLIC_ROBOTELOS_VERSION from VERSION, set before `pnpm build`.
	env, nextBuild := -1, -1
	for i, l := range buildLines {
		if env < 0 && (l == "ENV NEXT_PUBLIC_ROBOTELOS_VERSION=${VERSION}" || l == "ENV NEXT_PUBLIC_ROBOTELOS_VERSION=$VERSION") {
			env = i
		}
		if nextBuild < 0 && strings.HasPrefix(l, "RUN ") && strings.Contains(l, "pnpm build") && !strings.Contains(l, "control-api") {
			nextBuild = i
		}
	}
	switch {
	case env < 0:
		out = append(out, "the build stage does not set ENV NEXT_PUBLIC_ROBOTELOS_VERSION=${VERSION}")
	case nextBuild < 0:
		out = append(out, "the build stage has no RUN with pnpm build of the UI")
	case env > nextBuild:
		out = append(out, "NEXT_PUBLIC_ROBOTELOS_VERSION is set after pnpm build, so Next.js cannot fix it into the bundle")
	}

	out = append(out, uiCheckViolations(buildLines, nextBuild)...)

	// The runtime stage: copies only, numeric non-root user, standalone server.
	var user, cmd string
	labels := map[string]string{}
	for _, l := range final.lines {
		instr := strings.ToUpper(strings.Fields(l)[0])
		switch instr {
		case "RUN", "ADD":
			out = append(out, "the runtime stage must not "+instr+" (no install, no download): "+l)
		case "USER":
			user = l
		case "CMD":
			cmd = l
		case "LABEL":
			for kv := range strings.FieldsSeq(strings.TrimPrefix(l, "LABEL ")) {
				if k, v, ok := strings.Cut(kv, "="); ok {
					labels[k] = strings.Trim(v, `"`)
				}
			}
		case "COPY":
			if !strings.Contains(l, "--from=") {
				out = append(out, "the runtime stage copies from the build context, not a build stage: "+l)
			}
		}
	}
	if m := uiNumericUser.FindStringSubmatch(user); len(m) == 0 || strings.Trim(m[1], "0") == "" {
		out = append(out, "the runtime stage's last USER must be a numeric uid other than 0, got "+strconv.Quote(user))
	}
	if cmd != `CMD ["node", "ui/server.js"]` {
		out = append(out, `the runtime stage must start CMD ["node", "ui/server.js"], got `+strconv.Quote(cmd))
	}
	if !slices.ContainsFunc(final.lines, func(l string) bool {
		return strings.HasPrefix(l, "ENV ") && slices.Contains(strings.Fields(l), "HOSTNAME=0.0.0.0")
	}) {
		out = append(out, "the runtime stage does not set HOSTNAME=0.0.0.0 (the standalone server listens on HOSTNAME)")
	}
	for k, want := range uiOCILabels {
		if labels[k] != want {
			out = append(out, "label "+k+" = "+strconv.Quote(labels[k])+", want "+strconv.Quote(want))
		}
	}
	for _, a := range uiRequiredArg {
		if !slices.Contains(final.lines, "ARG "+a) {
			out = append(out, "the runtime stage does not declare ARG "+a+" for its label")
		}
	}
	return out
}

// uiCheckViolations requires the two checks of the build stage: no native file in the output of pnpm build (nextBuild is
// its instruction), and only allowed licences, for ui/ and the SDK, before the licence texts are collected.
func uiCheckViolations(buildLines []string, nextBuild int) []string {
	const native = "node scripts/check-native-files.mjs .next/standalone"
	var out []string
	if nextBuild >= 0 {
		after := strings.Join(buildLines[nextBuild:], "\n")
		if strings.LastIndex(after, native) < strings.LastIndex(after, "pnpm build") {
			out = append(out, "the build stage does not run "+native+" after pnpm build")
		}
	}
	before, _, _ := strings.Cut(strings.Join(buildLines, "\n"), "node scripts/collect-licenses.mjs ")
	for _, file := range []string{"/tmp/licenses.json", "/tmp/licenses-sdk.json"} {
		if !strings.Contains(before, "node scripts/check-licenses.mjs "+file) {
			out = append(out, "the build stage does not check the licences in "+file+" with check-licenses.mjs before it collects the texts")
		}
	}
	for _, l := range buildLines {
		if strings.Contains(l, "scripts/check-") && (strings.Contains(l, ";") || strings.Contains(l, "||")) {
			out = append(out, "a check must fail the build, so its RUN joins commands with && only: "+l)
		}
	}
	return out
}

// uiBareImports returns the package names a stylesheet imports by bare specifier (not ./, ../, / or a URL).
func uiBareImports(css string) []string {
	var out []string
	for _, m := range uiCSSImport.FindAllStringSubmatch(css, -1) {
		spec := m[1]
		if strings.HasPrefix(spec, ".") || strings.HasPrefix(spec, "/") || strings.Contains(spec, ":") {
			continue
		}
		parts := strings.SplitN(spec, "/", 3)
		name := parts[0]
		if strings.HasPrefix(name, "@") && len(parts) > 1 {
			name += "/" + parts[1]
		}
		out = append(out, name)
	}
	return out
}

func TestUIBareImports(t *testing.T) {
	css := "@import 'tailwindcss';\n@import './theme.css';\n@import \"@scope/pkg/x.css\";\n  @import 'tw-animate-css';\n@import '/abs.css';\n@import 'https://x/y.css';\n"
	if got, want := uiBareImports(css), []string{"tailwindcss", "@scope/pkg", "tw-animate-css"}; !slices.Equal(got, want) {
		t.Fatalf("uiBareImports = %v, want %v", got, want)
	}
}

const uiDigest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// uiGoodDockerfile is the smallest file the rule accepts; each negative case breaks one property of it.
var uiGoodDockerfile = strings.Join([]string{
	"FROM --platform=$BUILDPLATFORM node@" + uiDigest + " AS build",
	"ARG VERSION",
	"ARG REVISION",
	"ARG CREATED",
	`RUN npm pack corepack@0.37.0 && echo "` + strings.Repeat("ab", 64) + `  corepack-0.37.0.tgz" | sha512sum -c - && npm install --global ./corepack-0.37.0.tgz`,
	"COPY LICENSE /out/licenses/LICENSE",
	`RUN : "${VERSION:?}" "${REVISION:?}" "${CREATED:?}"`,
	"ENV NEXT_PUBLIC_ROBOTELOS_VERSION=${VERSION}",
	"RUN pnpm install && pnpm build",
	"RUN node scripts/check-native-files.mjs .next/standalone",
	"RUN node scripts/check-licenses.mjs /tmp/licenses.json && node scripts/check-licenses.mjs /tmp/licenses-sdk.json",
	"RUN node scripts/collect-licenses.mjs /tmp/licenses.json /out/licenses/npm",
	"FROM node@" + uiDigest,
	"ARG VERSION",
	"ARG REVISION",
	"ARG CREATED",
	"ENV NODE_ENV=production HOSTNAME=0.0.0.0",
	"COPY --from=build /out /app",
	"COPY --from=build /out/licenses /licenses",
	`LABEL org.opencontainers.image.title=robotelos-ui \`,
	`  org.opencontainers.image.version="${VERSION}" org.opencontainers.image.revision="${REVISION}" \`,
	`  org.opencontainers.image.source=https://github.com/robotelos/robotelos org.opencontainers.image.licenses=Apache-2.0 \`,
	`  org.opencontainers.image.created="${CREATED}"`,
	"USER 1000:1000",
	`CMD ["node", "ui/server.js"]`,
}, "\n")

func TestUIDockerfileRule(t *testing.T) {
	if got := uiDockerfileViolations(uiGoodDockerfile); len(got) != 0 {
		t.Fatalf("the minimal good file has violations: %v", got)
	}
	cases := []struct {
		name, old, new, bad string
	}{
		{"one stage", "FROM --platform=$BUILDPLATFORM node@" + uiDigest + " AS build\n", "", "build stage and a runtime stage"},
		{"tag without digest", "FROM node@" + uiDigest + "\n", "FROM node:26\n", "@sha256"},
		{"runtime on the build platform", "FROM node@" + uiDigest, "FROM --platform=$BUILDPLATFORM node@" + uiDigest, "the runtime stage must be"},
		{"build on the target platform", "FROM --platform=$BUILDPLATFORM node", "FROM node", "a build stage must be"},
		{"build stage without digest", "node@" + uiDigest + " AS build", "node:26 AS build", "a build stage must be"},
		{"no native file check", "RUN node scripts/check-native-files.mjs .next/standalone\n", "", "check-native-files.mjs"},
		{"native file check before the build", "RUN pnpm install && pnpm build\nRUN node scripts/check-native-files.mjs .next/standalone", "RUN node scripts/check-native-files.mjs .next/standalone\nRUN pnpm install && pnpm build", "after pnpm build"},
		{"native file check ignored", ".next/standalone\n", ".next/standalone || true\n", "must fail the build"},
		{"UI licences unchecked", "node scripts/check-licenses.mjs /tmp/licenses.json && ", "", "the licences in /tmp/licenses.json"},
		{"SDK licences unchecked", " && node scripts/check-licenses.mjs /tmp/licenses-sdk.json", "", "the licences in /tmp/licenses-sdk.json"},
		{"licences checked too late", "RUN node scripts/check-licenses.mjs", "RUN node scripts/collect-licenses.mjs x\nRUN node scripts/check-licenses.mjs", "before it collects"},
		{"root user", "USER 1000:1000", "USER 0", "numeric uid"},
		{"named user", "USER 1000:1000", "USER node", "numeric uid"},
		{"no user", "USER 1000:1000", "", "numeric uid"},
		{"version not required", `"${VERSION:?}" `, "", "empty VERSION"},
		{"created not declared", "ARG CREATED\nRUN", "RUN", "ARG CREATED"},
		{"version after build", "ENV NEXT_PUBLIC_ROBOTELOS_VERSION=${VERSION}\nRUN pnpm install && pnpm build", "RUN pnpm install && pnpm build\nENV NEXT_PUBLIC_ROBOTELOS_VERSION=${VERSION}", "after pnpm build"},
		{"version not wired", "ENV NEXT_PUBLIC_ROBOTELOS_VERSION=${VERSION}", "ENV NEXT_PUBLIC_ROBOTELOS_VERSION=dev", "NEXT_PUBLIC_ROBOTELOS_VERSION"},
		{"install in runtime", "COPY --from=build /out /app", "RUN pnpm install --prod", "must not RUN"},
		{"copy from context", "COPY --from=build /out /app", "COPY . /app", "build context"},
		{"next start", `CMD ["node", "ui/server.js"]`, `CMD ["pnpm", "start"]`, "ui/server.js"},
		{"no hostname", "ENV NODE_ENV=production HOSTNAME=0.0.0.0", "ENV NODE_ENV=production", "HOSTNAME"},
		{"corepack from registry", "npm install --global ./corepack-0.37.0.tgz", "npm install --global corepack@0.37.0", "from the registry"},
		{"corepack unchecked", " | sha512sum -c -", "", "sha512sum -c"},
		{"no project licence", "COPY LICENSE /out/licenses/LICENSE\n", "", "COPY LICENSE"},
		{"licences not copied", "COPY --from=build /out/licenses /licenses\n", "", "/out/licenses /licenses"},
		{"label missing", `org.opencontainers.image.revision="${REVISION}"`, "", "image.revision"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			text := strings.Replace(uiGoodDockerfile, tc.old, tc.new, 1)
			if text == uiGoodDockerfile {
				t.Fatalf("case does not change the file: %q not found", tc.old)
			}
			got := uiDockerfileViolations(text)
			if !slices.ContainsFunc(got, func(g string) bool { return strings.Contains(g, tc.bad) }) {
				t.Fatalf("want a violation containing %q, got %v", tc.bad, got)
			}
		})
	}
}

func TestUIDockerfile(t *testing.T) {
	root := repoRoot(t)
	read := func(rel string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		return string(b)
	}
	for _, v := range uiDockerfileViolations(read("ui/Dockerfile")) {
		t.Error("ui/Dockerfile: " + v)
	}
	if !strings.Contains(read("ui/next.config.ts"), `output: "standalone"`) {
		t.Error(`ui/next.config.ts: want output: "standalone" (the runtime stage starts ui/server.js)`)
	}
	for _, rel := range []string{"ui/package.json", "sdk/control-api-ts/package.json"} {
		if !uiPackageMgr.MatchString(read(rel)) {
			t.Error(rel + ": packageManager must pin pnpm with its sha512 (pnpm@X.Y.Z+sha512.<hex>), which corepack checks")
		}
	}
	// A bare package the stylesheet imports is resolved by the production build, so it must be a dependency.
	var pkg struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	if err := json.Unmarshal([]byte(read("ui/package.json")), &pkg); err != nil {
		t.Fatalf("ui/package.json: %v", err)
	}
	for _, imp := range uiBareImports(read("ui/styles/globals.css")) {
		if _, ok := pkg.Dependencies[imp]; !ok {
			t.Errorf("ui/styles/globals.css imports %q, which ui/package.json does not list in dependencies", imp)
		}
	}
	// No image optimizer: sharp pulls in libvips (LGPL-3.0), which the licence step refuses. Images are served as files.
	if !regexp.MustCompile(`images:\s*\{\s*unoptimized:\s*true\s*\}`).MatchString(read("ui/next.config.ts")) {
		t.Error("ui/next.config.ts: want images: { unoptimized: true } (no sharp in the image)")
	}
	for line := range strings.SplitSeq(strings.ReplaceAll(read("ui/pnpm-lock.yaml"), "\r", ""), "\n") {
		key := strings.Trim(strings.TrimSpace(line), "'")
		if strings.HasPrefix(key, "sharp@") || strings.HasPrefix(key, "@img/") {
			t.Errorf("ui/pnpm-lock.yaml: want no sharp or @img/ package, found %q", strings.TrimSpace(line))
		}
	}
	ignore := strings.Fields(strings.ReplaceAll(read(".dockerignore"), "\r", ""))
	for _, want := range []string{".git", "**/.env*", "**/node_modules", "**/.next"} {
		if !slices.Contains(ignore, want) {
			t.Errorf(".dockerignore: want the line %q", want)
		}
	}
}
