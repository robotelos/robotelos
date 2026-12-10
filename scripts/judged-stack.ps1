# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# A throwaway local stack for a judged run of robotelos-load: PostgreSQL and the Grafana stack in
# containers, and the gateway in this window: with the mock agent by default, or with -Agent goal the goal
# agent backed by a local Ollama. See docs/architecture/benchmarks.md.
#
#   pwsh scripts/judged-stack.ps1          # start; stays in the foreground, Ctrl-C ends the gateway
#   pwsh scripts/judged-stack.ps1 -Stop    # remove the containers, their data and the generated files
#   pwsh scripts/judged-stack.ps1 -StoreDelay "update=250ms"
#                                          # a devtools build with one store operation (view, update
#                                          # or create) slowed on purpose
#   pwsh scripts/judged-stack.ps1 -Agent goal
#                                          # the goal agent (id concierge) with models of a local Ollama
#                                          # (-OllamaUrl, -Interpreter, -Narrator); checked before anything starts.
#                                          # A parameter not given takes ROBOTELOS_MODELS_OLLAMA_URL,
#                                          # ROBOTELOS_MODELS_INTERPRETER or ROBOTELOS_MODELS_NARRATOR when set.
#
# The tokens and database passwords are generated at each start, written below -Dir (outside the
# repository) and not printed. ROBOTELOS_POSTGRES_PORT, ROBOTELOS_GRAFANA_PORT, ROBOTELOS_OTLP_GRPC_PORT,
# ROBOTELOS_OTLP_HTTP_PORT,
# ROBOTELOS_JUDGED_HTTP_PORT and ROBOTELOS_JUDGED_GRPC_PORT change the ports.

