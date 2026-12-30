# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Checks the licenses of the Go dependencies that end up in Robotelos's binaries.
#
#   pwsh scripts/dependency-licenses.ps1                       # check; exit 1 on a license not allowed
#   pwsh scripts/dependency-licenses.ps1 -Report report.csv    # also write package,url,license rows
#
# It needs go-licenses (go install github.com/google/go-licenses/v2@v2.0.1) on the
# PATH, or pass -GoLicenses with its path. Only a positive list of permissive
# licenses passes. A copyleft license (GPL, LGPL, AGPL, MPL, EPL), an unknown or
# missing license, or a license not on the list fails the check, so adding one is
# always a decision made in this file, with a reason.
#
# The npm packages of ui/ and sdk/control-api-ts/ are checked by
# ui/scripts/check-licenses.mjs against the same list, with one exception recorded in
# ADR 0008, decision 4. internal/architecture/npm_licenses_test.go keeps the lists equal.
#
# What neither covers: the npm packages of apps/console/frontend and site/, and
# container images. REUSE (`reuse lint`) checks the license marking of this repository's own
# files; it does not look at dependencies.
#
# go-licenses prints a warning for every package with assembly files. Those are
# filtered from the output, because they say nothing about licenses.

param(
    [string]$GoLicenses = 'go-licenses',
    [string]$Report = '',
    [switch]$IncludeNative
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot

# Permissive licenses only. CNCF's allowlist is wider (it also has MPL-2.0 and others);
# Robotelos keeps it narrow until a dependency needs more.
$allowed = 'Apache-2.0,BSD-2-Clause,BSD-3-Clause,ISC,MIT,0BSD,Unlicense,Zlib'

# Robotelos's own packages carry the project license. go-licenses audits the Go
# dependency graphs. Native system libraries such as libsoxr are tracked in the
# voice architecture and container documentation.
$targets = @(@{ Packages = './...'; Tags = '' })
if ($IncludeNative) {
    $consoleTags = 'console,desktop,production'
    if ($IsLinux) { $consoleTags += ',webkit2_41' }
    $targets += @{ Packages = './apps/console'; Tags = $consoleTags }
    $targets += @{ Packages = './voice/...'; Tags = 'voice_native' }
}
$self = 'github.com/robotelos/robotelos'

$noise = 'contains non-Go code|\.s\s*$|empty version, defaults to HEAD'
$failed = $false
$rows = @()

foreach ($target in $targets) {
    $originalGoFlags = $env:GOFLAGS
    Push-Location -LiteralPath $root
    try {
        if ($target.Tags) { $env:GOFLAGS = "$originalGoFlags -tags=$($target.Tags)".Trim() }
        $err = New-TemporaryFile
        # Windows PowerShell 5.1 turns a native program's stderr into an error under
        # 'Stop'; go-licenses writes warnings there, so relax it around the calls.
        $ErrorActionPreference = 'Continue'
        & $GoLicenses check $target.Packages --allowed_licenses $allowed --ignore $self 2> $err
        $code = $LASTEXITCODE
        if ($code -ne 0) {
            $failed = $true
            Write-Host "::error::License check failed for '$($target.Packages)' (tags '$($target.Tags)')."
            Get-Content -LiteralPath $err | Where-Object { $_ -notmatch $noise -and $_.Trim() } | ForEach-Object { Write-Host $_ }
        } else {
            Write-Host "'$($target.Packages)' (tags '$($target.Tags)'): all dependency licenses are on the allowed list ($allowed)"
        }

        if ($Report -or $env:GITHUB_STEP_SUMMARY) {
            $csv = & $GoLicenses report $target.Packages --ignore $self 2> $null
            $rows += @($csv | Where-Object { $_ })
        }
        Remove-Item -LiteralPath $err -Force
    } finally {
        $ErrorActionPreference = 'Stop'
        $env:GOFLAGS = $originalGoFlags
        Pop-Location
    }
}

if ($Report) {
    $rows | Sort-Object -Unique | Set-Content -LiteralPath $Report -Encoding utf8
    Write-Host "wrote $($rows.Count) rows to $Report"
}

if ($env:GITHUB_STEP_SUMMARY) {
    $counts = $rows | Sort-Object -Unique | ForEach-Object { ($_ -split ',')[-1] } | Group-Object | Sort-Object Count -Descending
    $lines = @('### Go dependency licenses', '', '| License | Packages |', '| --- | ---: |')
    foreach ($g in $counts) { $lines += "| $($g.Name) | $($g.Count) |" }
    $lines += ''
    $lines += "Allowed: $allowed"
    Add-Content -LiteralPath $env:GITHUB_STEP_SUMMARY -Value $lines
}

if ($failed) { exit 1 }
