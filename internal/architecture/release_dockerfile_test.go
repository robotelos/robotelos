// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The release images only copy binaries that GoReleaser built (ADR 0037, decision 16). The rule is
// an allowlist of instructions, not a list of forbidden ones: nothing in these files may run code,
// compile, or pull a layer from another stage.
var (
	releaseFromImage = regexp.MustCompile(`^[^\s$]+@sha256:[0-9a-f]{64}$`)
	releaseSyntaxDir = regexp.MustCompile(`(?i)^#\s*(syntax|escape)\s*=`)
	releaseAllowed   = map[string]bool{
		"FROM": true, "ARG": true, "COPY": true, "USER": true,
		"ENTRYPOINT": true, "LABEL": true,
	}
)

// releaseDockerfileViolations returns one message per rule that text breaks. Comments are ignored
// except a "# syntax=" directive, which would pull a frontend image that is not pinned, and a
// "# escape=" directive, which would change what the line continuation above means.
func releaseDockerfileViolations(text string) []string {
	var out []string
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var logical []string
	cur := ""
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if cur == "" && strings.HasPrefix(trimmed, "#") {
			if releaseSyntaxDir.MatchString(trimmed) {
				out = append(out, "syntax directive: "+trimmed)
			}
			continue
		}
		if before, ok := strings.CutSuffix(trimmed, `\`); ok {
			cur += strings.TrimSpace(before) + " "
			continue
		}
		cur += trimmed
		if strings.TrimSpace(cur) != "" {
			logical = append(logical, strings.TrimSpace(cur))
		}
		cur = ""
	}
	if strings.TrimSpace(cur) != "" {
		logical = append(logical, strings.TrimSpace(cur))
	}
	for _, l := range logical {
		fields := strings.Fields(l)
		instr := strings.ToUpper(fields[0])
		lower := strings.ToLower(l)
		if !releaseAllowed[instr] {
			out = append(out, "instruction "+instr+" is not allowed: "+l)
			continue
		}
		if strings.Contains(lower, "go build") {
			out = append(out, "compiler call: "+l)
		}
		switch instr {
		case "COPY":
			for _, f := range fields[1:] {
				if strings.HasPrefix(strings.ToLower(f), "--from") {
					out = append(out, "COPY --from is not allowed: "+l)
				}
			}
		case "FROM":
			out = append(out, releaseFromViolations(l, fields[1:])...)
		}
	}
	return out
}

func releaseFromViolations(line string, args []string) []string {
	var out []string
	if strings.Contains(line, "$") {
		out = append(out, "FROM must not use a variable: "+line)
	}
	for _, a := range args {
		if strings.HasPrefix(a, "--") {
			out = append(out, "FROM must not take a flag ("+a+"): "+line)
		}
	}
	if strings.HasPrefix(strings.ToLower(strings.Join(args, " ")), "golang") {
		out = append(out, "FROM golang: "+line)
	}
	if len(args) != 1 || !releaseFromImage.MatchString(args[0]) {
		out = append(out, "FROM must be <image>@sha256:<64 hex> and nothing else: "+line)
	}
	return out
}

const releaseDigest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestReleaseDockerfileRule(t *testing.T) {
	cases := []struct {
		name string
		text string
		bad  string // substring of a violation; empty means accepted
	}{
		{"distroless with tag and digest", "FROM gcr.io/distroless/static-debian12:nonroot@" + releaseDigest + "\nUSER nonroot:nonroot\n", ""},
		{"digest only", "FROM img@" + releaseDigest + "\n", ""},
		{"full copy file", "# a plain comment about go build is ignored\nFROM img@" + releaseDigest + "\nARG TARGETPLATFORM\nCOPY $TARGETPLATFORM/x /usr/local/bin/app\nLABEL a=b\nENTRYPOINT [\"/usr/local/bin/app\"]\n", ""},
		{"lowercase run", "FROM img@" + releaseDigest + "\nrun echo hi\n", "RUN"},
		{"run behind continuation", "FROM img@" + releaseDigest + "\nCOPY a b \\\n  && x\nLABEL a=b\nENV A=1 \\\n RUN y\n", "A=1 RUN y"},
		{"continuation hides run in label join", "FROM img@" + releaseDigest + "\nLABEL a=b \\\n  go build ./...\n", "compiler call"},
		{"continuation joins copy from flag", "FROM img@" + releaseDigest + "\nCOPY a \\\n --from=x /b\n", "COPY --from"},
		{"onbuild run", "FROM img@" + releaseDigest + "\nONBUILD RUN make\n", "ONBUILD"},
		{"cmd", "FROM img@" + releaseDigest + "\nCMD [\"x\"]\n", "CMD"},
		{"env", "FROM img@" + releaseDigest + "\nENV A=b\n", "ENV"},
		{"add", "FROM img@" + releaseDigest + "\nADD x /y\n", "ADD"},
		{"copy from", "FROM img@" + releaseDigest + "\nCOPY --from=x /a /b\n", "COPY --from"},
		{"from variable", "ARG BASE\nFROM ${BASE}\n", "variable"},
		{"from variable with digest", "FROM $BASE@" + releaseDigest + "\n", "variable"},
		{"from golang", "FROM golang:1.27\n", "FROM golang"},
		{"missing digest", "FROM gcr.io/distroless/static-debian12:nonroot\n", "@sha256"},
		{"short digest", "FROM img@sha256:abc\n", "@sha256"},
		{"platform flag", "FROM --platform=linux/amd64 img@" + releaseDigest + "\n", "flag"},
		{"as stage", "FROM img@" + releaseDigest + " AS build\n", "@sha256"},
		{"syntax directive", "# syntax=docker/dockerfile:1\nFROM img@" + releaseDigest + "\n", "syntax"},
		{"syntax directive spaced", "#  Syntax = docker/dockerfile:1\nFROM img@" + releaseDigest + "\n", "syntax"},
		{"escape directive", "# escape=`\nFROM img@" + releaseDigest + "\nLABEL a=b `\n RUN x\n", "escape"},
		{"go build in a copy argument", "FROM img@" + releaseDigest + "\nCOPY go build x\n", "go build"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := releaseDockerfileViolations(tc.text)
			if tc.bad == "" {
				if len(got) != 0 {
					t.Fatalf("want no violations, got %v", got)
				}
				return
			}
			for _, g := range got {
				if strings.Contains(g, tc.bad) {
					return
				}
			}
			t.Fatalf("want a violation containing %q, got %v", tc.bad, got)
		})
	}
}

func TestReleaseDockerfilesFollowTheRule(t *testing.T) {
	dir := filepath.Join("..", "..", "deploy", "release")
	for _, required := range []string{"Dockerfile", "Dockerfile.migrate"} {
		if _, err := os.Stat(filepath.Join(dir, required)); err != nil {
			t.Fatalf("deploy/release/%s is required: %v", required, err)
		}
	}
	paths, err := filepath.Glob(filepath.Join(dir, "Dockerfile*"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		for _, v := range releaseDockerfileViolations(string(b)) {
			t.Errorf("%s: %s", filepath.Base(p), v)
		}
	}
}
