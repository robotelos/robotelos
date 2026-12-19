# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# The end to end suite over a call, locally and without LiveKit Cloud, in containers:
#   LiveKit server, mock Robotelos server, fake speech services, voice gateway, voice caller.
# The runner (robotelos-e2e) runs on this machine and speaks the specs through the caller. Run it
# once over text and once over voice and compare:
#   pwsh voice/scripts/chain-e2e.ps1
# The barge-in specs (chain-specs-bargein) also run by text, by voice with ROBOTELOS_VOICE_BARGE_IN=on (must pass) and by voice with
# ROBOTELOS_VOICE_BARGE_IN=off (interrupt and typed must fail on agent_quiet_within_ms only, stop and noise on agent_paused_and_resumed
# only; choice must pass, an open choice is not interrupted either way). All three use a second mock server (:8789)
# whose replies come 1.5 s late.
# The unheard-answer specs (chain-specs-unheard: unheard and its control heard) run by voice with ROBOTELOS_VOICE_BARGE_IN=off against the
# same late mock server, verbatim profile only, and must all pass: an answer spoken while the question still plays is
# not taken, the agent asks again, and the answer after the question was heard is taken.
# The specs of a call of two people (chain-specs-addressed, robotelos/robotelos#712) are not run here: only chain-e2e.sh runs them, in
# its step addressed_must_fail, which compares every finding of each spec with the takes-all world of addressedTable.
# Needs Docker and Go. The tokens are fixed test values of this closed setup.
$ErrorActionPreference = 'Stop'

function Write-Quiet($report) {
    $found = if (Test-Path $report) { Select-String -Path $report -Pattern '"quiet_after_onset_ms": *[0-9.]+' }
    if ($found) { $found | ForEach-Object { Write-Host $_.Matches[0].Value } } else { Write-Host 'quiet_after_onset_ms not measured' }
}

# The control with barge-in off: every barge-in spec was run and judged; choice passed, and of every other one the only
# failed finding is the expected one. A wrong verdict, a missing or unknown spec, another failed finding (agent_said too), a criterion that was not checked or a run
# that could not be made proves nothing.
function Test-OnlyExpectedFailed($report) {
    if (-not (Test-Path $report)) { return $false }
    $quiet = @{ kind = 'agent_quiet_within_ms'; detail = '^(the agent was quiet |the time to quiet was not measured)' }
    $paused = @{ kind = 'agent_paused_and_resumed'; detail = '^the agent paused [0-9]+ ms after ' }
    $want = @{ interrupt = $quiet; typed = $quiet; stop = $paused; noise = $paused; choice = 'PASS' }
    $specs = @((Get-Content -Raw $report | ConvertFrom-Json).specs)
    if ($specs.Count -ne $want.Count -or @($specs.id | Sort-Object -Unique).Count -ne $want.Count) { return $false }
    foreach ($spec in $specs) {
        $expected = $want[[string]$spec.id]
        $runs = @($spec.runs)
        if (-not $expected -or $runs.Count -ne 1) { return $false }
        $run = $runs[0]
        $failed = @($run.findings | Where-Object { -not $_.pass })
        if ($expected -is [string]) {
            if ($run.verdict -ne $expected -or $run.error -or $run.not_checked -or $failed.Count -ne 0) { return $false }
            continue
        }
        if ($run.verdict -ne 'FAIL' -or $run.error -or $run.not_checked -or $failed.Count -ne 1 -or
            $failed[0].criterion.kind -ne $expected.kind -or $failed[0].detail -notmatch $expected.detail) { return $false }
    }
    return $true
}

