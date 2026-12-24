# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Measures the language-model steps on a local model and compares them with the committed baselines (robotelos/robotelos#912). It reports
# only: nothing is changed in the repository, and nothing leaves this computer.
#
#   pwsh scripts/eval-nightly.ps1                 # measure this checkout
#   pwsh scripts/eval-nightly.ps1 -Update         # first move this checkout to origin/main; for a checkout of its own, on no branch
#   pwsh scripts/eval-nightly.ps1 -Only planner   # only the evaluations whose name contains the word
#
# It starts an Ollama server of its own, on its own port and with a context window that holds the longest prompt, and stops it again. A
# server that is running already is not touched. A server with a small window cuts a prompt without an error, so a run with a cut prompt
# is reported as INVALID. A run in which the model could not be reached is FAILED, whatever its numbers say.
#
# Another -Model is measured and compared with nothing: the baselines are of qwen3:8b.
#
# The reports and summary.md are in -Out, one folder for each run; the last 30 are kept.
# Exit codes: 0 nothing got worse, 1 something got worse, 2 a run failed or is invalid.

param(
    [switch]$Update,
    [string]$Only = '',
    [string]$Model = 'qwen3:8b',
    [int]$Context = 16384,
    [int]$Port = 11435,
    [string]$Out = (Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) 'robotelos-evals')
)

$ErrorActionPreference = 'Stop'
# A run that stops early has failed; without this PowerShell would end with 1, which means worse.
trap { Write-Output "FAILED: $_"; exit 2 }
$Out = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Out) # a relative folder is one of the caller's
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

# The evaluations: k is that of the baseline, because reports with another k are not compared.
$evals = @(
    @{ Name = 'interpreter-dev'; Target = 'interpreter'; Data = 'interpreter'; Set = 'dev'; K = 3; Baseline = 'interpreter-qwen3-8b-dev' }
    @{ Name = 'interpreter-held'; Target = 'interpreter'; Data = 'interpreter'; Set = 'held'; K = 3; Baseline = 'interpreter-qwen3-8b-held' }
    @{ Name = 'interpreter-handoff-dev'; Target = 'interpreter'; Data = 'interpreter-handoff'; Set = 'dev'; K = 3; Baseline = 'interpreter-handoff-qwen3-8b-dev' }
    @{ Name = 'interpreter-handoff-held'; Target = 'interpreter'; Data = 'interpreter-handoff'; Set = 'held'; K = 3; Baseline = 'interpreter-handoff-qwen3-8b-held' }
    @{ Name = 'narrator'; Target = 'narrator'; Data = 'narrator'; Set = ''; K = 2; Baseline = 'narrator-qwen3-8b' }
    @{ Name = 'narrator-proactive'; Target = 'narrator'; Data = 'narrator-proactive'; Set = ''; K = 3; Baseline = 'narrator-proactive-qwen3-8b' }
    @{ Name = 'planner'; Target = 'planner'; Data = 'planner'; Set = ''; K = 2; Baseline = 'planner-qwen3-8b' }
    @{ Name = 'planner-proactive'; Target = 'planner'; Data = 'planner-proactive'; Set = ''; K = 3; Baseline = 'planner-proactive-qwen3-8b' }
    @{ Name = 'chooser'; Target = 'chooser'; Data = 'chooser'; Set = ''; K = 3; Baseline = '' } # this target compares with no baseline yet
    @{ Name = 'options'; Target = 'chooser'; Data = 'options'; Set = ''; K = 3; Baseline = '' }
) | Where-Object { $_.Name -like "*$Only*" }
$baselineModel = 'qwen3:8b'
if (-not $evals) { throw "no evaluation is named like '$Only'" }

if ($Update) {
    if (git symbolic-ref -q HEAD) { throw '-Update is for a checkout of its own on no branch: git worktree add --detach <folder> origin/main' }
    if (git status --porcelain) { throw '-Update needs a checkout without changes' }
    git fetch --quiet origin main
    if ($LASTEXITCODE) { throw 'git fetch failed' }
    git checkout --quiet --detach origin/main
    if ($LASTEXITCODE) { throw 'git checkout failed' }
}

$run = Join-Path $Out (Get-Date -Format 'yyyy-MM-dd_HHmmss')
New-Item -ItemType Directory -Force -Path $run | Out-Null
$exe = Join-Path $run 'robotelos-eval.exe'
if (Get-Command mise -ErrorAction SilentlyContinue) {
    mise exec -- go build -o $exe ./evalkit/cmd/robotelos-eval
} else {
    go build -o $exe ./evalkit/cmd/robotelos-eval
}
if ($LASTEXITCODE) { throw 'the build of robotelos-eval failed' }

$url = "http://127.0.0.1:$Port"
$log = Join-Path $run 'ollama.log'
if (Get-NetTCPConnection -LocalPort $Port -State Listen -ErrorAction SilentlyContinue) { throw "port $Port is in use" }

