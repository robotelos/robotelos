# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Tests of scripts/install.ps1 (the Windows installer). A plain PowerShell script: no Pester needed (it runs on
# Windows PowerShell 5.1 and on PowerShell 7). Run: powershell -NoProfile -File scripts/install_test.ps1
#
# How it works, and why there is no -Run hook: the script under test runs as a CHILD process, so its exit code and its
# output are the ones a user sees. The "release" is a file:// tree built here (the test-only
# ROBOTELOS_INSTALL_BASE_URL override of install.ps1). The fake robotelos.exe is a tiny Go program built with the
# local toolchain (`go build`), so the installer really runs `<dir>\robotelos.exe version`. cosign is a fake
# cosign.exe on PATH that records its arguments. Needs: go on PATH.
# UNVERIFIED here: the real network, the real GitHub redirect, a real cosign, a really running robotelos.exe.

$ErrorActionPreference = 'Stop'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$installScript = Join-Path $here 'install.ps1'
$smokeScript = Join-Path $here 'release-smoke.sh'
$psExe = (Get-Process -Id $PID).Path
Add-Type -AssemblyName System.IO.Compression
Add-Type -AssemblyName System.IO.Compression.FileSystem

$script:failures = 0
$script:passes = 0
$work = Join-Path ([IO.Path]::GetTempPath()) ('robotelos-install-test-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $work | Out-Null

function Check([string]$Name, [bool]$Condition, [string]$Detail = '') {
    if ($Condition) { $script:passes++; Write-Host "  ok   $Name" }
    else { $script:failures++; Write-Host "  FAIL $Name $Detail" -ForegroundColor Red }
}

# --- fixtures ---------------------------------------------------------------------------------------------------
$marker = 'fake-robotelos-binary'
$goSrc = Join-Path $work 'fake.go'
Set-Content -Path $goSrc -Encoding ASCII -Value @"
package main

import "fmt"

func main() { fmt.Println("robotelos 9.9.9 (commit abc1234, built $marker)") }
"@
$fakeExe = Join-Path $work 'fake-robotelos.exe'
& go build -o $fakeExe $goSrc
if ($LASTEXITCODE -ne 0) { throw 'go build of the fake robotelos.exe failed' }

# A fake cosign: records its arguments in %COSIGN_LOG% and exits with %COSIGN_EXIT%.
$cosignDir = Join-Path $work 'cosign-bin'
New-Item -ItemType Directory -Path $cosignDir | Out-Null
# It is a Go exe, not a .cmd: cmd.exe would parse the "|" of the identity regexp as a pipe.
$cosignSrc = Join-Path $work 'cosign.go'
Set-Content -Path $cosignSrc -Encoding ASCII -Value @'
package main

import (
	"os"
	"strconv"
	"strings"
)

func main() {
	if p := os.Getenv("COSIGN_LOG"); p != "" {
		_ = os.WriteFile(p, []byte(strings.Join(os.Args[1:], " ")+"\n"), 0o600)
	}
	if s := os.Getenv("COSIGN_EXIT"); s != "" {
		n, _ := strconv.Atoi(s)
		os.Exit(n)
	}
}
'@
& go build -o (Join-Path $cosignDir 'cosign.exe') $cosignSrc
if ($LASTEXITCODE -ne 0) { throw 'go build of the fake cosign.exe failed' }
# A PATH without any cosign: Windows system directories only.
$bareDirs = "$env:SystemRoot\System32;$env:SystemRoot;$env:SystemRoot\System32\WindowsPowerShell\v1.0"

function New-Zip([string]$Path, $Entries) {
    # $Entries: ordered list of @{ Name = '...'; File = '<source file>' } or @{ Name; Text }
    $fs = [IO.File]::Create($Path)
    $zip = New-Object IO.Compression.ZipArchive($fs, [IO.Compression.ZipArchiveMode]::Create)
    foreach ($e in $Entries) {
        $entry = $zip.CreateEntry($e.Name)
        $s = $entry.Open()
        if ($e.ContainsKey('File')) { $b = [IO.File]::ReadAllBytes($e.File) } else { $b = [Text.Encoding]::ASCII.GetBytes([string]$e.Text) }
        if ($b.Length -gt 0) { $s.Write($b, 0, $b.Length) }
        $s.Dispose()
    }
    $zip.Dispose(); $fs.Dispose()
}

function New-Release([string]$Root, [string]$Version, [string]$Arch = 'amd64', $Entries = $null, [string]$ChecksumMode = 'ok') {
    $dir = Join-Path $Root "v$Version"
    New-Item -ItemType Directory -Path $dir -Force | Out-Null
    if ($null -eq $Entries) {
        $Entries = @(@{ Name = 'LICENSE'; Text = 'license' }, @{ Name = 'robotelos.exe'; File = $fakeExe },
            @{ Name = 'third-party/x/LICENSE'; Text = 'dep license' })
    }
    $name = "robotelos_${Version}_windows_$Arch.zip"
    $zipPath = Join-Path $dir $name
    New-Zip $zipPath $Entries
    $hash = (Get-FileHash -Algorithm SHA256 -Path $zipPath).Hash.ToLower()
    $other = ('0' * 64)
    switch ($ChecksumMode) {
        'ok' { $lines = @("$hash  $name", "$other  $name.sbom.json", "$other  robotelos-server_${Version}_windows_$Arch.zip") }
        'mismatch' { $lines = @("$other  $name") }
        'missing' { $lines = @("$other  robotelos-server_${Version}_windows_$Arch.zip") }
        'sbom-only' { $lines = @("$hash  $name.sbom.json", "$hash  x$name") }
    }
    Set-Content -Path (Join-Path $dir 'checksums.txt') -Value $lines -Encoding ASCII
    Set-Content -Path (Join-Path $dir 'checksums.txt.sigstore.json') -Value '{}' -Encoding ASCII
}

function New-Case([string]$Name) {
    $c = Join-Path $work $Name
    New-Item -ItemType Directory -Path $c | Out-Null
    return $c
}

function Base-Url([string]$Root) { return 'file:///' + ($Root -replace '\\', '/').TrimEnd('/') + '/' }

# Runs install.ps1 as a child process. Returns @{ Code; Out }. $EnvMap entries with $null remove the variable.
function Invoke-Install([string[]]$Arguments, [hashtable]$EnvMap) {
    $saved = @{}
    foreach ($k in $EnvMap.Keys) { $saved[$k] = [Environment]::GetEnvironmentVariable($k); [Environment]::SetEnvironmentVariable($k, $EnvMap[$k]) }
    $prevEap = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        $out = & $psExe -NoProfile -ExecutionPolicy Bypass -File $installScript @Arguments 2>&1 | ForEach-Object { "$_" } | Out-String
        $code = $LASTEXITCODE
    }
    finally {
        $ErrorActionPreference = $prevEap
        foreach ($k in $saved.Keys) { [Environment]::SetEnvironmentVariable($k, $saved[$k]) }
    }
    return @{ Code = $code; Out = $out }
}

