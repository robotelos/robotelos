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

# A fake tool (robotelos-arc.exe, robotelos-chat.exe, robotelos-mcpmock.exe): accepts ONLY `--version`, like the real ones; anything else
# exits 64. It prints its own file name, so the output shows which tool ran.
$toolSrc = Join-Path $work 'tool.go'
Set-Content -Path $toolSrc -Encoding ASCII -Value @'
package main

import (
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] != "--version" {
		fmt.Fprintln(os.Stderr, "fake tool: unexpected arguments:", os.Args[1:])
		os.Exit(64)
	}
	fmt.Println(filepath.Base(os.Args[0]), "9.9.9 (fake tool)")
}
'@
$fakeTool = Join-Path $work 'fake-tool.exe'
& go build -o $fakeTool $toolSrc
if ($LASTEXITCODE -ne 0) { throw 'go build of the fake tool failed' }
# A broken tool: its --version check fails (exit 3).
$badToolSrc = Join-Path $work 'badtool.go'
Set-Content -Path $badToolSrc -Encoding ASCII -Value @'
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "broken tool")
	os.Exit(3)
}
'@
$badTool = Join-Path $work 'bad-tool.exe'
& go build -o $badTool $badToolSrc
if ($LASTEXITCODE -ne 0) { throw 'go build of the broken tool failed' }

# A fake cosign: records its arguments in %COSIGN_LOG%; matches the fixture signing identity %COSIGN_IDENTITY% against
# the --certificate-identity-regexp it is given, like the real one does with the certificate of the bundle (no match:
# exit 1); then exits with %COSIGN_EXIT%.
$cosignDir = Join-Path $work 'cosign-bin'
New-Item -ItemType Directory -Path $cosignDir | Out-Null
# It is a Go exe, not a .cmd: cmd.exe would parse the "|" of the identity regexp as a pipe.
$cosignSrc = Join-Path $work 'cosign.go'
Set-Content -Path $cosignSrc -Encoding ASCII -Value @'
package main

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

