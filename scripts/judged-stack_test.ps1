# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Tests of scripts/judged-stack.ps1 that need neither Docker nor Ollama. A plain PowerShell script: no Pester needed (it
# runs on Windows PowerShell 5.1 and on PowerShell 7). Run: powershell -NoProfile -File scripts/judged-stack_test.ps1
#
# How it works: the script under test runs as a CHILD process, so its exit code and output are the ones a user sees.
# docker is a fake docker.cmd on PATH that records its arguments and the model variables it sees, then fails, so the
# script stops at `docker compose up` and starts nothing. Ollama is either a closed port or a small local listener that
# answers /api/tags with a fixed model list.
# UNVERIFIED here: a real Docker, a real Ollama, the gateway really serving the goal agent.

$ErrorActionPreference = 'Stop'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$stackScript = Join-Path $here 'judged-stack.ps1'
$psExe = (Get-Process -Id $PID).Path

$script:failures = 0
$script:passes = 0
$work = Join-Path ([IO.Path]::GetTempPath()) ('robotelos-judged-test-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $work | Out-Null

function Check([string]$Name, [bool]$Condition, [string]$Detail = '') {
    if ($Condition) { $script:passes++; Write-Host "  ok   $Name" }
    else { $script:failures++; Write-Host "  FAIL $Name $Detail" -ForegroundColor Red }
}

# --- fixtures ---------------------------------------------------------------------------------------------------
# A fake docker: appends its arguments and the model variables it inherited to %DOCKER_LOG%, then exits 1.
$dockerDir = Join-Path $work 'docker-bin'
New-Item -ItemType Directory -Path $dockerDir | Out-Null
Set-Content -Path (Join-Path $dockerDir 'docker.cmd') -Encoding ASCII -Value @'
@echo off
echo ARGS %*>> "%DOCKER_LOG%"
set ROBOTELOS_GATEWAY_AGENT >> "%DOCKER_LOG%" 2>nul
set ROBOTELOS_MODELS_ >> "%DOCKER_LOG%" 2>nul
exit /b 1
'@
$bareDirs = "$env:SystemRoot\System32;$env:SystemRoot;$env:SystemRoot\System32\WindowsPowerShell\v1.0"

function Free-Port {
    $l = New-Object Net.Sockets.TcpListener([Net.IPAddress]::Loopback, 0)
    $l.Start(); $p = $l.LocalEndpoint.Port; $l.Stop()
    return $p
}

# A fake Ollama on a background runspace: answers every request with the given /api/tags body. Returns the runspace
# handle; Stop-FakeOllama ends it.
function Start-FakeOllama([string]$Body) {
    $listener = New-Object Net.Sockets.TcpListener([Net.IPAddress]::Loopback, 0)
    $listener.Start()
    $ps = [powershell]::Create()
    [void]$ps.AddScript({
            param($listener, $body)
            while ($true) {
                try { $client = $listener.AcceptTcpClient() } catch { return }
                try {
                    $stream = $client.GetStream()
                    $reader = New-Object IO.StreamReader($stream)
                    while (($line = $reader.ReadLine()) -ne $null -and $line -ne '') { }
                    $bytes = [Text.Encoding]::UTF8.GetBytes($body)
                    $head = "HTTP/1.1 200 OK`r`nContent-Type: application/json`r`nContent-Length: $($bytes.Length)`r`nConnection: close`r`n`r`n"
                    $h = [Text.Encoding]::ASCII.GetBytes($head)
                    $stream.Write($h, 0, $h.Length); $stream.Write($bytes, 0, $bytes.Length); $stream.Flush()
                }
                catch { }
                finally { $client.Close() }
            }
        }).AddArgument($listener).AddArgument($Body)
    $handle = $ps.BeginInvoke()
    return @{ Listener = $listener; PS = $ps; Handle = $handle; Url = "http://127.0.0.1:$($listener.LocalEndpoint.Port)" }
}

function Stop-FakeOllama($f) {
    $f.Listener.Stop()
    try { [void]$f.PS.EndInvoke($f.Handle) } catch { }
    $f.PS.Dispose()
}

# Runs judged-stack.ps1 as a child process with the fake docker first on PATH. Returns @{ Code; Out; Log }.
function Invoke-Stack([string]$Case, [string[]]$Arguments, [hashtable]$ExtraEnv = @{}) {
    $c = Join-Path $work $Case
    New-Item -ItemType Directory -Path $c | Out-Null
    $log = Join-Path $c 'docker.log'
    # The model settings of the shell running the tests must not leak into a case that does not set them.
    $envMap = @{ PATH = "$dockerDir;$bareDirs"; DOCKER_LOG = $log
        ROBOTELOS_MODELS_OLLAMA_URL = $null; ROBOTELOS_MODELS_INTERPRETER = $null; ROBOTELOS_MODELS_NARRATOR = $null
    }
    foreach ($k in $ExtraEnv.Keys) { $envMap[$k] = $ExtraEnv[$k] }
    $saved = @{}
    foreach ($k in $envMap.Keys) { $saved[$k] = [Environment]::GetEnvironmentVariable($k); [Environment]::SetEnvironmentVariable($k, $envMap[$k]) }
    $prevEap = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        $all = @('-Dir', (Join-Path $c 'dir')) + $Arguments
        $out = & $psExe -NoProfile -ExecutionPolicy Bypass -File $stackScript @all 2>&1 | ForEach-Object { "$_" } | Out-String
        $code = $LASTEXITCODE
    }
    finally {
        $ErrorActionPreference = $prevEap
        foreach ($k in $saved.Keys) { [Environment]::SetEnvironmentVariable($k, $saved[$k]) }
    }
    $logText = if (Test-Path $log) { Get-Content -Raw $log } else { '' }
    return @{ Code = $code; Out = $out; Log = $logText }
}

