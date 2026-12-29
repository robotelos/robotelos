# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Installs the robotelos CLI on Windows (amd64 or arm64) from a GitHub release. Works on Windows PowerShell 5.1 and
# PowerShell 7.
#
#   powershell -NoProfile -File install.ps1 [-Version 1.2.3 | 1.2.3-rc.1] [-Dir <directory>] [-Tools]
#
#   -Version  strict SemVer without a leading "v" (a pre-release such as 1.2.3-rc.1 only when given exactly).
#             Default: the latest release (the redirect of https://github.com/robotelos/robotelos/releases/latest);
#             a default that is not a plain vX.Y.Z is refused.
#   -Dir      target directory, default %LOCALAPPDATA%\robotelos\bin. Created if missing. Only robotelos.exe is written
#             (with -Tools also robotelos-arc.exe, robotelos-chat.exe and robotelos-mcpmock.exe).
#   -Tools    also install robotelos-arc.exe, robotelos-chat.exe and robotelos-mcpmock.exe from
#             robotelos-tools_<version>_windows_<arch>.zip.
#             With it cosign is REQUIRED: without cosign on PATH nothing is downloaded or written.
#
# What it does: downloads robotelos_<version>_windows_<arch>.zip (with -Tools also the tools archive), checksums.txt and
# checksums.txt.sigstore.json from the release, requires an exact checksum entry for each archive and a matching
# SHA-256, verifies the signature of checksums.txt with cosign when cosign is on PATH (without cosign and without -Tools
# it says so and continues: the checksum alone only proves that the archive matches checksums.txt, not who published
# it), validates every entry of every archive and extracts ONLY the executables into a temporary directory, all before
# the target directory is touched. Then it stages the executables in the target directory, refuses when an existing one
# cannot be replaced (for example because it is running) or is a link, replaces the old ones with the new ones
# ([IO.File]::Replace keeps the old one as a backup, the target is never missing) and rolls all of them back on any
# failure. It runs `robotelos.exe version` (with -Tools also `--version` of robotelos-arc.exe,
# robotelos-chat.exe and robotelos-mcpmock.exe; a failing check with -Tools rolls all four back to the previous files). It edits no profile and no registry; it prints a hint when the directory is not on PATH.
#
# TEST-ONLY: ROBOTELOS_INSTALL_BASE_URL. When set, it must be a file:// URL of a local tree with the layout of the
# release downloads (<base>v<version>/<file>, and <base>latest-location.txt in place of the GitHub redirect). It prints
# a loud WARNING. It does NOT skip the checksum or the signature check. Never set it in production.
#
# UNVERIFIED until a real run: the GitHub redirect, the downloads, and the real cosign output.

[CmdletBinding()]
param(
    [string]$Version = '',
    [string]$Dir = '',
    [switch]$Tools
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

# Requires the exact checksums.txt entry of $Name to match the SHA-256 of $Tmp\$Name.
function Assert-Checksum([string]$Tmp, [string]$Name) {
    $want = Get-ExpectedChecksum (Join-Path $Tmp 'checksums.txt') $Name
    $got = (Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $Tmp $Name)).Hash
    if ($got -ine $want) { Fail "checksum mismatch for ${Name}: checksums.txt says $want, the download is $got" }
    Write-Host "install: checksum ok ($Name)"
}

# With -Tools the signature is required: cosign is resolved once, before any download, to the absolute path of a
# program (an alias or a function named cosign does not count). It runs inside the temporary directory.
function Resolve-Cosign {
    $cmd = @(Get-Command cosign -CommandType Application -ErrorAction SilentlyContinue)
    if ($cmd.Count -eq 0) {
        Fail '-Tools needs cosign on PATH to verify the signature of the release (https://docs.sigstore.dev/cosign/system_config/installation/); nothing was downloaded or written'
    }
    $path = [string]$cmd[0].Source
    if (-not $path -or -not [System.IO.Path]::IsPathRooted($path) -or [System.IO.Path]::GetFullPath($path) -ne $path -or
        -not (Test-Path -LiteralPath $path -PathType Leaf)) {
        Fail "cosign resolves to '$path', not to the absolute path of a program; nothing was downloaded or written"
    }
    return $path
}

