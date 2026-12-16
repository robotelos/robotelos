# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Runs the voice gateway container with the credentials of your LiveKit Cloud project.
# The credentials come from the LiveKit CLI (`lk cloud auth` once, then this script); they are
# read into this process and handed to Docker by name, so they are never printed or written
# to a file. Needs: Docker, the image (docker build -f voice/Dockerfile -t robotelos-voice-gateway .)
# and the LiveKit CLI.
#
#   $env:ROBOTELOS_VOICE_GATEWAY_TOKEN = "<a long random value>"; pwsh voice/scripts/run-gateway.ps1
#   control API on http://127.0.0.1:8090, reachable from this machine only; callers send the token.
#   ROBOTELOS_ALLOWED_URLS lists the Robotelos addresses a request may name (comma separated).
$ErrorActionPreference = 'Stop'
$env:LK_NO_SKILLS_PROMPT = '1'
foreach ($l in (lk app env 2>$null)) {
    if ($l -match '^(LIVEKIT_URL|LIVEKIT_API_KEY|LIVEKIT_API_SECRET)=(.*)$') {
        Set-Item -Path ('env:' + $Matches[1]) -Value $Matches[2].Trim('"')
    }
}
foreach ($n in 'LIVEKIT_URL', 'LIVEKIT_API_KEY', 'LIVEKIT_API_SECRET') {
    if (-not [Environment]::GetEnvironmentVariable($n, 'Process')) { throw "$n is missing: run 'lk cloud auth' first" }
}
docker rm -f robotelos-voice-gateway 2>$null | Out-Null
docker run --rm --name robotelos-voice-gateway -p 127.0.0.1:8090:8090 `
    -e LIVEKIT_URL -e LIVEKIT_API_KEY -e LIVEKIT_API_SECRET -e ROBOTELOS_VOICE_GATEWAY_TOKEN -e ROBOTELOS_ALLOWED_URLS `
    robotelos-voice-gateway
