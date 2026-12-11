#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Prints the environment GoReleaser reads (.goreleaser.yaml) as `export` lines, from scripts/buildversion (ADR 0037,
# decisions 13, 14 and 19; plan R5.0). Use it as: eval "$(bash scripts/release-env.sh snapshot)"
#
#   snapshot             VERSION, COMMIT, TREE_STATE, DATE and IMAGE_TAG_1..4 as the Makefile variable RELEASE_ENV maps
#                        them, by position: IMAGE_TAG_n is the n-th word of IMAGE_TAGS; on a dirty tree (IMAGE_TAGS is
#                        empty) IMAGE_TAG_1 is VERSION with + written as -.
#   release <version>    The same variables for the tag v<version>: IMAGE_TAG_1 is the exact version and IMAGE_TAG_2 to 4 are
#                        empty. There is no sha tag on a release: an rc and its final release can sit on one commit, so it
#                        would be overwritten (the commit is in the image labels). X.Y and latest are added by the promote
#                        step after the smoke test (plan R5.0, ADR 0037 decision 19). The tag must point at HEAD and the tree must
#                        be clean. Also exports GORELEASER_CURRENT_TAG=v<version>, and GORELEASER_PREVIOUS_TAG=<the nearest
#                        v* tag before that commit> when one exists (never `snapshot` or a dated snapshot tag; the first
#                        release has none and gets no such line).
#
# Nothing is printed when the script fails. BUILDVERSION is the command that computes the version (default:
# go run ./scripts/buildversion, run from the repository root). Tested by scripts/release-env_test.sh
# (make release-scripts-test).
set -euo pipefail

BUILDVERSION="${BUILDVERSION:-go run ./scripts/buildversion}"

die() {
  echo "release-env: $*" >&2
  exit 1
}

# bv_field KEY OUTPUT: the value of KEY in the KEY=value lines of buildversion.
bv_field() {
  local line
  while IFS= read -r line; do
    case "$line" in
      "$1="*)
        printf '%s' "${line#"$1="}"
        return 0
        ;;
    esac
  done <<<"$2"
  die "buildversion printed no $1"
}

emit() {
  local version="$1" commit="$2" tree_state="$3" date="$4" t1="$5" t2="$6" t3="$7" t4="$8"
  printf "export VERSION='%s'\n" "$version"
  printf "export COMMIT='%s'\n" "$commit"
  printf "export TREE_STATE='%s'\n" "$tree_state"
  printf "export DATE='%s'\n" "$date"
  printf "export IMAGE_TAG_1='%s'\n" "$t1"
  printf "export IMAGE_TAG_2='%s'\n" "$t2"
  printf "export IMAGE_TAG_3='%s'\n" "$t3"
  printf "export IMAGE_TAG_4='%s'\n" "$t4"
}

mode_snapshot() {
  local out version commit tree_state date tags
  # shellcheck disable=SC2086 # BUILDVERSION is a command with arguments
  out="$($BUILDVERSION)" || die "buildversion failed"
  version="$(bv_field VERSION "$out")"
  commit="$(bv_field COMMIT "$out")"
  tree_state="$(bv_field TREE_STATE "$out")"
  date="$(bv_field DATE "$out")"
  tags="$(bv_field IMAGE_TAGS "$out")"
  local -a words=()
  # shellcheck disable=SC2206 # splitting on spaces is the point
  words=($tags)
  if [ "${#words[@]}" -eq 0 ]; then
    words=("${version//+/-}")
  fi
  emit "$version" "$commit" "$tree_state" "$date" "${words[0]:-}" "${words[1]:-}" "${words[2]:-}" "${words[3]:-}"
}

mode_release() {
  local want="${1:-}"
  [ -n "$want" ] || die "release needs a version, for example: release 0.1.0"
  case "$want" in
    v*) die "give the version without the leading v: '$want'" ;;
  esac
  local out version commit tree_state date tags exact=""
  # shellcheck disable=SC2086
  out="$($BUILDVERSION --tag "v$want")" || die "buildversion refused the tag v$want (it must exist and point at HEAD)"
  version="$(bv_field VERSION "$out")"
  commit="$(bv_field COMMIT "$out")"
  tree_state="$(bv_field TREE_STATE "$out")"
  date="$(bv_field DATE "$out")"
  tags="$(bv_field IMAGE_TAGS "$out")"
  [ "$version" = "$want" ] || die "buildversion computed version '$version' for tag v$want"
  [ "$tree_state" = "clean" ] || die "the working tree is $tree_state: a release needs a clean tree"
  local tag
  for tag in $tags; do
    [ "$tag" = "$version" ] && exact="$tag"
  done
  [ -n "$exact" ] || die "image tags '$tags' do not contain the version $version"
  local previous
  previous="$(previous_tag "v$version")"
  emit "$version" "$commit" "$tree_state" "$date" "$exact" "" "" ""
  printf "export GORELEASER_CURRENT_TAG='v%s'\n" "$version"
  if [ -n "$previous" ]; then
    printf "export GORELEASER_PREVIOUS_TAG='%s'\n" "$previous"
  fi
}

# previous_tag TAG: the nearest v* tag before the commit of TAG, or nothing when there is none (the first release).
# GoReleaser would otherwise describe TAG^ with every tag but its git.ignore_tags, and could take the rolling `snapshot`
# or a dated snapshot tag (ADR 0037 decision 20).
previous_tag() {
  local parent="$1^{commit}^"
  git rev-parse -q --verify "$parent" >/dev/null || return 0
  local listed
  listed="$(git tag --merged "$parent" --list 'v*')" || die "git tag --merged $parent failed"
  [ -n "$listed" ] || return 0
  git describe --tags --abbrev=0 --match 'v*' "$parent" || die "git describe of $parent failed"
}

main() {
  local mode="${1:-}"
  case "$mode" in
    snapshot) mode_snapshot ;;
    release) shift && mode_release "$@" ;;
    *) die "usage: release-env.sh snapshot | release <version>" ;;
  esac
}

main "$@"
