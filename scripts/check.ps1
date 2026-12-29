# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

param(
    [ValidateSet('build', 'binaries', 'test', 'vet', 'lint', 'fmt', 'check')]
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

$commands = if ($Target -eq 'check') { @('fmt', 'build', 'binaries', 'test', 'vet', 'lint') } else { @($Target) }
foreach ($command in $commands) {
    if ($command -eq 'binaries') {
        # The ten binaries of make binaries into dist/, stamped like make binaries: the values come from the same program
        # (scripts/buildversion), so the rule of ADR 0037 exists once. Make's binary-% is the twin of this loop.
        Write-Host '== go build cmd/* into dist/ with the computed version =='
        $fields = @{}
        foreach ($key in 'VERSION', 'COMMIT', 'TREE_STATE', 'DATE') {
            $value = & $Go run ./scripts/buildversion --field $key
            if ($LASTEXITCODE -ne 0) {
                throw "buildversion --field $key failed with exit code $LASTEXITCODE"
            }
            $fields[$key] = ($value | Out-String).Trim()
        }
        $pkg = 'github.com/robotelos/robotelos/internal/version'
        $ldflags = "-X $pkg.Version=$($fields['VERSION']) -X $pkg.Commit=$($fields['COMMIT']) -X $pkg.TreeState=$($fields['TREE_STATE']) -X $pkg.Date=$($fields['DATE'])"
        $exe = if ($IsWindows -or $env:OS -eq 'Windows_NT') { '.exe' } else { '' }
        foreach ($name in 'robotelos', 'robotelos-control-plane', 'robotelos-data-plane', 'robotelos-fleet-agent', 'robotelos-operator', 'robotelos-mcp-server', 'robotelos-arc', 'robotelos-chat', 'robotelos-mcpmock', 'robotelos-participation', 'robotelos-ims-as') {
            & $Go build -mod=readonly -trimpath -ldflags $ldflags -o "dist/$name$exe" "./cmd/$name"
            if ($LASTEXITCODE -ne 0) {
                throw "go build of $name failed with exit code $LASTEXITCODE"
            }
        }
    } elseif ($command -eq 'fmt') {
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
        if ($command -eq 'vet' -and $LASTEXITCODE -eq 0) {
            # The calls of the IMS lab have the tag imslab and need Linux.
            Write-Host '== go vet -tags imslab ./ims/lab/... (GOOS=linux) =='
            $before = $env:GOOS, $env:CGO_ENABLED
            $env:GOOS, $env:CGO_ENABLED = 'linux', '0'
            try { & $Go vet -tags imslab ./ims/lab/... } finally { $env:GOOS, $env:CGO_ENABLED = $before }
            # The opt-in journey test of dev up has the tag devupjourney; it is compiled here and never run.
            # A failure of the vet above must not be overwritten by this one.
            if ($LASTEXITCODE -eq 0) {
                Write-Host '== go vet -tags devupjourney ./cli/journey/... =='
                & $Go vet -tags devupjourney ./cli/journey/...
            }
        }
    }
    if ($LASTEXITCODE -ne 0) {
        throw "$command failed with exit code $LASTEXITCODE"
    }
}
