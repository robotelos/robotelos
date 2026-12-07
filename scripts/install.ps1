# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Installs the robotelos CLI on Windows (amd64 or arm64) from a GitHub release. Works on Windows PowerShell 5.1 and
# PowerShell 7.
#
#   powershell -NoProfile -File install.ps1 [-Version 1.2.3 | 1.2.3-rc.1] [-Dir <directory>]
#
#   -Version  strict SemVer without a leading "v" (a pre-release such as 1.2.3-rc.1 only when given exactly).
#             Default: the latest release (the redirect of https://github.com/robotelos/robotelos/releases/latest);
#             a default that is not a plain vX.Y.Z is refused.
#   -Dir      target directory, default %LOCALAPPDATA%\robotelos\bin. Created if missing. Only robotelos.exe is written.
#
# What it does: downloads robotelos_<version>_windows_<arch>.zip, checksums.txt and checksums.txt.sigstore.json from the
# release, requires an exact checksum entry for the archive and a matching SHA-256, verifies the signature of
# checksums.txt with cosign when cosign is on PATH (without cosign it says so and continues: the checksum alone only
# proves that the archive matches checksums.txt, not who published it), extracts ONLY robotelos.exe, replaces the target
# file by a move from a temporary file in the same directory, and runs `robotelos.exe version`. It edits no profile and
# no registry; it prints a hint when the directory is not on PATH.
#
# TEST-ONLY: ROBOTELOS_INSTALL_BASE_URL. When set, it must be a file:// URL of a local tree with the layout of the
# release downloads (<base>v<version>/<file>, and <base>latest-location.txt in place of the GitHub redirect). It prints
# a loud WARNING. It does NOT skip the checksum or the signature check. Never set it in production.
#
# UNVERIFIED until a real run: the GitHub redirect, the downloads, and the real cosign output.

[CmdletBinding()]
param(
    [string]$Version = '',
    [string]$Dir = ''
)

$ErrorActionPreference = 'Stop'

$Script:Repo = 'robotelos/robotelos'
$Script:OidcIssuer = 'https://token.actions.githubusercontent.com'
# Identical to IDENTITY_REGEXP in scripts/release-smoke.sh (a test compares them).
$Script:IdentityRegexp = '^https://github.com/robotelos/robotelos/\.github/workflows/release\.yml@refs/(heads/main|tags/v.+)$'
# The same pattern as scripts/release-preflight.sh and release-smoke.sh (strict SemVer, no build metadata).
$Script:SemVerRegexp = '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-((0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*)(\.(0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*))*))?$'

function Fail([string]$Message) {
    throw $Message
}

# The one place that reads the tag of the "latest" redirect. Accepts only .../releases/tag/vX.Y.Z (no suffix).
function Get-VersionFromLocation([string]$Location) {
    $re = '^https://github\.com/robotelos/robotelos/releases/tag/v((0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*))$'
    if ($Location -cmatch $re) { return $Matches[1] }
    if ($Location -cmatch '/releases/tag/v[^/]*-') {
        Fail "the latest release '$Location' is a pre-release (it has a '-' suffix); pass -Version to install it exactly"
    }
    Fail "the latest release location '$Location' is not a strict .../releases/tag/vX.Y.Z; pass -Version"
}

function Get-InstallArchitecture([string]$ArchW6432, [string]$Arch) {
    $value = if ($ArchW6432) { $ArchW6432 } else { $Arch }
    switch -CaseSensitive ($value.ToUpperInvariant()) {
        'AMD64' { return 'amd64' }
        'ARM64' { return 'arm64' }
        default { Fail "unsupported architecture '$value': only AMD64 and ARM64 are released" }
    }
}

# Returns the local file system root of a file:// URL for the test-only override, or $null when it is not set.
function Get-TestBase {
    $raw = $env:ROBOTELOS_INSTALL_BASE_URL
    if (-not $raw) { return $null }
    if ($raw -notmatch '^file://') { Fail "ROBOTELOS_INSTALL_BASE_URL must be a file:// URL (test-only), got '$raw'" }
    $uri = New-Object System.Uri($raw)
    Write-Host "WARNING: ROBOTELOS_INSTALL_BASE_URL is set: installing from '$raw' (TEST ONLY). Checksum and signature checks still apply."
    return $uri.LocalPath
}