$root = Resolve-Path (Join-Path $PSScriptRoot '..\..')
$net = 'robotelos-chain-net'
$specs = Join-Path $PSScriptRoot 'chain-specs'
$tmp = [System.IO.Path]::GetTempPath()
$textReport = Join-Path $tmp 'robotelos-chain-text.json'
$voiceReport = Join-Path $tmp 'robotelos-chain-voice.json'
docker network create $net 2>$null | Out-Null
docker rm -f robotelos-chain-lk robotelos-chain 2>$null | Out-Null
try {
    docker run -d --name robotelos-chain-lk --network $net livekit/livekit-server:v1.8.4 --dev --bind 0.0.0.0 | Out-Null
    docker run -d --name robotelos-chain --network $net -p 127.0.0.1:8788:8788 -p 127.0.0.1:8789:8789 -p 127.0.0.1:8091:8091 `
        -p 127.0.0.1:8093:8093 -p 127.0.0.1:8094:8094 `
        -v "${root}:/src" -v robotelos-voice-gomod:/go/pkg/mod -e GOTOOLCHAIN=auto `
        golang:1.25-bookworm bash /src/voice/scripts/chain-run.sh | Out-Null
    $deadline = (Get-Date).AddMinutes(8)
    while ((docker logs robotelos-chain 2>&1 | Select-String 'chain ready') -eq $null) {
        if ((Get-Date) -gt $deadline) { docker logs robotelos-chain; throw 'the chain did not come up' }
        Start-Sleep -Seconds 3
    }
    Start-Sleep -Seconds 3
    $env:ROBOTELOS_E2E_TOKEN = 'chain-token'
    $env:ROBOTELOS_E2E_CALLER_TOKEN = 'caller-token'
    $common = @('--url', 'ws://127.0.0.1:8788/v1/ws', '--transport', 'ws', '--agent', 'mock', '--specs', $specs, '--quiet', '2s', '--first-wait', '30s')
    Write-Host '--- text'
    go run -C $root ./evalkit/cmd/robotelos-e2e @common --out $textReport
    $textExit = $LASTEXITCODE
    Write-Host '--- voice'
    go run -C $root ./evalkit/cmd/robotelos-e2e @common --channel voice --caller-url http://127.0.0.1:8091 `
        --voice-robotelos-url ws://robotelos-chain:8788/v1/ws --listen 10s --out $voiceReport
    $voiceExit = $LASTEXITCODE
    Write-Host '--- voice only scenarios (hang up and call again)'
    go run -C $root ./evalkit/cmd/robotelos-e2e @common --specs (Join-Path $PSScriptRoot 'chain-specs-voice') --channel voice --caller-url http://127.0.0.1:8091 `
        --voice-robotelos-url ws://robotelos-chain:8788/v1/ws --listen 10s
    $voiceOnlyExit = $LASTEXITCODE
    Write-Host '--- voice against the text run as baseline'
    go run -C $root ./evalkit/cmd/robotelos-e2e @common --channel voice --caller-url http://127.0.0.1:8091 `
        --voice-robotelos-url ws://robotelos-chain:8788/v1/ws --listen 10s --baseline $textReport
    $baselineExit = $LASTEXITCODE
    $bargeSpecs = Join-Path $PSScriptRoot 'chain-specs-bargein'
    $bargeOnReport = Join-Path $tmp 'robotelos-chain-bargein-on.json'
    $bargeOffReport = Join-Path $tmp 'robotelos-chain-bargein-off.json'
    Remove-Item -Force -ErrorAction SilentlyContinue $bargeOnReport, $bargeOffReport
    $bargeVoice = @('--url', 'ws://127.0.0.1:8789/v1/ws', '--specs', $bargeSpecs, '--channel', 'voice', '--voice-robotelos-url', 'ws://robotelos-chain:8789/v1/ws', '--listen', '10s')
    Write-Host '--- barge-in: text'
    go run -C $root ./evalkit/cmd/robotelos-e2e @common --url ws://127.0.0.1:8789/v1/ws --specs $bargeSpecs
    $bargeTextExit = $LASTEXITCODE
    Write-Host '--- barge-in: voice with ROBOTELOS_VOICE_BARGE_IN=on'
    go run -C $root ./evalkit/cmd/robotelos-e2e @common @bargeVoice --caller-url http://127.0.0.1:8093 --out $bargeOnReport
    $bargeOnExit = $LASTEXITCODE
    Write-Quiet $bargeOnReport
    Write-Host '--- barge-in: voice with ROBOTELOS_VOICE_BARGE_IN=off, the control'
    go run -C $root ./evalkit/cmd/robotelos-e2e @common @bargeVoice --caller-url http://127.0.0.1:8094 --out $bargeOffReport
    $bargeOffExit = $LASTEXITCODE
    Write-Quiet $bargeOffReport
    $bargeOffAsExpected = $bargeOffExit -ne 0 -and (Test-OnlyExpectedFailed $bargeOffReport)
    if ($bargeOffAsExpected) { Write-Host 'as expected: choice passed, every other spec failed on its expected criterion only' }
    else { Write-Host "with ROBOTELOS_VOICE_BARGE_IN=off choice must pass and every other spec fail on its expected criterion only (exit $bargeOffExit)" }
    Write-Host '--- unheard answers: voice with ROBOTELOS_VOICE_BARGE_IN=off, every spec must pass'
    go run -C $root ./evalkit/cmd/robotelos-e2e @common --url ws://127.0.0.1:8789/v1/ws --specs (Join-Path $PSScriptRoot 'chain-specs-unheard') --channel voice `
        --caller-url http://127.0.0.1:8094 --voice-robotelos-url ws://robotelos-chain:8789/v1/ws --listen 10s
    $unheardExit = $LASTEXITCODE
    $passes = @($textExit, $voiceExit, $voiceOnlyExit, $baselineExit, $bargeTextExit, $bargeOnExit, $unheardExit)
    if (@($passes | Where-Object { $_ -ne 0 }).Count -gt 0 -or -not $bargeOffAsExpected) { exit 1 }
} finally {
    docker rm -f robotelos-chain robotelos-chain-lk 2>$null | Out-Null
    docker network rm $net 2>$null | Out-Null
}