function Std-Env([string]$Root, [string]$CaseDir, [bool]$WithCosign = $true, [string]$CosignExit = '') {
    $p = if ($WithCosign) { "$cosignDir;$bareDirs" } else { $bareDirs }
    return @{
        ROBOTELOS_INSTALL_BASE_URL = (Base-Url $Root)
        PROCESSOR_ARCHITECTURE = 'AMD64'
        PROCESSOR_ARCHITEW6432 = $null
        PATH = $p
        COSIGN_LOG = (Join-Path $CaseDir 'cosign.log')
        COSIGN_EXIT = $CosignExit
    }
}

function Dir-Files([string]$Dir) { if (Test-Path $Dir) { @(Get-ChildItem -Force $Dir | ForEach-Object { $_.Name }) } else { @() } }

# --- identity regexp (the same text as in release-smoke.sh) -----------------------------------------------------
Write-Host 'identity regexp'
$smoke = Get-Content -Raw $smokeScript
$m = [regex]::Match($smoke, "(?m)^IDENTITY_REGEXP='([^']+)'\s*$")
$smokeRegexp = $m.Groups[1].Value
Check 'release-smoke.sh holds IDENTITY_REGEXP' ($m.Success -and $smokeRegexp.Length -gt 0)
$installText = Get-Content -Raw $installScript
Check 'install.ps1 holds the identical regexp in single quotes' ($smokeRegexp.Length -gt 0 -and $installText.Contains("'$smokeRegexp'"))