$bothModels = '{"models":[{"name":"qwen3:8b","model":"qwen3:8b"},{"name":"gemma4:12b","model":"gemma4:12b"}]}'
$onlyInterpreter = '{"models":[{"name":"qwen3:8b","model":"qwen3:8b"}]}'
$leftovers = @{
    ROBOTELOS_MODELS_PROVIDER          = 'azure'
    ROBOTELOS_MODELS_AZURE_ENDPOINT    = 'https://example.invalid'
    ROBOTELOS_MODELS_AZURE_API_KEY     = 'not-a-real-key'
    ROBOTELOS_MODELS_AZURE_API_VERSION = '2024-10-21'
    ROBOTELOS_MODELS_DIGEST_KEY        = 'not-a-real-digest-key-0123456789abcdef'
}

# --- default mode is unchanged -----------------------------------------------------------------------------------
Write-Host 'default mode'
$r = Invoke-Stack 'default' @() @{ ROBOTELOS_MODELS_PROVIDER = 'azure' }
Check 'default: goes straight to docker compose up' ($r.Log -match 'ARGS compose .* up -d --wait postgres otel-lgtm') "$($r.Out) $($r.Log)"
Check 'default: stops at the failed docker compose up' ($r.Code -ne 0 -and $r.Out -match 'docker compose up failed') $r.Out
Check 'default: asks no Ollama' ($r.Out -notmatch '(?i)ollama') $r.Out
Check 'default: leaves the model variables alone' ($r.Log -match 'ROBOTELOS_MODELS_PROVIDER=azure') $r.Log
$r = Invoke-Stack 'explicit-mock' @('-Agent', 'mock')
Check '-Agent mock: same as the default' ($r.Code -ne 0 -and $r.Out -match 'docker compose up failed' -and $r.Out -notmatch '(?i)ollama') $r.Out
$r = Invoke-Stack 'bad-agent' @('-Agent', 'concierge')
Check '-Agent outside mock and goal refused before docker' ($r.Code -ne 0 -and $r.Log -eq '') "$($r.Out) $($r.Log)"

# --- goal: Ollama not reachable ----------------------------------------------------------------------------------
Write-Host 'goal, Ollama not reachable'
$closed = "http://127.0.0.1:$(Free-Port)"
$r = Invoke-Stack 'goal-closed' @('-Agent', 'goal', '-OllamaUrl', $closed)
Check 'closed port: fails' ($r.Code -ne 0) $r.Out
Check 'closed port: says Ollama is not reachable at the address' ($r.Out -match '(?i)ollama' -and $r.Out -match '(?i)not reachable' -and $r.Out.Contains($closed)) $r.Out
Check 'closed port: docker never called' ($r.Log -eq '') $r.Log

# --- goal: a model is missing ------------------------------------------------------------------------------------
Write-Host 'goal, a model is missing'
$fake = Start-FakeOllama $onlyInterpreter
try { $r = Invoke-Stack 'goal-missing' @('-Agent', 'goal', '-OllamaUrl', $fake.Url) }
finally { Stop-FakeOllama $fake }
Check 'missing narrator: fails' ($r.Code -ne 0) $r.Out
Check 'missing narrator: names it and how to pull it' ($r.Out.Contains('gemma4:12b') -and $r.Out.Contains('ollama pull gemma4:12b')) $r.Out
Check 'missing narrator: the present interpreter is not named as missing' (-not $r.Out.Contains('ollama pull qwen3:8b')) $r.Out
Check 'missing narrator: docker never called' ($r.Log -eq '') $r.Log

