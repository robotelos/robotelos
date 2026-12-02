#!/bin/sh
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Installs the Dart Sass CLI where Hugo 0.170+ expects it (on PATH). Idempotent.
# Output: .cache/dart-sass/dart-sass/sass

set -eu

DART_SASS_VERSION="${DART_SASS_VERSION:-1.108.2}"
root="$(cd "$(dirname "$0")/.." && pwd)"
install_dir="${root}/.cache/dart-sass"
sass_bin="${install_dir}/dart-sass/sass"

if [ -x "${sass_bin}" ]; then
	"${sass_bin}" --version >/dev/null 2>&1 || true
	echo "dart-sass: ${install_dir}/dart-sass (ok)"
	exit 0
fi

os="$(uname -s)"
arch="$(uname -m)"
case "${os}/${arch}" in
	Darwin/arm64) tarball="dart-sass-${DART_SASS_VERSION}-macos-arm64.tar.gz" ;;
	Darwin/x86_64) tarball="dart-sass-${DART_SASS_VERSION}-macos-x64.tar.gz" ;;
	Linux/x86_64) tarball="dart-sass-${DART_SASS_VERSION}-linux-x64.tar.gz" ;;
	Linux/aarch64 | Linux/arm64) tarball="dart-sass-${DART_SASS_VERSION}-linux-arm64.tar.gz" ;;
	*)
		echo "install-dart-sass: unsupported platform ${os}/${arch}" >&2
		exit 1
		;;
esac

base="https://github.com/sass/dart-sass/releases/download/${DART_SASS_VERSION}"
mkdir -p "${install_dir}"
cd "${install_dir}"
curl -sSfLO "${base}/${tarball}"
tar -xzf "${tarball}"
rm -f "${tarball}"
chmod +x "${sass_bin}"
echo "dart-sass: installed ${DART_SASS_VERSION} → ${install_dir}/dart-sass"