#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")"

# Hugo reads module dependencies from these temporary files.
# Serialize builds so a second process cannot remove an active build's files.
mkdir .hugo-module-lock
if [[ -e go.mod || -L go.mod || -e go.sum || -L go.sum ]]; then
  rmdir .hugo-module-lock
  echo 'The site directory already contains a go.mod or go.sum.' >&2
  exit 2
fi

openapi_source=../api/openapi/controlplane.v1.json
openapi_dir=static/openapi
openapi_target="$openapi_dir/controlplane.v1.json"
if [[ ! -f $openapi_source ]]; then
  rmdir .hugo-module-lock
  echo "Generated OpenAPI document not found: $openapi_source" >&2
  exit 2
fi
if [[ -e $openapi_target || -L $openapi_target ]]; then
  rmdir .hugo-module-lock
  echo "Refusing to overwrite existing file: $openapi_target" >&2
  exit 2
fi

openapi_dir_created=0
if [[ ! -d $openapi_dir ]]; then
  openapi_dir_created=1
fi
openapi_staged=1

# The architecture pages draw their diagrams in the browser. The script comes
# from the pinned npm package, so the site needs no CDN.
mermaid_source=node_modules/mermaid/dist/mermaid.min.js
mermaid_target=assets/js/mermaid.min.js
if [[ ! -f $mermaid_source || -e $mermaid_target || -L $mermaid_target ]]; then
  rmdir .hugo-module-lock
  echo "Run npm ci in site/. It must provide $mermaid_source, and $mermaid_target must not exist." >&2
  exit 2
fi
content_stage=
generated_stage=
cleanup() {
  rm -f -- go.mod go.sum
  if [[ $openapi_staged -eq 1 ]]; then
    rm -f -- "$openapi_target"
  fi
  rm -f -- "$mermaid_target"
  if [[ $openapi_dir_created -eq 1 ]]; then
    rmdir -- "$openapi_dir" 2>/dev/null || true
  fi
  if [[ -n $content_stage ]]; then
    rm -rf -- "$content_stage"
  fi
  if [[ -n $generated_stage ]]; then
    rm -rf -- "$generated_stage"
  fi
  rmdir .hugo-module-lock
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
mkdir -p -- "$openapi_dir"
cp -- "$openapi_source" "$openapi_target"
cp -- "$mermaid_source" "$mermaid_target"
cp -- hugo-go.mod go.mod
cp -- hugo-go.sum go.sum
content_stage=$(mktemp -d .hugo-content.XXXXXX)
generated_stage=$(mktemp -d .robotelos-arc.XXXXXX)
rmdir -- "$generated_stage"
cp -a -- content/. "$content_stage/"
(cd .. && GOWORK=off go run ./cmd/robotelos-arc --root . verify-history)
architecture_args=()
if [[ -n ${ROBOTELOS_ARC_BACKLOG_SNAPSHOT:-} || -n ${ROBOTELOS_ARC_BACKLOG_AS_OF:-} ]]; then
  architecture_args+=(--issue-snapshot "${ROBOTELOS_ARC_BACKLOG_SNAPSHOT:-}" --snapshot-as-of "${ROBOTELOS_ARC_BACKLOG_AS_OF:-}")
fi
(cd .. && GOWORK=off go run ./cmd/robotelos-arc --root . generate --output "site/$generated_stage" "${architecture_args[@]}")
cp -a -- "$generated_stage"/. "$content_stage/"
GOWORK=off hugo --contentDir "$content_stage" "$@"
