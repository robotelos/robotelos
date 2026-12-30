# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# The registry existence check shared by scripts/release-preflight.sh and scripts/release-charts.sh. Source it; it is
# not run.
# shellcheck shell=bash

# image_absent REF: 0 only when the registry clearly says that the manifest does not exist; 1 when it exists; 2 when it
# cannot tell (authorization, network, a missing docker, any other output). Sets image_output. Used for images and for
# the Helm charts (an OCI artifact; UNVERIFIED: that `docker buildx imagetools inspect` accepts a chart manifest).
image_absent() {
  local ref="$1" status line seen=0
  image_output="$(docker buildx imagetools inspect "$ref" 2>&1)"
  status=$?
  [ "$status" -ne 0 ] || return 1 # found
  while IFS= read -r line; do
    line="${line%$'\r'}"
    [ -n "${line//[[:space:]]/}" ] || continue
    case "$line" in
      *"$ref: not found" | *"manifest unknown"* | *"MANIFEST_UNKNOWN"* | *"404 Not Found"*) seen=1 ;;
      *) return 2 ;; # a line that is not a clear "not found": authorization, network, anything else
    esac
  done <<<"$image_output"
  [ "$seen" -eq 1 ] || return 2
  return 0
}
