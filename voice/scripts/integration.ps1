# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Runs the LiveKit integration tests of voice/agent and voice/datalane (they need a container engine).
#
# `go test` builds each test program into a new temporary folder on every run. Windows Firewall ties its
# allow rule to the path of the program, so it asks again on every run (the tests join a room, and the
# WebRTC client opens UDP sockets). This script builds the programs once into a fixed folder and runs them
# from there: the firewall asks once per program, then never again.
param(
    [string[]]$Package = @('agent', 'datalane'),
    [string]$OutDir = (Join-Path $env:LOCALAPPDATA 'robotelos\testbin'),
    [string]$Go = ''
)

$ErrorActionPreference = 'Stop'

if (-not $Go) {
    $goCommand = Get-Command go -ErrorAction SilentlyContinue
    if ($goCommand) {
        $Go = $goCommand.Source
    } elseif (Test-Path 'C:\Program Files\Go\bin\go.exe') {
        $Go = 'C:\Program Files\Go\bin\go.exe'
    } else {
        throw 'Go was not found. Pass -Go with the full path to go.exe.'
    }
}

$voice = Split-Path -Parent $PSScriptRoot
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

$failed = @()
foreach ($name in $Package) {
    $exe = Join-Path $OutDir "$name.test.exe"
    Write-Host "== build $name.test.exe in $OutDir =="
    & $Go -C $voice test -c -tags=integration -o $exe "./$name"
    if ($LASTEXITCODE -ne 0) { throw "building the test program of $name failed" }

    Write-Host "== run $name.test.exe =="
    # A test program runs in its package folder, so that testdata paths resolve as under go test.
    Push-Location (Join-Path $voice $name)
    try {
        & $exe '-test.count=1' '-test.v'
        if ($LASTEXITCODE -ne 0) { $failed += $name }
    } finally {
        Pop-Location
    }
}

if ($failed.Count -gt 0) { throw "failed: $($failed -join ', ')" }