function Get-LatestLocation([string]$TestBase) {
    if ($TestBase) {
        $f = Join-Path $TestBase 'latest-location.txt'
        if (-not (Test-Path -LiteralPath $f)) { Fail "no latest-location.txt in the test base '$TestBase'" }
        return (Get-Content -LiteralPath $f -Raw).Trim()
    }
    $req = [System.Net.HttpWebRequest]::Create("https://github.com/$Script:Repo/releases/latest")
    $req.AllowAutoRedirect = $false
    $req.UserAgent = 'robotelos-install.ps1'
    $resp = $null
    try {
        $resp = $req.GetResponse()
        $loc = $resp.Headers['Location']
    }
    catch [System.Net.WebException] {
        if ($_.Exception.Response) { $loc = $_.Exception.Response.Headers['Location'] }
        if (-not $loc) { Fail "could not read the latest release: $($_.Exception.Message)" }
    }
    finally { if ($resp) { $resp.Close() } }
    if (-not $loc) { Fail 'the latest release URL did not redirect to a tag' }
    return [string]$loc
}

function Get-ReleaseFile([string]$TestBase, [string]$Version, [string]$Name, [string]$OutFile) {
    if ($TestBase) {
        $src = Join-Path (Join-Path $TestBase "v$Version") $Name
        if (-not (Test-Path -LiteralPath $src)) { Fail "release file not found: $src" }
        Copy-Item -LiteralPath $src -Destination $OutFile
        return
    }
    $url = "https://github.com/$Script:Repo/releases/download/v$Version/$Name"
    try { Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $OutFile }
    catch { Fail "download of $url failed: $($_.Exception.Message)" }
}

# The checksum of exactly $Name in checksums.txt ("<64 hex>  <name>", name may start with '*'). Never a substring match.
function Get-ExpectedChecksum([string]$ChecksumsFile, [string]$Name) {
    $found = @()
    foreach ($line in (Get-Content -LiteralPath $ChecksumsFile)) {
        if ($line -match '^([0-9a-fA-F]{64}) [ *](.+?)\s*$' -and $Matches[2] -ceq $Name) { $found += $Matches[1] }
    }
    if ($found.Count -eq 0) { Fail "checksums.txt has no checksum entry for $Name" }
    if ($found.Count -gt 1) { Fail "checksums.txt has $($found.Count) checksum entries for $Name" }
    return $found[0]
}