# The server reads its settings from the environment it is started with; this process ends with the script, so nothing stays set.
$env:OLLAMA_HOST = "127.0.0.1:$Port"
$env:OLLAMA_CONTEXT_LENGTH = "$Context"
$env:OLLAMA_NUM_PARALLEL = '1'
# The server shares the models folder with the one of the owner. Without this it deletes the parts of an unfinished download at its start.
$env:OLLAMA_NOPRUNE = '1'
# The evaluations read the same settings as the runtime: these make sure that every prompt stays on this computer.
$env:ROBOTELOS_MODELS_PROVIDER = 'ollama'
$env:ROBOTELOS_MODELS_TIMEOUT = ''
$env:ROBOTELOS_MODELS_NUM_CTX = "$Context"
$server = Start-Process ollama -ArgumentList 'serve' -PassThru -WindowStyle Hidden -RedirectStandardError $log -RedirectStandardOutput (Join-Path $run 'ollama.out.log')

function Get-CutPrompts {
    @(Select-String -Path $log -Pattern 'truncating input prompt' -SimpleMatch).Count
}

$worse = $false
$broken = $false
$rows = @()
try {
    $names = $null
    foreach ($try in 1..30) {
        try { $names = (Invoke-RestMethod "$url/api/tags" -TimeoutSec 5).models.name; break } catch { Start-Sleep -Seconds 1 }
    }
    if ($names -notcontains $Model) { throw "Ollama does not answer on $url or does not have $Model" }

    foreach ($e in $evals) {
        $report = Join-Path $run "$($e.Name).json"
        $text = Join-Path $run "$($e.Name).txt"
        $arguments = @($e.Target, '--url', $url, '--model', $Model, '--data', "evalkit/testdata/$($e.Data).json", '--k', $e.K, '--out', $report)
        if ($e.Set) { $arguments += @('--set', $e.Set) }
        $baseline = "evalkit/testdata/baselines/$($e.Baseline).json"
        $compared = $e.Baseline -and $Model -eq $baselineModel
        if ($compared -and -not (Test-Path $baseline)) { throw "the baseline $baseline is missing" }
        if ($compared) {
            # A small model does not answer the same way every time: one case more or less, which is K runs, says nothing. What must
            # never happen (evalkit.Guards, and work made or missed wrongly) has no tolerance.
            $tolerance = @('--tol-unusable', $e.K)
            if ($e.Target -eq 'interpreter') {
                $cases = @((Get-Content -Raw -Encoding utf8 "evalkit/testdata/$($e.Data).json" | ConvertFrom-Json).cases | Where-Object { $_.set -eq $e.Set }).Count
                $one = [math]::Ceiling(10000 / $cases) / 10000 # rounded up, so that one case is within it
                $tolerance += @('--tol-exact', $one.ToString([cultureinfo]::InvariantCulture))
            } else {
                $tolerance += @('--tol-failed', $e.K)
            }
            $arguments += @('--baseline', $baseline) + $tolerance
        }

        $cutBefore = Get-CutPrompts
        $started = Get-Date
        # Standard error of a program is no error of the script: the exit code says how it went.
        $ErrorActionPreference = 'Continue'
        & $exe @arguments *> $text
        $code = $LASTEXITCODE
        $ErrorActionPreference = 'Stop'
        $cut = (Get-CutPrompts) - $cutBefore
        $minutes = [math]::Round(((Get-Date) - $started).TotalMinutes, 1)

        # The evaluation counts a call that failed as an unusable answer and goes on; a server that died would look like a worse model.
        $lost = 0
        if (Test-Path $report) { $lost = ([regex]::Matches((Get-Content -Raw $report), '"TECHNICAL_ERROR"')).Count }

        if ($lost -gt 0) { $result = "FAILED: $lost calls did not reach the model"; $broken = $true }
        elseif ($cut -gt 0) { $result = "INVALID: $cut prompts were cut"; $broken = $true }
        elseif ($code -eq 0 -and $compared) { $result = 'not worse' }
        elseif ($code -eq 0) { $result = 'measured, no baseline' }
        elseif ($code -eq 1) { $result = 'WORSE'; $worse = $true }
        else { $result = "FAILED with exit code $code"; $broken = $true }
        $rows += "| $($e.Name) | $result | $minutes | [$($e.Name).txt]($($e.Name).txt) |"
        Write-Output "$($e.Name): $result"
    }
} catch {
    $broken = $true
    $rows += "| (the run) | FAILED: $_ | | |"
    Write-Output "FAILED: $_"
} finally {
    # The model runs in a child of the server: end both, and only these.
    if (-not $server.HasExited) { taskkill /PID $server.Id /T /F | Out-Null }
    Remove-Item $exe -ErrorAction SilentlyContinue
    @(
        "# Evaluations of $(Get-Date -Format 'yyyy-MM-dd HH:mm')", ''
        "Commit $(git rev-parse --short HEAD), model $Model, context $Context tokens.", ''
        '| Evaluation | Result | Minutes | Details |', '|---|---|---|---|'
    ) + $rows | Set-Content -Encoding utf8 (Join-Path $run 'summary.md')
    # Only folders that this script made are removed: they have its kind of name and its summary. One that is in use is left for the next run.
    Get-ChildItem $Out -Directory |
        Where-Object { $_.Name -match '^\d{4}-\d{2}-\d{2}_\d{6}$' -and (Test-Path (Join-Path $_.FullName 'summary.md')) } |
        Sort-Object Name -Descending | Select-Object -Skip 30 | Remove-Item -Recurse -Force -ErrorAction SilentlyContinue
}

Write-Output "Summary: $(Join-Path $run 'summary.md')"
if ($broken) { exit 2 }
if ($worse) { exit 1 }
exit 0
