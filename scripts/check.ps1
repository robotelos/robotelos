# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

param(
    [ValidateSet('build', 'test', 'vet', 'lint', 'fmt', 'check')]
    [string]$Target = 'check',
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

$commands = if ($Target -eq 'check') { @('fmt', 'build', 'test', 'vet', 'lint') } else { @($Target) }
foreach ($command in $commands) {
    if ($command -eq 'fmt') {
        # Tracked Go files only, like make fmt-check; the gofmt that sits next to the go.exe in use.
        Write-Host '== gofmt -s -l (tracked files) =='
        $goDir = Split-Path -Parent $Go
        $gofmt = if ($goDir) { Join-Path $goDir 'gofmt.exe' } else { $null }
        if (-not $gofmt -or -not (Test-Path $gofmt)) {
            $gofmt = (Get-Command gofmt -ErrorAction Stop).Source
        }
        $files = @(git ls-files '*.go' | Where-Object { $_ -and (Test-Path -LiteralPath $_) })
        $unformatted = @()
        $failed = $false
        for ($i = 0; $i -lt $files.Count; $i += 200) {
            $chunk = $files[$i..([Math]::Min($i + 199, $files.Count - 1))]
            $unformatted += @(& $gofmt -s -l @chunk)
            if ($LASTEXITCODE -ne 0) {
                $failed = $true
            }
        }
        if ($failed) {
            throw "gofmt failed (parse error or other error); unformatted so far: $($unformatted -join ', ')"
        }
        if ($unformatted.Count -gt 0) {
            throw ("gofmt -s: the files below need formatting`n" + ($unformatted -join "`n"))
        }
        $global:LASTEXITCODE = 0
    } elseif ($command -eq 'lint') {
        $lint = Get-Command golangci-lint -ErrorAction SilentlyContinue
        if (-not $lint) {
            throw 'golangci-lint was not found on PATH. Install it (see the repository docs) or run with -Target vet.'
        }
        Write-Host '== golangci-lint run ./... =='
        & $lint.Source run ./...
    } else {
        Write-Host "== go $command ./... =="
        & $Go $command ./...
        if ($LASTEXITCODE -ne 0) {
            throw "$command failed with exit code $LASTEXITCODE"
        }
        # The tag devtools brings in the sandbox of the local stack; the release run above never compiled those files.
        Write-Host "== go $command -tags devtools ./... =="
        & $Go $command -tags devtools ./...
    }
    if ($LASTEXITCODE -ne 0) {
        throw "$command failed with exit code $LASTEXITCODE"
    }
}