[CmdletBinding()]
param(
    [switch]$Stop,
    [string]$Project = 'robotelos-judged',
    [string]$Dir = (Join-Path ([IO.Path]::GetTempPath()) 'robotelos-judged'),
    [string]$StoreDelay = '',
    [ValidateSet('mock', 'goal')]
    [string]$Agent = 'mock',
    [string]$OllamaUrl = 'http://127.0.0.1:11434',
    [string]$Interpreter = 'qwen3:8b',
    [string]$Narrator = 'gemma4:12b'
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$compose = @('compose', '-p', $Project, '-f', (Join-Path $root 'deploy/dev/docker-compose.yaml'), '--profile', 'telemetry')
$exe = Join-Path $Dir 'dataplane.exe'

function Port($name, $default) {
    $v = [Environment]::GetEnvironmentVariable($name)
    if ($v) { $v } else { $default }
}

function Secret {
    $bytes = New-Object byte[] 24
    [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
    -join ($bytes | ForEach-Object { $_.ToString('x2') })
}

function Check($what) {
    if ($LASTEXITCODE -ne 0) { throw "$what failed with exit code $LASTEXITCODE" }
}

if ($Stop) {
    Get-Process dataplane -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $exe } | Stop-Process -Force
    & docker @compose down -v
    Check 'docker compose down'
    if (Test-Path $Dir) { Remove-Item -Recurse -Force $Dir }
    exit 0
}

$pg = Port 'ROBOTELOS_POSTGRES_PORT' '54339'
$env:ROBOTELOS_POSTGRES_PORT = $pg
$grafana = Port 'ROBOTELOS_GRAFANA_PORT' '3330'
$otlp = Port 'ROBOTELOS_OTLP_HTTP_PORT' '4318'
$http = Port 'ROBOTELOS_JUDGED_HTTP_PORT' '8797'

# Ollama names a model without a tag as <name>:latest.
function ModelKey($name) {
    if ($name.Contains(':')) { $name } else { "${name}:latest" }
}

# The goal agent needs a reachable Ollama with both models. Checked before any container starts.
if ($Agent -eq 'goal') {
    # A parameter that was given wins; otherwise the caller's environment; otherwise the default.
    foreach ($p in @(@('OllamaUrl', 'ROBOTELOS_MODELS_OLLAMA_URL'), @('Interpreter', 'ROBOTELOS_MODELS_INTERPRETER'),
            @('Narrator', 'ROBOTELOS_MODELS_NARRATOR'))) {
        $v = [Environment]::GetEnvironmentVariable($p[1])
        if (-not $PSBoundParameters.ContainsKey($p[0]) -and $v -and $v.Trim()) { Set-Variable -Name $p[0] -Value $v.Trim() }
    }
    $base = $OllamaUrl.TrimEnd('/')
    try { $listed = Invoke-RestMethod -Uri "$base/api/tags" -Method Get -TimeoutSec 5 -UseBasicParsing }
    catch { throw "Ollama is not reachable at ${base}: $($_.Exception.Message). Start it (ollama serve) or name another address with -OllamaUrl." }
    $have = @($listed.models | ForEach-Object { ModelKey ([string]$_.name); ModelKey ([string]$_.model) })
    $missing = @($Interpreter, $Narrator | Select-Object -Unique | Where-Object { $have -notcontains (ModelKey $_) })
    if ($missing.Count -gt 0) {
        $pull = ($missing | ForEach-Object { "ollama pull $_" }) -join '; '
        throw "Ollama at $base lacks the model(s) $($missing -join ', '). Run: $pull"
    }
    # Set here, before anything starts, so that a value left in the shell (an Azure provider and key) cannot select
    # another model server. Only the gateway role runs: the interpreter and narrator work inside its turn.
    # Runs the goal agent submits to the engine stay unexecuted.
    foreach ($name in 'ROBOTELOS_MODELS_AZURE_ENDPOINT', 'ROBOTELOS_MODELS_AZURE_API_KEY',
        'ROBOTELOS_MODELS_AZURE_API_VERSION', 'ROBOTELOS_MODELS_DIGEST_KEY') {
        Remove-Item "Env:$name" -ErrorAction SilentlyContinue
    }
    $env:ROBOTELOS_GATEWAY_AGENT = 'goal'
    $env:ROBOTELOS_MODELS_PROVIDER = 'ollama'
    $env:ROBOTELOS_MODELS_OLLAMA_URL = $base
    $env:ROBOTELOS_MODELS_INTERPRETER = $Interpreter
    $env:ROBOTELOS_MODELS_NARRATOR = $Narrator
}

New-Item -ItemType Directory -Force $Dir | Out-Null
& docker @compose up -d --wait postgres otel-lgtm
Check 'docker compose up'

Push-Location $root
try {
    $env:ROBOTELOS_DATABASE_URL = "postgres://robotelos:local-only@127.0.0.1:$pg/robotelos?sslmode=disable"
    & go run ./cmd/robotelos-migrate
    Check 'migrate'
    Remove-Item Env:ROBOTELOS_DATABASE_URL
    $tags = @()
    if ($StoreDelay) { $tags = @('-tags', 'devtools') }
    & go build @tags -o $exe ./cmd/robotelos-data-plane
    Check 'go build'
}
finally { Pop-Location }

$app = Secret
$worker = Secret
$sql = "DROP ROLE IF EXISTS svc_gateway; DROP ROLE IF EXISTS svc_engine;
CREATE ROLE svc_gateway LOGIN PASSWORD '$app' IN ROLE robotelos_app;
CREATE ROLE svc_engine LOGIN PASSWORD '$worker' IN ROLE robotelos_worker;"
$sql | & docker @compose exec -T postgres psql -q -U robotelos -d robotelos -v ON_ERROR_STOP=1
Check 'create the database roles'

$token = Secret
$tokens = Join-Path $Dir 'tokens.json'
$tokenFile = Join-Path $Dir 'token.txt'
$targets = Join-Path $Dir 'targets.yaml'
[IO.File]::WriteAllText($tokens, "{`"tokens`":{`"$token`":{`"id`":`"par_load`",`"account`":`"acct_load`",`"display`":`"Load`"}}}")
[IO.File]::WriteAllText($tokenFile, $token)
[IO.File]::WriteAllText($targets, @"
targets:
  judged-local:
    environment: local
    url: ws://127.0.0.1:$http/v1/ws
    token-file: '$tokenFile'
    disposable: true
    grafana:
      url: http://127.0.0.1:$grafana
"@)

$env:ROBOTELOS_DATAPLANE_ROLES = 'gateway'
$env:ROBOTELOS_GATEWAY_DATABASE_URL = "postgres://svc_gateway:$app@127.0.0.1:$pg/robotelos?sslmode=disable"
$env:ROBOTELOS_GATEWAY_WORKER_DATABASE_URL = "postgres://svc_engine:$worker@127.0.0.1:$pg/robotelos?sslmode=disable"
$env:ROBOTELOS_GATEWAY_TOKENS_FILE = $tokens
$env:ROBOTELOS_GATEWAY_HTTP_ADDR = "127.0.0.1:$http"
$grpc = Port 'ROBOTELOS_JUDGED_GRPC_PORT' '8798'
$env:ROBOTELOS_GATEWAY_GRPC_ADDR = "127.0.0.1:$grpc"
if ($Agent -eq 'mock') { $env:ROBOTELOS_GATEWAY_AGENT = 'mock' }
# The generator drives everything as one principal.
$env:ROBOTELOS_GATEWAY_COMMAND_RATE = 'off'
$env:ROBOTELOS_GATEWAY_MAX_CONNECTIONS_PER_PRINCIPAL = 'off'
$env:ROBOTELOS_GATEWAY_MAX_SUBSCRIPTIONS_PER_CONNECTION = 'off'
$env:OTEL_EXPORTER_OTLP_ENDPOINT = "http://127.0.0.1:$otlp"
$env:OTEL_EXPORTER_OTLP_PROTOCOL = 'http/protobuf'
$env:OTEL_METRIC_EXPORT_INTERVAL = '5000'
# Set or cleared at every start, so that a value left in the shell has no effect.
Remove-Item Env:ROBOTELOS_DEVTOOLS_STORE_DELAY -ErrorAction SilentlyContinue
if ($StoreDelay) {
    $env:ROBOTELOS_DEVTOOLS_STORE_DELAY = $StoreDelay
    $out = 'stress-runs-slowed'
    Write-Host "SLOWED ON PURPOSE: $StoreDelay. These runs must never be among those a baseline is accepted from."
}
else { $out = 'stress-runs' }

Write-Host "When the gateway has started, in another window from the repository root:"
if ($Agent -eq 'goal') {
    # --agent is refused with --suite: the goal agent is judged one single run at a time.
    Write-Host "  go run -buildvcs=true ./cmd/robotelos-load --judge --targets '$targets' --target judged-local --transport ws --agent concierge --scenario fanout --out $out"
}
else {
    Write-Host "  go run -buildvcs=true ./cmd/robotelos-load --judge --targets '$targets' --target judged-local --transport ws --suite smoke --out $out"
}
& $exe
