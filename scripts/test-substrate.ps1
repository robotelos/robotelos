# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

$ErrorActionPreference = 'Stop'

$environmentNames = @(
    'GOCACHE',
    'ROBOTELOS_SUBSTRATE_ADDRESS',
    'ROBOTELOS_SUBSTRATE_SERVER_NAME',
    'ROBOTELOS_SUBSTRATE_CA_FILE',
    'ROBOTELOS_SUBSTRATE_TOKEN_FILE',
    'ROBOTELOS_SUBSTRATE_ATESPACE',
    'ROBOTELOS_SUBSTRATE_TEMPLATE_ATESPACE',
    'ROBOTELOS_SUBSTRATE_TEMPLATE_NAME',
    'ROBOTELOS_SUBSTRATE_INGRESS_ADDRESS'
)
$previousEnvironment = @{}
foreach ($name in $environmentNames) {
    $value = Get-Item "Env:$name" -ErrorAction SilentlyContinue
    $previousEnvironment[$name] = if ($value) { $value.Value } else { $null }
}

$goCommand = Get-Command go -ErrorAction SilentlyContinue
if ($goCommand) {
    $go = $goCommand.Source
} elseif (Test-Path 'C:\Program Files\Go\bin\go.exe') {
    $go = 'C:\Program Files\Go\bin\go.exe'
} else {
    throw 'Go was not found. Pass it on PATH or install Go 1.27.3.'
}

$credentialId = [Guid]::NewGuid().ToString('N')
$caPath = Join-Path $env:TEMP "robotelos-substrate-ca-$credentialId.pem"
$tokenPath = Join-Path $env:TEMP "robotelos-substrate-token-$credentialId.txt"
$utf8NoBom = New-Object System.Text.UTF8Encoding($false)

try {
    $ca = (& wsl.exe -e bash -lc 'kubectl get clustertrustbundles -l podcert.ate.dev/canarying=live -o json | jq -er ".items[] | select(.spec.signerName == \"servicedns.podcert.ate.dev/identity\") | .spec.trustBundle"') -join "`n"
    if ($LASTEXITCODE -ne 0 -or [string]::IsNullOrWhiteSpace($ca)) {
        throw 'Could not read the Substrate serving CA from WSL.'
    }
    $token = (& wsl.exe -e bash -lc 'kubectl create token -n ate-system ate-client --audience api.ate-system.svc --duration=10m') -join ''
    if ($LASTEXITCODE -ne 0 -or [string]::IsNullOrWhiteSpace($token)) {
        throw 'Could not mint a short-lived token for the local Substrate development identity.'
    }

    [System.IO.File]::WriteAllText($caPath, "$ca`n", $utf8NoBom)
    [System.IO.File]::WriteAllText($tokenPath, $token.Trim(), $utf8NoBom)

    $env:GOCACHE = Join-Path $env:TEMP 'robotelos-cache'
    $env:ROBOTELOS_SUBSTRATE_ADDRESS = '127.0.0.1:18443'
    $env:ROBOTELOS_SUBSTRATE_SERVER_NAME = 'api.ate-system.svc'
    $env:ROBOTELOS_SUBSTRATE_CA_FILE = $caPath
    $env:ROBOTELOS_SUBSTRATE_TOKEN_FILE = $tokenPath
    $env:ROBOTELOS_SUBSTRATE_ATESPACE = 'ate-demo-counter'
    $env:ROBOTELOS_SUBSTRATE_TEMPLATE_ATESPACE = 'ate-demo-counter'
    $env:ROBOTELOS_SUBSTRATE_TEMPLATE_NAME = 'counter'
    $env:ROBOTELOS_SUBSTRATE_INGRESS_ADDRESS = '127.0.0.1:18444'

    Write-Host 'Running the uncached Substrate lifecycle test against the local cluster...'
    & $go test -count=1 ./runtime/dataplane/internal/execution/hosts/substrate -run '^TestSubstrateLifecycle$' -v
    if ($LASTEXITCODE -ne 0) {
        throw "Substrate lifecycle test failed with exit code $LASTEXITCODE."
    }
} finally {
    Remove-Item -LiteralPath $caPath, $tokenPath -Force -ErrorAction SilentlyContinue
    foreach ($name in $environmentNames) {
        if ($null -eq $previousEnvironment[$name]) {
            Remove-Item "Env:$name" -ErrorAction SilentlyContinue
        } else {
            Set-Item "Env:$name" $previousEnvironment[$name]
        }
    }
    Remove-Variable ca, token -ErrorAction SilentlyContinue
}
