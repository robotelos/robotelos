# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
# End to end test of the voice gateway against a local LiveKit server, in containers.
# Needs Docker. Nothing is written outside the containers; the keys are the public dev keys of
# livekit-server --dev. Run from anywhere:  pwsh voice/scripts/e2e.ps1
$ErrorActionPreference = 'Stop'
$root = Resolve-Path (Join-Path $PSScriptRoot '..\..')
$net = 'robotelos-voice-e2e'
docker network create $net 2>$null | Out-Null
docker rm -f robotelos-voice-lk 2>$null | Out-Null
docker run -d --name robotelos-voice-lk --network $net livekit/livekit-server --dev --bind 0.0.0.0 | Out-Null
try {
    Start-Sleep -Seconds 3
    docker run --rm --network $net -v "${root}:/src" -v robotelos-voice-gomod:/go/pkg/mod -e GOTOOLCHAIN=auto `
        -e VOICE_E2E_LIVEKIT_URL=ws://robotelos-voice-lk:7880 -e VOICE_E2E_LIVEKIT_KEY=devkey -e VOICE_E2E_LIVEKIT_SECRET=secret `
        golang:1.25-bookworm bash /src/voice/scripts/container-test.sh @args
    $testExit = $LASTEXITCODE # the docker commands of the cleanup overwrite it
} finally {
    docker rm -f robotelos-voice-lk 2>$null | Out-Null
    docker network rm $net 2>$null | Out-Null
}
exit $testExit