$fake = Start-FakeOllama $bothModels
try { $r = Invoke-Stack 'goal-missing-custom' @('-Agent', 'goal', '-OllamaUrl', $fake.Url, '-Interpreter', 'other:1b') }
finally { Stop-FakeOllama $fake }
Check '-Interpreter names the model checked' ($r.Code -ne 0 -and $r.Out.Contains('ollama pull other:1b') -and $r.Log -eq '') "$($r.Out) $($r.Log)"

# --- goal: both models present -----------------------------------------------------------------------------------
Write-Host 'goal, both models present'
$fake = Start-FakeOllama $bothModels
try { $r = Invoke-Stack 'goal-ok' @('-Agent', 'goal', '-OllamaUrl', $fake.Url) $leftovers }
finally { Stop-FakeOllama $fake }
Check 'preflight passes, then docker compose up' ($r.Log -match 'ARGS compose .* up -d --wait postgres otel-lgtm' -and $r.Out -match 'docker compose up failed') "$($r.Out) $($r.Log)"
Check 'gateway agent is goal' ($r.Log -match 'ROBOTELOS_GATEWAY_AGENT=goal') $r.Log
Check 'provider is ollama, not a leftover azure' ($r.Log -match 'ROBOTELOS_MODELS_PROVIDER=ollama' -and $r.Log -notmatch 'PROVIDER=azure') $r.Log
Check 'Ollama address is set' ($r.Log.Contains("ROBOTELOS_MODELS_OLLAMA_URL=$($fake.Url)")) $r.Log
Check 'interpreter and narrator are set' ($r.Log -match 'ROBOTELOS_MODELS_INTERPRETER=qwen3:8b' -and $r.Log -match 'ROBOTELOS_MODELS_NARRATOR=gemma4:12b') $r.Log
Check 'leftover Azure and digest variables removed' ($r.Log -notmatch 'AZURE' -and $r.Log -notmatch 'DIGEST_KEY') $r.Log

# --- goal: model settings from the caller's environment ----------------------------------------------------------
Write-Host 'goal, settings from the environment'
$envModels = '{"models":[{"name":"env-interp:2b","model":"env-interp:2b"},{"name":"gemma4:12b","model":"gemma4:12b"},{"name":"param-narr:3b","model":"param-narr:3b"}]}'
$fake = Start-FakeOllama $envModels
try {
    $fromEnv = @{
        ROBOTELOS_MODELS_OLLAMA_URL   = $fake.Url
        ROBOTELOS_MODELS_INTERPRETER  = 'env-interp:2b'
        ROBOTELOS_MODELS_NARRATOR     = 'env-narr:9b'
    }
    $r = Invoke-Stack 'goal-env' @('-Agent', 'goal', '-Narrator', 'param-narr:3b') $fromEnv
}
finally { Stop-FakeOllama $fake }
Check 'environment: Ollama address taken from ROBOTELOS_MODELS_OLLAMA_URL' ($r.Log.Contains("ROBOTELOS_MODELS_OLLAMA_URL=$($fake.Url)")) "$($r.Out) $($r.Log)"
Check 'environment: interpreter taken from ROBOTELOS_MODELS_INTERPRETER' ($r.Log -match 'ROBOTELOS_MODELS_INTERPRETER=env-interp:2b') "$($r.Out) $($r.Log)"
Check 'environment: a given -Narrator wins over the environment' ($r.Log -match 'ROBOTELOS_MODELS_NARRATOR=param-narr:3b') "$($r.Out) $($r.Log)"

# --- parameter names ---------------------------------------------------------------------------------------------
Write-Host 'parameter names'
$r = Invoke-Stack 'misspelled' @('-Agnet', 'goal')
Check 'a misspelled parameter is refused before docker' ($r.Code -ne 0 -and $r.Out -match 'Agnet' -and $r.Log -eq '') "$($r.Out) $($r.Log)"

# --- done --------------------------------------------------------------------------------------------------------
Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
Write-Host ("judged-stack_test.ps1: {0} passed, {1} failed (PowerShell {2})" -f $script:passes, $script:failures, $PSVersionTable.PSVersion)
if ($script:failures -gt 0) { exit 1 }
exit 0
