#!/bin/sh
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Turns on the shared git hooks of this repository (the scripts in .githooks) for this clone.
# Git never installs hooks on clone, so run this once:  sh scripts/install-hooks.sh
# Undo with: git config --unset core.hooksPath

set -eu
root=$(git rev-parse --show-toplevel)
cd "$root"
chmod +x .githooks/pre-commit .githooks/pre-push 2>/dev/null || true
git config core.hooksPath .githooks
echo "git hooks enabled (core.hooksPath = .githooks)."
echo "pre-commit: gofmt, SPDX headers, secret scan. pre-push: go build, go vet, golangci-lint."
echo "Optional tools: gitleaks (secret scan), golangci-lint (lint); a missing tool is skipped with a warning."