# Validates every entry of the archive and writes ONLY the $Names executables into $OutDir. Expected entries: the
# $Names, LICENSE and third-party/** (the layout of .goreleaser.yaml); anything else refuses the whole archive.
function Expand-Executables([string]$ZipPath, [string[]]$Names, [string]$OutDir) {
    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $label = Split-Path -Leaf $ZipPath
    try { $zip = [System.IO.Compression.ZipFile]::OpenRead($ZipPath) }
    catch { Fail "the archive $label is not a readable zip: $($_.Exception.Message)" }
    try {
        $found = @{}
        foreach ($e in $zip.Entries) {
            $n = $e.FullName
            if (-not (Test-EntryName $n)) { Fail "the archive $label holds an unsafe entry name '$n'; refusing it" }
            if ($Names -ccontains $n) {
                if ($found.ContainsKey($n)) { Fail "the archive $label holds $n twice; refusing it" }
                $found[$n] = $e
            }
            elseif ($n -cne 'LICENSE' -and -not $n.StartsWith('third-party/', [System.StringComparison]::Ordinal)) {
                Fail "the archive $label holds an unexpected entry '$n'; refusing it"
            }
        }
        foreach ($n in $Names) { if (-not $found.ContainsKey($n)) { Fail "the archive $label does not hold $n" } }
        foreach ($n in $Names) {
            $in = $found[$n].Open()
            try {
                $out = [System.IO.File]::Open((Join-Path $OutDir $n), [System.IO.FileMode]::CreateNew, [System.IO.FileAccess]::Write)
                try { $in.CopyTo($out) } finally { $out.Dispose() }
            }
            finally { $in.Dispose() }
        }
    }
    finally { $zip.Dispose() }
}