# --- unit: tag parsing on fixtures ------------------------------------------------------------------------------
Write-Host 'Get-VersionFromLocation'
. $installScript
$good = @{
    'https://github.com/robotelos/robotelos/releases/tag/v1.2.3' = '1.2.3'
    'https://github.com/robotelos/robotelos/releases/tag/v0.10.20' = '0.10.20'
}
foreach ($k in $good.Keys) {
    $r = $null; try { $r = Get-VersionFromLocation $k } catch { }
    Check "location $k" ($r -ceq $good[$k]) "got '$r'"
}
$bad = @(
    'https://github.com/robotelos/robotelos/releases/tag/v1.2.3-rc.1',
    'https://github.com/robotelos/robotelos/releases/tag/v1.2.3-',
    'https://github.com/robotelos/robotelos/releases/tag/1.2.3',
    'https://github.com/robotelos/robotelos/releases/tag/v1.2',
    'https://github.com/robotelos/robotelos/releases/tag/v01.2.3',
    'https://github.com/robotelos/robotelos/releases/tag/v1.2.3+b',
    'https://github.com/robotelos/robotelos/releases',
    'https://github.com/robotelos/robotelos/releases/latest',
    '')
foreach ($k in $bad) {
    $threw = $false; try { [void](Get-VersionFromLocation $k) } catch { $threw = $true }
    Check "refuses location '$k'" $threw
}

# --- happy path --------------------------------------------------------------------------------------------------
Write-Host 'happy path'
$c = New-Case 'happy'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3'
$dest = Join-Path $c 'nested\bin'
$r = Invoke-Install @('-Version', '1.2.3', '-Dir', $dest) (Std-Env $rel $c)
Check 'exit 0' ($r.Code -eq 0) $r.Out
Check 'robotelos.exe installed (created missing dir)' (Test-Path (Join-Path $dest 'robotelos.exe'))
Check 'only robotelos.exe in the target dir (no temp or license left)' ((Dir-Files $dest) -join ',' -ceq 'robotelos.exe') ((Dir-Files $dest) -join ',')
Check 'prints the output of robotelos version' ($r.Out.Contains($marker)) $r.Out
Check 'loud WARNING about the test-only override' ($r.Out -match 'WARNING' -and $r.Out -match 'ROBOTELOS_INSTALL_BASE_URL')
Check 'PATH hint printed' ($r.Out -match 'not on your PATH')
$log = if (Test-Path (Join-Path $c 'cosign.log')) { Get-Content -Raw (Join-Path $c 'cosign.log') } else { '' }
Check 'cosign verify-blob was called with bundle, issuer, identity regexp, checksums.txt' (
    $log.Contains('verify-blob') -and $log.Contains('--bundle') -and $log.Contains('checksums.txt.sigstore.json') -and
    $log.Contains('--certificate-oidc-issuer https://token.actions.githubusercontent.com') -and
    $log.Contains('--certificate-identity-regexp') -and $log.Contains($smokeRegexp) -and $log.Trim().EndsWith('checksums.txt')) $log
Check 'checks signature of the file that was checksummed (cosign ran in a temp dir copy)' ($log -match 'checksums\.txt')
$hit = Get-ChildItem ([IO.Path]::GetTempPath()) -Directory -ErrorAction SilentlyContinue | Where-Object { $_.Name -match '^robotelos-install-[0-9a-f]{32}$' }
Check 'installer temp dir removed' (-not $hit) (($hit | ForEach-Object Name) -join ',')

# --- checksum cases ----------------------------------------------------------------------------------------------
Write-Host 'checksum'
foreach ($mode in @('mismatch', 'missing', 'sbom-only')) {
    $c = New-Case "ck-$mode"; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3' 'amd64' $null $mode
    $dest = Join-Path $c 'bin'
    $r = Invoke-Install @('-Version', '1.2.3', '-Dir', $dest) (Std-Env $rel $c)
    Check "checksum $mode refused" ($r.Code -ne 0 -and $r.Out -match 'checksum') $r.Out
    Check "checksum $mode installs nothing" (-not (Test-Path (Join-Path $dest 'robotelos.exe')))
}

# --- architecture ------------------------------------------------------------------------------------------------
Write-Host 'architecture'
$c = New-Case 'arch-x86'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3'
$e = Std-Env $rel $c; $e.PROCESSOR_ARCHITECTURE = 'x86'
$r = Invoke-Install @('-Version', '1.2.3', '-Dir', (Join-Path $c 'bin')) $e
Check 'x86 refused' ($r.Code -ne 0 -and $r.Out -match 'architecture') $r.Out
$c = New-Case 'arch-arm64'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3' 'arm64'
$e = Std-Env $rel $c; $e.PROCESSOR_ARCHITECTURE = 'ARM64'
$r = Invoke-Install @('-Version', '1.2.3', '-Dir', (Join-Path $c 'bin')) $e
Check 'ARM64 picks the arm64 archive' ($r.Code -eq 0 -and $r.Out.Contains('windows_arm64.zip')) $r.Out
$c = New-Case 'arch-wow'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3' 'amd64'
$e = Std-Env $rel $c; $e.PROCESSOR_ARCHITECTURE = 'x86'; $e.PROCESSOR_ARCHITEW6432 = 'AMD64'
$r = Invoke-Install @('-Version', '1.2.3', '-Dir', (Join-Path $c 'bin')) $e
Check 'PROCESSOR_ARCHITEW6432 wins over PROCESSOR_ARCHITECTURE' ($r.Code -eq 0) $r.Out