function Test-EntryName([string]$Name) {
    if (-not $Name -or $Name.Contains('\') -or $Name.Contains(':') -or $Name.StartsWith('/')) { return $false }
    $parts = $Name.Split('/')
    for ($i = 0; $i -lt $parts.Count; $i++) {
        $p = $parts[$i]
        if ($p -eq '' -and $i -eq $parts.Count - 1) { continue }   # a directory entry ends with '/'
        if ($p -eq '' -or $p -eq '.' -or $p -eq '..') { return $false }
    }
    return $true
}

# Validates every entry of the archive and writes ONLY robotelos.exe to $DestFile. Expected entries: robotelos.exe,
# LICENSE and third-party/** (the layout of .goreleaser.yaml); anything else refuses the whole archive.
function Expand-RobotelosExe([string]$ZipPath, [string]$DestFile) {
    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    try { $zip = [System.IO.Compression.ZipFile]::OpenRead($ZipPath) }
    catch { Fail "the archive is not a readable zip: $($_.Exception.Message)" }
    try {
        $exe = $null
        foreach ($e in $zip.Entries) {
            $n = $e.FullName
            if (-not (Test-EntryName $n)) { Fail "the archive holds an unsafe entry name '$n'; refusing it" }
            if ($n -ceq 'robotelos.exe') {
                if ($exe) { Fail "the archive holds robotelos.exe twice; refusing it" }
                $exe = $e
            }
            elseif ($n -cne 'LICENSE' -and -not $n.StartsWith('third-party/', [System.StringComparison]::Ordinal)) {
                Fail "the archive holds an unexpected entry '$n'; refusing it"
            }
        }
        if (-not $exe) { Fail 'the archive does not hold robotelos.exe' }
        $in = $exe.Open()
        try {
            $out = [System.IO.File]::Open($DestFile, [System.IO.FileMode]::CreateNew, [System.IO.FileAccess]::Write)
            try { $in.CopyTo($out) } finally { $out.Dispose() }
        }
        finally { $in.Dispose() }
    }
    finally { $zip.Dispose() }
}

function Test-OnPath([string]$Directory) {
    $want = [System.IO.Path]::GetFullPath($Directory).TrimEnd('\')
    foreach ($p in ($env:PATH -split ';')) {
        if (-not $p) { continue }
        try { if ([System.IO.Path]::GetFullPath($p).TrimEnd('\') -ieq $want) { return $true } } catch { }
    }
    return $false
}

function Install-Robotelos([string]$Version, [string]$Dir) {
    $testBase = Get-TestBase
    if (-not $Version) {
        $Version = Get-VersionFromLocation (Get-LatestLocation $testBase)
        Write-Host "install: latest release is $Version"
    }
    if ($Version -cnotmatch $Script:SemVerRegexp) { Fail "-Version '$Version' is not strict SemVer (X.Y.Z or X.Y.Z-rc.N, no leading v)" }
    $arch = Get-InstallArchitecture $env:PROCESSOR_ARCHITEW6432 $env:PROCESSOR_ARCHITECTURE
    if (-not $Dir) {
        if (-not $env:LOCALAPPDATA) { Fail 'LOCALAPPDATA is not set; pass -Dir' }
        $Dir = Join-Path $env:LOCALAPPDATA 'robotelos\bin'
    }
    $archive = "robotelos_${Version}_windows_$arch.zip"
    $tmp = Join-Path ([System.IO.Path]::GetTempPath()) ('robotelos-install-' + [guid]::NewGuid().ToString('N'))
    $staged = $null
    New-Item -ItemType Directory -Path $tmp | Out-Null
    try {
        foreach ($f in @($archive, 'checksums.txt', 'checksums.txt.sigstore.json')) {
            Write-Host "install: downloading $f"
            Get-ReleaseFile $testBase $Version $f (Join-Path $tmp $f)
        }
        # 1. checksum: exact name match, SHA-256
        $want = Get-ExpectedChecksum (Join-Path $tmp 'checksums.txt') $archive
        $got = (Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $tmp $archive)).Hash
        if ($got -ine $want) { Fail "checksum mismatch for ${archive}: checksums.txt says $want, the download is $got" }
        Write-Host "install: checksum ok ($archive)"
        # 2. signature of checksums.txt
        if (Get-Command cosign -ErrorAction SilentlyContinue) {
            Push-Location $tmp
            try {
                & cosign verify-blob --bundle checksums.txt.sigstore.json --certificate-oidc-issuer $Script:OidcIssuer --certificate-identity-regexp $Script:IdentityRegexp checksums.txt
                $code = $LASTEXITCODE
            }
            finally { Pop-Location }
            if ($code -ne 0) { Fail "cosign verify-blob of checksums.txt failed (exit $code); nothing installed" }
            Write-Host 'install: cosign signature ok'
        }
        else {
            Write-Host 'WARNING: cosign was not found on PATH: signature verification was SKIPPED. The checksum proves only that the archive matches checksums.txt, not who published it. Install cosign and run again for full verification.'
        }
        # 3. extract only robotelos.exe next to the target, then move it into place
        if (-not (Test-Path -LiteralPath $Dir)) { New-Item -ItemType Directory -Path $Dir -Force | Out-Null }
        $final = Join-Path $Dir 'robotelos.exe'
        $staged = Join-Path $Dir ('.robotelos.exe.' + [guid]::NewGuid().ToString('N') + '.tmp')
        Expand-RobotelosExe (Join-Path $tmp $archive) $staged
        try { Move-Item -LiteralPath $staged -Destination $final -Force }
        catch { Fail "could not replace $final ($($_.Exception.Message)). Is robotelos.exe running? Close it and run again; the old file is unchanged." }
        $staged = $null
        Write-Host "install: installed $final"
        if (-not (Test-OnPath $Dir)) {
            Write-Host "install: $Dir is not on your PATH. To use it in this session: `$env:PATH += ';$Dir'. To keep it, add it to your user PATH in Settings (this script changes no profile or registry)."
        }
        & $final version
        if ($LASTEXITCODE -ne 0) { Fail "$final version exited with $LASTEXITCODE" }
    }
    finally {
        if ($staged -and (Test-Path -LiteralPath $staged)) { Remove-Item -LiteralPath $staged -Force -ErrorAction SilentlyContinue }
        Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
    }
}

function Main([string]$Version, [string]$Dir) {
    try {
        [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
        Install-Robotelos $Version $Dir
    }
    catch {
        [Console]::Error.WriteLine("install: error: $($_.Exception.Message)")
        # Run as a file (-File) the exit code is the result. Run in the caller's session (irm | iex, or the scriptblock
        # form the README documents) `exit` would end the user's PowerShell window and hide this message.
        if ($PSCommandPath) { exit 1 }
        $global:LASTEXITCODE = 1
        return
    }
}

if ($MyInvocation.InvocationName -ne '.') { Main $Version $Dir }