# 'absent', 'link' (any reparse point, also a dangling symlink or a junction), 'directory' or 'file'. Does not follow
# a link. Any error other than "not found" (for example access denied) throws: the target is then not touched.
function Get-TargetKind([string]$Path) {
    try { $a = [System.IO.File]::GetAttributes($Path) }
    catch [System.IO.FileNotFoundException], [System.IO.DirectoryNotFoundException] { return 'absent' }
    if (($a -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) { return 'link' }
    if (($a -band [System.IO.FileAttributes]::Directory) -ne 0) { return 'directory' }
    return 'file'
}

# The install transaction. Each target: @{ Name; Src; Final; Staged; Backup; AbsentBefore }.
# Install-Targets checks every target and records whether it was absent, all before anything is written; stages every
# new file in $Dir; then per target replaces an existing file with [IO.File]::Replace (the old one becomes Backup, the
# target is never missing) or moves the new file to an absent target. A failure throws; the caller's finally calls
# Undo-Targets while the transaction is open.
function Install-Targets([object[]]$Targets, [string]$Dir) {
    foreach ($t in $Targets) {
        $kind = Get-TargetKind $t.Final
        # A link is refused: Replace and a roll back would not keep it a link (UNVERIFIED for file symlinks, so refused).
        if ($kind -eq 'link') { Fail "$($t.Final) is a link (a reparse point); remove it or choose another -Dir. Nothing was written." }
        if ($kind -eq 'directory') { Fail "$($t.Final) is a directory; remove it or choose another -Dir" }
        $t.AbsentBefore = ($kind -eq 'absent')
        if ($kind -eq 'file') {
            try { $fs = [System.IO.File]::Open($t.Final, [System.IO.FileMode]::Open, [System.IO.FileAccess]::ReadWrite, [System.IO.FileShare]::None); $fs.Dispose() }
            catch { Fail "could not replace $($t.Final) ($($_.Exception.Message)). Is $($t.Name) running? Close it and run again; the old files are unchanged." }
        }
    }
    foreach ($t in $Targets) {
        $id = [guid]::NewGuid().ToString('N')
        $t.Staged = Join-Path $Dir ".$($t.Name).$id.tmp"
        $t.Backup = Join-Path $Dir ".$($t.Name).$id.bak"
        Copy-Item -LiteralPath $t.Src -Destination $t.Staged
    }
    foreach ($t in $Targets) {
        try {
            if ($t.AbsentBefore) { [System.IO.File]::Move($t.Staged, $t.Final) }
            else { [System.IO.File]::Replace($t.Staged, $t.Final, $t.Backup) }
            $t.Staged = $null
        }
        catch { Fail "could not replace $($t.Final) ($($_.Exception.Message)). Is $($t.Name) running? Close it and run again." }
    }
}

# Decides by the files on disk, not by flags (an interrupt or a partial Replace leaves no reliable flag): a backup that
# exists is put back over the target (or moved back when the target is missing); a target that was absent before the
# install is removed. A target without a backup that existed before is not touched. A backup is never deleted without
# being restored: one that cannot be put back is kept and named.
function Undo-Targets([object[]]$Targets) {
    $ok = $true
    foreach ($t in $Targets) {
        try {
            if ($t.Backup -and [System.IO.File]::Exists($t.Backup)) {
                # [NullString]::Value: a plain $null reaches a .NET string parameter as '' and Replace refuses it.
                if ([System.IO.File]::Exists($t.Final)) { [System.IO.File]::Replace($t.Backup, $t.Final, [NullString]::Value) }
                else { [System.IO.File]::Move($t.Backup, $t.Final) }
            }
            elseif ($t.AbsentBefore -and [System.IO.File]::Exists($t.Final)) { [System.IO.File]::Delete($t.Final) }
        }
        catch {
            $ok = $false
            [Console]::Error.WriteLine("install: error: could not restore $($t.Final) ($($_.Exception.Message)); the previous file is kept as $($t.Backup)")
        }
    }
    if ($ok) { [Console]::Error.WriteLine('install: rolled back: the target directory holds the previous files again') }
    else { [Console]::Error.WriteLine('install: error: the roll back was incomplete, see the messages above') }
}

# Keeps the new files: removes every backup that exists. The caller sets $txOpen = $false first, so an undo never
# reverts a committed install.
function Complete-Targets([object[]]$Targets) {
    foreach ($t in $Targets) {
        if ($t.Backup -and [System.IO.File]::Exists($t.Backup)) {
            try { [System.IO.File]::Delete($t.Backup) }
            catch { Write-Host "install: NOTICE: could not remove the backup $($t.Backup): $($_.Exception.Message)" }
        }
    }
}

function Test-OnPath([string]$Directory) {
    $want = [System.IO.Path]::GetFullPath($Directory).TrimEnd('\')
    foreach ($p in ($env:PATH -split ';')) {
        if (-not $p) { continue }
        try { if ([System.IO.Path]::GetFullPath($p).TrimEnd('\') -ieq $want) { return $true } } catch { }
    }
    return $false
}

function Install-Robotelos([string]$Version, [string]$Dir, [bool]$Tools = $false) {
    $testBase = Get-TestBase
    $cosignPath = $null
    if ($Tools) { $cosignPath = Resolve-Cosign }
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
    $toolsArchive = "robotelos-tools_${Version}_windows_$arch.zip"
    $tmp = Join-Path ([System.IO.Path]::GetTempPath()) ('robotelos-install-' + [guid]::NewGuid().ToString('N'))
    $targets = @()
    $txOpen = $false
    New-Item -ItemType Directory -Path $tmp | Out-Null
    try {
        foreach ($f in @($archive, 'checksums.txt', 'checksums.txt.sigstore.json')) {
            Write-Host "install: downloading $f"
            Get-ReleaseFile $testBase $Version $f (Join-Path $tmp $f)
        }
        if ($Tools) {
            Write-Host "install: downloading $toolsArchive"
            try { Get-ReleaseFile $testBase $Version $toolsArchive (Join-Path $tmp $toolsArchive) }
            catch { Fail "the release v$Version has no tools archive $toolsArchive ($($_.Exception.Message)); nothing was installed" }
        }
        # 1. checksum: exact name match, SHA-256, every archive
        Assert-Checksum $tmp $archive
        if ($Tools) { Assert-Checksum $tmp $toolsArchive }
        # 2. signature of checksums.txt (it covers every archive)
        if ($cosignPath) {
            Push-Location $tmp
            try {
                & $cosignPath verify-blob --bundle checksums.txt.sigstore.json --certificate-oidc-issuer $Script:OidcIssuer --certificate-identity-regexp $Script:IdentityRegexp checksums.txt
                $code = $LASTEXITCODE
            }
            finally { Pop-Location }
            if ($code -ne 0) { Fail "cosign verify-blob of checksums.txt failed (exit $code); nothing installed" }
            Write-Host 'install: cosign signature ok'
        }
        elseif (Get-Command cosign -ErrorAction SilentlyContinue) {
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
        # 3. validate every archive and extract only the executables into the temporary directory
        $x = Join-Path $tmp 'x'
        New-Item -ItemType Directory -Path $x | Out-Null
        Expand-Executables (Join-Path $tmp $archive) @('robotelos.exe') $x
        $names = @('robotelos.exe')
        if ($Tools) {
            Expand-Executables (Join-Path $tmp $toolsArchive) @('robotelos-arc.exe', 'robotelos-chat.exe', 'robotelos-mcpmock.exe') $x
            $names += @('robotelos-arc.exe', 'robotelos-chat.exe', 'robotelos-mcpmock.exe')
        }
        # 4. only now touch the target directory: stage, move the old files aside, rename the new ones into place
        if (-not (Test-Path -LiteralPath $Dir)) { New-Item -ItemType Directory -Path $Dir -Force | Out-Null }
        $Dir = (Resolve-Path -LiteralPath $Dir).ProviderPath
        foreach ($n in $names) {
            $targets += @{ Name = $n; Src = (Join-Path $x $n); Final = (Join-Path $Dir $n); Staged = $null; Backup = $null; AbsentBefore = $false }
        }
        $txOpen = $true
        Install-Targets $targets $Dir
        # Without -Tools a failing `robotelos.exe version` keeps the new file, as before. With -Tools the four checks run
        # inside the transaction: any failure rolls all four back to the previous files.
        if (-not $Tools) { $txOpen = $false; Complete-Targets $targets }
        foreach ($t in $targets) { Write-Host "install: installed $($t.Final)" }
        if (-not (Test-OnPath $Dir)) {
            Write-Host "install: $Dir is not on your PATH. To use it in this session: `$env:PATH += ';$Dir'. To keep it, add it to your user PATH in Settings (this script changes no profile or registry)."
        }
        $final = Join-Path $Dir 'robotelos.exe'
        & $final version
        if ($LASTEXITCODE -ne 0) { Fail "$final version exited with $LASTEXITCODE" }
        if ($Tools) {
            foreach ($n in @('robotelos-arc.exe', 'robotelos-chat.exe', 'robotelos-mcpmock.exe')) {
                $tool = Join-Path $Dir $n
                & $tool --version
                if ($LASTEXITCODE -ne 0) { Fail "$tool --version exited with $LASTEXITCODE" }
            }
            $txOpen = $false
            Complete-Targets $targets
        }
    }
    finally {
        if ($txOpen) { Undo-Targets $targets }
        foreach ($t in $targets) {
            if ($t.Staged -and (Test-Path -LiteralPath $t.Staged)) { Remove-Item -LiteralPath $t.Staged -Force -ErrorAction SilentlyContinue }
        }
        Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
    }
}

function Main([string]$Version, [string]$Dir, [bool]$Tools = $false) {
    try {
        [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
        Install-Robotelos $Version $Dir $Tools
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

if ($MyInvocation.InvocationName -ne '.') { Main $Version $Dir $Tools.IsPresent }