# --- versions ----------------------------------------------------------------------------------------------------
Write-Host 'versions'
$c = New-Case 'ver-default-rc'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3-rc.1'
Set-Content -Path (Join-Path $rel 'latest-location.txt') -Value 'https://github.com/robotelos/robotelos/releases/tag/v1.2.3-rc.1' -Encoding ASCII
$r = Invoke-Install @('-Dir', (Join-Path $c 'bin')) (Std-Env $rel $c)
Check 'default version that is a pre-release is refused' ($r.Code -ne 0 -and $r.Out -match 'pre-release|strict') $r.Out
Check 'nothing installed for refused default' (-not (Test-Path (Join-Path $c 'bin\robotelos.exe')))
$c = New-Case 'ver-default-ok'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3'
Set-Content -Path (Join-Path $rel 'latest-location.txt') -Value 'https://github.com/robotelos/robotelos/releases/tag/v1.2.3' -Encoding ASCII
$r = Invoke-Install @('-Dir', (Join-Path $c 'bin')) (Std-Env $rel $c)
Check 'default version follows the latest location' ($r.Code -eq 0 -and $r.Out.Contains('1.2.3')) $r.Out
$c = New-Case 'ver-rc'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3-rc.1'
$r = Invoke-Install @('-Version', '1.2.3-rc.1', '-Dir', (Join-Path $c 'bin')) (Std-Env $rel $c)
Check 'exact -Version 1.2.3-rc.1 accepted' ($r.Code -eq 0 -and (Test-Path (Join-Path $c 'bin\robotelos.exe'))) $r.Out
foreach ($v in @('1.2', 'v1.2.3', '01.2.3', '1.2.3-', '1.2.3+build', '1.2.3-01', 'latest', '1.2.3/../x', '..')) {
    $c = New-Case ('ver-bad-' + [guid]::NewGuid().ToString('N').Substring(0, 6)); $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3'
    $r = Invoke-Install @('-Version', $v, '-Dir', (Join-Path $c 'bin')) (Std-Env $rel $c)
    Check "non-SemVer '$v' refused" ($r.Code -ne 0 -and $r.Out -match 'SemVer') $r.Out
}

# --- cosign ------------------------------------------------------------------------------------------------------
Write-Host 'cosign'
$c = New-Case 'cosign-fail'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3'
$r = Invoke-Install @('-Version', '1.2.3', '-Dir', (Join-Path $c 'bin')) (Std-Env $rel $c $true '7')
Check 'failing cosign refuses' ($r.Code -ne 0 -and $r.Out -match 'cosign') $r.Out
Check 'failing cosign installs nothing' (-not (Test-Path (Join-Path $c 'bin\robotelos.exe')))
$c = New-Case 'cosign-absent'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3'
$r = Invoke-Install @('-Version', '1.2.3', '-Dir', (Join-Path $c 'bin')) (Std-Env $rel $c $false)
Check 'absent cosign: installs, with a clear notice' ($r.Code -eq 0 -and $r.Out -match 'cosign was not found' -and $r.Out -match 'signature verification was SKIPPED') $r.Out
$c = New-Case 'cosign-absent-badsum'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3' 'amd64' $null 'mismatch'
$r = Invoke-Install @('-Version', '1.2.3', '-Dir', (Join-Path $c 'bin')) (Std-Env $rel $c $false)
Check 'absent cosign: checksum still enforced' ($r.Code -ne 0 -and $r.Out -match 'checksum') $r.Out

