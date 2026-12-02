# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Checks, or with -Fix adds, the SPDX license header on Go and proto sources.
#
#   pwsh scripts/license-headers.ps1         # report files missing a header; exit 1 if any
#   pwsh scripts/license-headers.ps1 -Fix    # insert the header where it is missing
#
# Generated code (*.pb.go, *_grpc.pb.go, *.pb.gw.go) and vendored code are skipped. Generated
# files are covered by REUSE.toml instead, and generated code must not be hand-edited.

param([switch]$Fix)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$headerLines = Get-Content -LiteralPath (Join-Path $PSScriptRoot 'license-header.txt')
$commented = @($headerLines | ForEach-Object { if ($_ -eq '') { '//' } else { "// $_" } }) + ''

$files = Get-ChildItem -LiteralPath $root -Recurse -File |
    Where-Object {
        $rel = $_.FullName.Substring($root.Length + 1)
        $_.Extension -in '.go', '.proto' -and
        $rel -notmatch '(^|[\\/])(vendor|\.git)[\\/]' -and
        $_.Name -notmatch '\.pb\.go$' -and
        $_.Name -notmatch '_grpc\.pb\.go$' -and
        $_.Name -notmatch '\.pb\.gw\.go$'
    }

$missing = @()
foreach ($file in $files) {
    $head = Get-Content -LiteralPath $file.FullName -TotalCount 15
    # The marker is split so that REUSE does not parse this script's own text as a license tag.
    if (-not ($head -match ('SPDX-License' + '-Identifier:'))) {
        $missing += $file
    }
}

if (-not $Fix) {
    $missing | ForEach-Object { $_.FullName.Substring($root.Length + 1) }
    Write-Host ("{0} of {1} source files lack an SPDX header." -f $missing.Count, $files.Count)
    if ($missing.Count -gt 0) { exit 1 }
    exit 0
}

foreach ($file in $missing) {
    $text = [System.IO.File]::ReadAllText($file.FullName)
    $newline = if ($text.Contains("`r`n")) { "`r`n" } else { "`n" }
    $block = ($commented -join $newline) + $newline
    [System.IO.File]::WriteAllText($file.FullName, $block + $text, [System.Text.UTF8Encoding]::new($false))
    Write-Host ("header added: {0}" -f $file.FullName.Substring($root.Length + 1))
}
Write-Host ("{0} file(s) updated." -f $missing.Count)
