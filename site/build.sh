#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")"

# Hugo enables module resolution when go.mod is in its project directory.
# Serialize builds so a second process cannot remove an active build's files.
mkdir .hugo-module-lock
trap 'rmdir .hugo-module-lock' EXIT
if [[ -e go.mod || -L go.mod || -e go.sum || -L go.sum ]]; then
  echo 'The site directory already contains a go.mod or go.sum.' >&2
  exit 2
fi
trap 'rm -f -- go.mod go.sum; rmdir .hugo-module-lock' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
cp -- hugo-go.mod go.mod
cp -- hugo-go.sum go.sum
GOWORK=off hugo "$@"