# --- archive content ---------------------------------------------------------------------------------------------
Write-Host 'archive content'
$exeEntry = @{ Name = 'robotelos.exe'; File = $fakeExe }
$evil = @{
    'dotdot' = @($exeEntry, @{ Name = '../evil.exe'; Text = 'x' })
    'dotdot-in-third-party' = @($exeEntry, @{ Name = 'third-party/../../evil.dll'; Text = 'x' })
    'nested-exe' = @(@{ Name = 'sub/robotelos.exe'; File = $fakeExe })
    'backslash' = @($exeEntry, @{ Name = 'a\b.txt'; Text = 'x' })
    'absolute' = @($exeEntry, @{ Name = '/etc/evil'; Text = 'x' })
    'drive' = @($exeEntry, @{ Name = 'C:evil.txt'; Text = 'x' })
    'extra-entry' = @($exeEntry, @{ Name = 'evil.dll'; Text = 'x' })
    'no-exe' = @(@{ Name = 'LICENSE'; Text = 'x' })
    'two-exe' = @($exeEntry, $exeEntry)
}
foreach ($k in $evil.Keys) {
    $c = New-Case "zip-$k"; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3' 'amd64' $evil[$k]
    $dest = Join-Path $c 'bin'
    $r = Invoke-Install @('-Version', '1.2.3', '-Dir', $dest) (Std-Env $rel $c)
    Check "archive '$k' refused" ($r.Code -ne 0 -and $r.Out -match 'archive') $r.Out
    Check "archive '$k' installs nothing" (@(Dir-Files $dest).Count -eq 0) ((Dir-Files $dest) -join ',')
    Check "archive '$k' wrote nothing outside the dir" (-not (Test-Path (Join-Path $c 'evil.exe')))
}

# --- test-only override must be file:// --------------------------------------------------------------------------
Write-Host 'override'
$c = New-Case 'override-https'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3'
$e = Std-Env $rel $c; $e.ROBOTELOS_INSTALL_BASE_URL = 'https://example.invalid/'
$r = Invoke-Install @('-Version', '1.2.3', '-Dir', (Join-Path $c 'bin')) $e
Check 'non-file:// override refused' ($r.Code -ne 0 -and $r.Out -match 'file://') $r.Out

# --- locked / running executable ---------------------------------------------------------------------------------
Write-Host 'locked exe'
$c = New-Case 'locked'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3'
$dest = Join-Path $c 'bin'; New-Item -ItemType Directory -Path $dest | Out-Null
$old = Join-Path $dest 'robotelos.exe'; Set-Content -Path $old -Value 'old-binary' -Encoding ASCII
$lock = [IO.File]::Open($old, 'Open', 'Read', 'None')
try { $r = Invoke-Install @('-Version', '1.2.3', '-Dir', $dest) (Std-Env $rel $c) }
finally { $lock.Dispose() }
Check 'locked target: fails with a clear message' ($r.Code -ne 0 -and $r.Out -match 'running') $r.Out
Check 'locked target: old file untouched' ((Get-Content -Raw $old).Trim() -ceq 'old-binary')
Check 'locked target: no temp file left' ((Dir-Files $dest) -join ',' -ceq 'robotelos.exe') ((Dir-Files $dest) -join ',')

# --- Run as the README documents: in the caller's session (scriptblock form), a failure must not end the session ---
$c = New-Case 'iex-session'
$rel = Join-Path $c 'rel'
New-Release $rel '1.2.3' | Out-Null
$dest = Join-Path $c 'bin'
$cmd = "& ([scriptblock]::Create((Get-Content -Raw -LiteralPath '$installScript'))) -Version 'not-a-version' -Dir '$dest'; Write-Output 'SESSION-STILL-ALIVE'"
$saved = @{}; $envMap = Std-Env $rel $c
foreach ($k in $envMap.Keys) { $saved[$k] = [Environment]::GetEnvironmentVariable($k); [Environment]::SetEnvironmentVariable($k, $envMap[$k]) }
$prevEap = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
try { $sessionOut = & $psExe -NoProfile -ExecutionPolicy Bypass -Command $cmd 2>&1 | ForEach-Object { "$_" } | Out-String }
finally { $ErrorActionPreference = $prevEap; foreach ($k in $saved.Keys) { [Environment]::SetEnvironmentVariable($k, $saved[$k]) } }
Check 'scriptblock form: a failed check does not end the caller session' ($sessionOut -match 'SESSION-STILL-ALIVE') $sessionOut
Check 'scriptblock form: the error is still shown' ($sessionOut -match 'install: error') $sessionOut

# --- done --------------------------------------------------------------------------------------------------------
Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
Write-Host ("install_test.ps1: {0} passed, {1} failed (PowerShell {2})" -f $script:passes, $script:failures, $PSVersionTable.PSVersion)
if ($script:failures -gt 0) { exit 1 }
exit 0