func main() {
	if p := os.Getenv("COSIGN_LOG"); p != "" {
		_ = os.WriteFile(p, []byte(strings.Join(os.Args[1:], " ")+"\n"), 0o600)
	}
	re := ""
	for i, a := range os.Args {
		if a == "--certificate-identity-regexp" && i+1 < len(os.Args) {
			re = os.Args[i+1]
		}
	}
	rx, err := regexp.Compile(re)
	if re == "" || err != nil {
		fmt.Fprintln(os.Stderr, "fake cosign: no usable --certificate-identity-regexp")
		os.Exit(2)
	}
	if id := os.Getenv("COSIGN_IDENTITY"); !rx.MatchString(id) {
		fmt.Fprintf(os.Stderr, "fake cosign: identity %q does not match %q\n", id, re)
		os.Exit(1)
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

# The good tools archive: the three tools, LICENSE, third-party/<tool>/ with directory entries (.goreleaser.yaml).
function Get-ToolEntries([string]$Broken = '') {
    $chat = if ($Broken -eq 'robotelos-chat.exe') { $script:badTool } else { $script:fakeTool }
    $mock = if ($Broken -eq 'robotelos-mcpmock.exe') { $script:badTool } else { $script:fakeTool }
    return @(@{ Name = 'robotelos-arc.exe'; File = $script:fakeTool }, @{ Name = 'robotelos-chat.exe'; File = $chat }, @{ Name = 'robotelos-mcpmock.exe'; File = $mock },
        @{ Name = 'LICENSE'; Text = 'license' }, @{ Name = 'third-party/'; Text = '' },
        @{ Name = 'third-party/robotelos-arc/LICENSE'; Text = 'dep' },
        @{ Name = 'third-party/robotelos-chat/'; Text = '' }, @{ Name = 'third-party/robotelos-chat/LICENSE'; Text = 'dep' },
        @{ Name = 'third-party/robotelos-mcpmock/LICENSE'; Text = 'dep' })
}

# $ToolEntries: $null = the good tools archive, 'none' = the release has no tools archive, else the entries.
# $ToolsChecksumMode: 'ok', 'mismatch' (a wrong sha256) or 'missing' (no entry in checksums.txt).
function New-Release([string]$Root, [string]$Version, [string]$Arch = 'amd64', $Entries = $null, [string]$ChecksumMode = 'ok',
    $ToolEntries = $null, [string]$ToolsChecksumMode = 'ok') {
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
    if (-not ($ToolEntries -is [string] -and $ToolEntries -eq 'none')) {
        if ($null -eq $ToolEntries) { $ToolEntries = Get-ToolEntries }
        $tname = "robotelos-tools_${Version}_windows_$Arch.zip"
        $tzip = Join-Path $dir $tname
        New-Zip $tzip $ToolEntries
        $thash = (Get-FileHash -Algorithm SHA256 -Path $tzip).Hash.ToLower()
        switch ($ToolsChecksumMode) {
            'ok' { $lines += "$thash  $tname" }
            'mismatch' { $lines += "$other  $tname" }
            'missing' { }
        }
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

# Sets (or, for $null or '', removes) an environment variable of this process. It goes through the Env: drive and
# removes only a variable that exists: on PowerShell 7.7, [Environment]::SetEnvironmentVariable(<absent>, $null) also
# dropped PROCESSOR_ARCHITECTURE from the environment of the child processes.
function Set-TestEnv([string]$Name, $Value) {
    if ($null -eq $Value -or "$Value" -eq '') {
        if (Test-Path -LiteralPath "Env:$Name") { Remove-Item -LiteralPath "Env:$Name" }
    }
    else { Set-Item -LiteralPath "Env:$Name" -Value $Value }
}

# Runs install.ps1 as a child process. Returns @{ Code; Out }. $EnvMap entries with $null remove the variable.
function Invoke-Install([string[]]$Arguments, [hashtable]$EnvMap) {
    $saved = @{}
    foreach ($k in $EnvMap.Keys) { $saved[$k] = [Environment]::GetEnvironmentVariable($k); Set-TestEnv $k $EnvMap[$k] }
    $prevEap = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        $out = & $psExe -NoProfile -ExecutionPolicy Bypass -File $installScript @Arguments 2>&1 | ForEach-Object { "$_" } | Out-String
        $code = $LASTEXITCODE
    }
    finally {
        $ErrorActionPreference = $prevEap
        foreach ($k in $saved.Keys) { Set-TestEnv $k $saved[$k] }
    }
    return @{ Code = $code; Out = $out }
}

$goodIdentity = 'https://github.com/robotelos/robotelos/.github/workflows/release.yml@refs/tags/v1.2.3'
function Std-Env([string]$Root, [string]$CaseDir, [bool]$WithCosign = $true, [string]$CosignExit = '', [string]$Identity = $goodIdentity) {
    $p = if ($WithCosign) { "$cosignDir;$bareDirs" } else { $bareDirs }
    return @{
        ROBOTELOS_INSTALL_BASE_URL = (Base-Url $Root)
        PROCESSOR_ARCHITECTURE = 'AMD64'
        PROCESSOR_ARCHITEW6432 = $null
        PATH = $p
        COSIGN_LOG = (Join-Path $CaseDir 'cosign.log')
        COSIGN_EXIT = $CosignExit
        COSIGN_IDENTITY = $Identity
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

# --- unit: Undo-Targets decides by the files on disk, not by flags ----------------------------------------------
# An interrupt or a partial [IO.File]::Replace can leave a backup that no flag records; undo must restore it.
Write-Host 'Undo-Targets'
$u = Join-Path $work 'undo'
New-Item -ItemType Directory -Path $u | Out-Null
function New-UndoTarget([string]$Name, [bool]$AbsentBefore) {
    @{ Name = $Name; Final = (Join-Path $u $Name); Staged = $null; Backup = (Join-Path $u ".$Name.bak"); AbsentBefore = $AbsentBefore; Moved = $false; Done = $true }
}
function Read-Text([string]$Path) { if (Test-Path -LiteralPath $Path) { (Get-Content -Raw -LiteralPath $Path).Trim() } else { '<missing>' } }
$t1 = New-UndoTarget 'both.exe' $false
Set-Content -Path $t1.Final -Value 'new' -Encoding ASCII; Set-Content -Path $t1.Backup -Value 'old' -Encoding ASCII
$t2 = New-UndoTarget 'final-missing.exe' $false
Set-Content -Path $t2.Backup -Value 'old' -Encoding ASCII
$t3 = New-UndoTarget 'untouched.exe' $false
Set-Content -Path $t3.Final -Value 'old' -Encoding ASCII
$t4 = New-UndoTarget 'new.exe' $true
Set-Content -Path $t4.Final -Value 'new' -Encoding ASCII
$prevEap = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
try { Undo-Targets @($t1, $t2, $t3, $t4) 2>$null } catch { Write-Host "  Undo-Targets threw: $($_.Exception.Message)" }
$ErrorActionPreference = $prevEap
Check 'undo: a backup with the new file in place (Moved=$false) is restored' ((Read-Text $t1.Final) -ceq 'old') (Read-Text $t1.Final)
Check 'undo: the restored backup is gone' (-not (Test-Path -LiteralPath $t1.Backup))
Check 'undo: a backup with the final file missing is moved back' ((Read-Text $t2.Final) -ceq 'old') (Read-Text $t2.Final)
Check 'undo: the moved-back backup is gone' (-not (Test-Path -LiteralPath $t2.Backup))
Check 'undo: an existing target without a backup is left untouched' ((Read-Text $t3.Final) -ceq 'old') (Read-Text $t3.Final)
Check 'undo: a target that was absent before is removed' (-not (Test-Path -LiteralPath $t4.Final))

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

# --- a link (reparse point) in place of a target is refused before anything is written ---------------------------
# A file symlink needs a privilege this test does not assume; a junction (no privilege) is a reparse point too.
Write-Host 'reparse point target'
$c = New-Case 'junction'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3'
$dest = Join-Path $c 'bin'; New-Item -ItemType Directory -Path $dest | Out-Null
$jt = Join-Path $c 'elsewhere'; New-Item -ItemType Directory -Path $jt | Out-Null
& cmd.exe /c mklink /J (Join-Path $dest 'robotelos.exe') $jt | Out-Null
$isLink = ((Get-Item -Force -LiteralPath (Join-Path $dest 'robotelos.exe')).Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0
if ($isLink) {
    $r = Invoke-Install @('-Version', '1.2.3', '-Dir', $dest) (Std-Env $rel $c)
    Check 'reparse point target: refused' ($r.Code -ne 0 -and $r.Out -match 'link|directory') $r.Out
    Check 'reparse point target: still the link, nothing else written' ((Dir-Files $dest) -join ',' -ceq 'robotelos.exe' -and
        (((Get-Item -Force -LiteralPath (Join-Path $dest 'robotelos.exe')).Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0)) ((Dir-Files $dest) -join ',')
    Check 'reparse point target: nothing written through the link' (@(Get-ChildItem -Force $jt).Count -eq 0)
    & cmd.exe /c rmdir (Join-Path $dest 'robotelos.exe') | Out-Null
}
else { Write-Host '  SKIP reparse point target: mklink /J did not create a junction' }

# --- -Tools ------------------------------------------------------------------------------------------------------
Write-Host 'tools'
$fourExes = 'robotelos-arc.exe,robotelos-chat.exe,robotelos-mcpmock.exe,robotelos.exe'
function Ordinal-Sort($Items) { $a = [string[]]@($Items); [Array]::Sort($a, [StringComparer]::Ordinal); return , $a }
function Sorted-Files([string]$Dir) { (Ordinal-Sort (Dir-Files $Dir)) -join ',' }
function Hash-Of([string]$Path) { if (Test-Path -LiteralPath $Path -PathType Leaf) { (Get-FileHash -Algorithm SHA256 -LiteralPath $Path).Hash } else { '' } }
# Names and SHA-256 of everything in $Dir ('' when it is missing).
function Snap([string]$Dir) {
    if (-not (Test-Path -LiteralPath $Dir)) { return '' }
    $items = @(Get-ChildItem -Force -LiteralPath $Dir | ForEach-Object {
            if ($_.PSIsContainer) { "$($_.Name) dir" } else { "$($_.Name) $(Hash-Of $_.FullName)" } })
    return (Ordinal-Sort $items) -join ';'
}
# An earlier install: robotelos.exe, robotelos-arc.exe, robotelos-chat.exe and robotelos-mcpmock.exe with old content.
function New-OldInstall([string]$Dir) {
    New-Item -ItemType Directory -Path $Dir -Force | Out-Null
    foreach ($b in @('robotelos.exe', 'robotelos-arc.exe', 'robotelos-chat.exe', 'robotelos-mcpmock.exe')) {
        Set-Content -Path (Join-Path $Dir $b) -Value "old-$b" -Encoding ASCII
    }
}

$c = New-Case 'tools-ok'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3'
$dest = Join-Path $c 'bin'
$r = Invoke-Install @('-Version', '1.2.3', '-Dir', $dest, '-Tools') (Std-Env $rel $c)
Check 'tools: exit 0' ($r.Code -eq 0) $r.Out
Check 'tools: exactly the four exes in the target dir' ((Sorted-Files $dest) -ceq $fourExes) (Sorted-Files $dest)
Check 'tools: robotelos version ran' ($r.Out.Contains($marker)) $r.Out
Check 'tools: robotelos-arc.exe --version ran' ($r.Out.Contains('robotelos-arc.exe 9.9.9 (fake tool)')) $r.Out
Check 'tools: robotelos-chat.exe --version ran' ($r.Out.Contains('robotelos-chat.exe 9.9.9 (fake tool)')) $r.Out
Check 'tools: robotelos-mcpmock.exe --version ran' ($r.Out.Contains('robotelos-mcpmock.exe 9.9.9 (fake tool)')) $r.Out
$log = if (Test-Path (Join-Path $c 'cosign.log')) { Get-Content -Raw (Join-Path $c 'cosign.log') } else { '' }
Check 'tools: the same cosign invocation' ($log.Trim() -ceq "verify-blob --bundle checksums.txt.sigstore.json --certificate-oidc-issuer https://token.actions.githubusercontent.com --certificate-identity-regexp $smokeRegexp checksums.txt") $log
Check 'tools: no skip warning' (-not ($r.Out -match 'SKIPPED')) $r.Out
Check 'tools: the installed tool exe is the fake tool' ((Hash-Of (Join-Path $dest 'robotelos-chat.exe')) -eq (Hash-Of $fakeTool))

$c = New-Case 'tools-reinstall'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3'
$dest = Join-Path $c 'bin'; New-OldInstall $dest
$r = Invoke-Install @('-Version', '1.2.3', '-Dir', $dest, '-Tools') (Std-Env $rel $c)
Check 'tools: re-install over an earlier install' ($r.Code -eq 0 -and (Sorted-Files $dest) -ceq $fourExes) "$($r.Out) $(Sorted-Files $dest)"
Check 'tools: re-install replaced robotelos-mcpmock.exe' ((Hash-Of (Join-Path $dest 'robotelos-mcpmock.exe')) -eq (Hash-Of $fakeTool))

$c = New-Case 'tools-default'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3'
$dest = Join-Path $c 'bin'
$r = Invoke-Install @('-Version', '1.2.3', '-Dir', $dest) (Std-Env $rel $c)
Check 'default: without -Tools only robotelos.exe' ($r.Code -eq 0 -and (Sorted-Files $dest) -ceq 'robotelos.exe') "$($r.Out) $(Sorted-Files $dest)"
Check 'default: no tool version check' (-not $r.Out.Contains('fake tool')) $r.Out

$c = New-Case 'tools-no-cosign'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3'
$dest = Join-Path $c 'bin'
$r = Invoke-Install @('-Version', '1.2.3', '-Dir', $dest, '-Tools') (Std-Env $rel $c $false)
Check 'tools: missing cosign refused' ($r.Code -ne 0 -and $r.Out -match 'cosign' -and -not ($r.Out -match 'SKIPPED')) $r.Out
Check 'tools: missing cosign wrote nothing' (-not (Test-Path -LiteralPath $dest))
Check 'tools: missing cosign downloaded nothing' (-not ($r.Out -match 'downloading')) $r.Out

$c = New-Case 'tools-badsum'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3' 'amd64' $null 'ok' $null 'mismatch'
$dest = Join-Path $c 'bin'; New-OldInstall $dest; $before = Snap $dest
$r = Invoke-Install @('-Version', '1.2.3', '-Dir', $dest, '-Tools') (Std-Env $rel $c)
Check 'tools: wrong checksum refused' ($r.Code -ne 0 -and $r.Out -match 'checksum mismatch for robotelos-tools_1\.2\.3_windows_amd64\.zip') $r.Out
Check 'tools: wrong checksum leaves the dir unchanged' ((Snap $dest) -ceq $before) (Snap $dest)
$c = New-Case 'tools-nosum'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3' 'amd64' $null 'ok' $null 'missing'
$dest = Join-Path $c 'bin'; New-OldInstall $dest; $before = Snap $dest
$r = Invoke-Install @('-Version', '1.2.3', '-Dir', $dest, '-Tools') (Std-Env $rel $c)
Check 'tools: missing checksum entry refused' ($r.Code -ne 0 -and $r.Out -match 'no checksum entry for robotelos-tools') $r.Out
Check 'tools: missing checksum entry leaves the dir unchanged' ((Snap $dest) -ceq $before) (Snap $dest)

foreach ($id in @('https://github.com/attacker/robotelos/.github/workflows/release.yml@refs/tags/v1.2.3',
        'https://github.com/robotelos/robotelos/.github/workflows/other.yml@refs/heads/main')) {
    $c = New-Case ('tools-identity-' + [guid]::NewGuid().ToString('N').Substring(0, 6)); $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3'
    $dest = Join-Path $c 'bin'; New-OldInstall $dest; $before = Snap $dest
    $r = Invoke-Install @('-Version', '1.2.3', '-Dir', $dest, '-Tools') (Std-Env $rel $c $true '' $id)
    Check "tools: wrong signing identity '$id' refused" ($r.Code -ne 0 -and $r.Out -match 'cosign verify-blob of checksums.txt failed' -and $r.Out -match 'does not match') $r.Out
    Check "tools: wrong signing identity leaves the dir unchanged" ((Snap $dest) -ceq $before) (Snap $dest)
}

$fakeArcEntry = @{ Name = 'robotelos-arc.exe'; File = $fakeTool }
$fakeToolEntry = @{ Name = 'robotelos-chat.exe'; File = $fakeTool }
$fakeMockEntry = @{ Name = 'robotelos-mcpmock.exe'; File = $fakeTool }
$badTools = @{
    'extra-entry' = @($fakeArcEntry, $fakeToolEntry, $fakeMockEntry, @{ Name = 'evil.dll'; Text = 'x' })
    'cli-in-tools' = @($fakeArcEntry, $fakeToolEntry, $fakeMockEntry, @{ Name = 'robotelos.exe'; File = $fakeExe })
    'dotdot' = @($fakeArcEntry, $fakeToolEntry, $fakeMockEntry, @{ Name = '../evil.exe'; Text = 'x' })
    'dotdot-in-third-party' = @($fakeArcEntry, $fakeToolEntry, $fakeMockEntry, @{ Name = 'third-party/../../evil.dll'; Text = 'x' })
    'backslash' = @($fakeArcEntry, $fakeToolEntry, $fakeMockEntry, @{ Name = 'third-party\evil.dll'; Text = 'x' })
    'missing-tool' = @($fakeArcEntry, $fakeToolEntry, @{ Name = 'LICENSE'; Text = 'x' })
    'missing-arc' = @($fakeToolEntry, $fakeMockEntry, @{ Name = 'LICENSE'; Text = 'x' })
    'tool-twice' = @($fakeArcEntry, $fakeToolEntry, $fakeMockEntry, $fakeMockEntry)
    'tool-as-directory' = @($fakeArcEntry, @{ Name = 'robotelos-chat.exe/'; Text = '' }, $fakeMockEntry)
}
foreach ($k in $badTools.Keys) {
    $c = New-Case "tools-zip-$k"; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3' 'amd64' $null 'ok' $badTools[$k]
    $dest = Join-Path $c 'bin'; New-OldInstall $dest; $before = Snap $dest
    $r = Invoke-Install @('-Version', '1.2.3', '-Dir', $dest, '-Tools') (Std-Env $rel $c)
    Check "tools: good CLI archive, bad tools archive '$k' refused" ($r.Code -ne 0 -and $r.Out -match 'archive') $r.Out
    Check "tools: bad tools archive '$k' leaves the dir unchanged" ((Snap $dest) -ceq $before) (Snap $dest)
    Check "tools: bad tools archive '$k' wrote nothing outside" (-not (Test-Path (Join-Path $c 'evil.exe')))
}

$c = New-Case 'tools-none'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.5' 'amd64' $null 'ok' 'none'
$dest = Join-Path $c 'bin'; New-OldInstall $dest; $before = Snap $dest
$r = Invoke-Install @('-Version', '1.2.5', '-Dir', $dest, '-Tools') (Std-Env $rel $c)
Check 'tools: release without a tools archive refused, naming the version' ($r.Code -ne 0 -and $r.Out -match 'release v1\.2\.5 has no tools archive') $r.Out
Check 'tools: release without a tools archive leaves the dir unchanged' ((Snap $dest) -ceq $before) (Snap $dest)
$dest2 = Join-Path $c 'bin2'
$r = Invoke-Install @('-Version', '1.2.5', '-Dir', $dest2) (Std-Env $rel $c)
Check 'default: a release without a tools archive still installs the CLI' ($r.Code -eq 0 -and (Sorted-Files $dest2) -ceq 'robotelos.exe') $r.Out

# rollback: a locked (running) tool exe refuses the install before any rename; all four stay as they were
$c = New-Case 'tools-locked'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.3'
$dest = Join-Path $c 'bin'; New-OldInstall $dest; $before = Snap $dest
$lock = [IO.File]::Open((Join-Path $dest 'robotelos-mcpmock.exe'), 'Open', 'Read', 'None')
try { $r = Invoke-Install @('-Version', '1.2.3', '-Dir', $dest, '-Tools') (Std-Env $rel $c) }
finally { $lock.Dispose() }
Check 'tools: locked tool exe refused with a clear message' ($r.Code -ne 0 -and $r.Out -match 'robotelos-mcpmock\.exe' -and $r.Out -match 'running') $r.Out
Check 'tools: locked tool exe leaves all four unchanged, no temp or backup left' ((Snap $dest) -ceq $before) (Snap $dest)
# rollback: a failing --version check after the renames puts the previous files back
$c = New-Case 'tools-badversion'; $rel = Join-Path $c 'rel'; New-Release $rel '1.2.6' 'amd64' $null 'ok' (Get-ToolEntries 'robotelos-mcpmock.exe')
$dest = Join-Path $c 'bin'; New-OldInstall $dest; $before = Snap $dest
$r = Invoke-Install @('-Version', '1.2.6', '-Dir', $dest, '-Tools') (Std-Env $rel $c)
Check 'tools: failing --version check refused' ($r.Code -ne 0 -and $r.Out -match 'robotelos-mcpmock\.exe --version exited with 3' -and $r.Out -match 'rolled back') $r.Out
Check 'tools: failing --version check rolls back to the previous files' ((Snap $dest) -ceq $before) (Snap $dest)
$dest = Join-Path $c 'fresh'
$r = Invoke-Install @('-Version', '1.2.6', '-Dir', $dest, '-Tools') (Std-Env $rel $c)
Check 'tools: failing --version check on an empty dir leaves nothing' ($r.Code -ne 0 -and (Sorted-Files $dest) -ceq '') "$($r.Out) $(Sorted-Files $dest)"

# --- Run as the README documents: in the caller's session (scriptblock form), a failure must not end the session ---
$c = New-Case 'iex-session'
$rel = Join-Path $c 'rel'
New-Release $rel '1.2.3' | Out-Null
$dest = Join-Path $c 'bin'
$cmd = "& ([scriptblock]::Create((Get-Content -Raw -LiteralPath '$installScript'))) -Version 'not-a-version' -Dir '$dest'; Write-Output 'SESSION-STILL-ALIVE'"
$saved = @{}; $envMap = Std-Env $rel $c
foreach ($k in $envMap.Keys) { $saved[$k] = [Environment]::GetEnvironmentVariable($k); Set-TestEnv $k $envMap[$k] }
$prevEap = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
try { $sessionOut = & $psExe -NoProfile -ExecutionPolicy Bypass -Command $cmd 2>&1 | ForEach-Object { "$_" } | Out-String }
finally { $ErrorActionPreference = $prevEap; foreach ($k in $saved.Keys) { Set-TestEnv $k $saved[$k] } }
Check 'scriptblock form: a failed check does not end the caller session' ($sessionOut -match 'SESSION-STILL-ALIVE') $sessionOut
Check 'scriptblock form: the error is still shown' ($sessionOut -match 'install: error') $sessionOut

# --- done --------------------------------------------------------------------------------------------------------
Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
Write-Host ("install_test.ps1: {0} passed, {1} failed (PowerShell {2})" -f $script:passes, $script:failures, $PSVersionTable.PSVersion)
if ($script:failures -gt 0) { exit 1 }
exit 0
