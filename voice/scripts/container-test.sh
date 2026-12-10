#!/bin/bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Runs inside the build container: installs the native libraries and runs the tests of the
# module, including the LiveKit end to end tests (see voice/README.md). Arguments go to
# `go test`.
set -euo pipefail
apt-get update -qq >/dev/null
apt-get install -y -qq libopus-dev libopusfile-dev libsoxr-dev pkg-config gcc >/dev/null 2>&1
export CGO_ENABLED=1 GOWORK=off
export GOFLAGS="-tags=voice_native"
cd /src
go vet ./voice/... ./cmd/voice-gateway
go test -count=1 "$@" ./voice/... ./cmd/voice-gateway 2>&1 | grep -v 'pion\.\|"level"=0'
