# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Runs the delivery benchmarks and compares two runs, for Windows without make.
# See docs/architecture/benchmarks.md.
#
#   pwsh scripts/bench.ps1 -Save before          # run and keep bench/before.txt
#   pwsh scripts/bench.ps1 -Save after
#   pwsh scripts/bench.ps1 -Old before -New after  # benchstat of the two
#   pwsh scripts/bench.ps1                       # run and print only

param(
    [string]$Save = '',
    [string]$Old = '',
    [string]$New = '',
    [string]$Bench = '.',
    [string]$Packages = './protocol/server/',
    [string]$BenchTime = '1s',
    [int]$Count = 10
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$benchstat = 'golang.org/x/perf/cmd/benchstat@v0.0.0-20261009192801-be2c69fb417e'

if ($Old -or $New) {
    if (-not ($Old -and $New)) { throw '-Old and -New go together' }
    go run $benchstat "bench/$Old.txt" "bench/$New.txt"
    exit $LASTEXITCODE
}

$goArgs = @('test', '-run', '^$', '-bench', $Bench, '-benchtime', $BenchTime, '-count', $Count) + $Packages.Split(',')
if ($Save) {
    New-Item -ItemType Directory -Force -Path 'bench' | Out-Null
    & go @goArgs | Tee-Object -FilePath "bench/$Save.txt"
} else {
    & go @goArgs
}
exit $LASTEXITCODE
