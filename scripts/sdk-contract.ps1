# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

<#
.SYNOPSIS
  Runs the contract test of the TypeScript client (sdk/control-api-ts) against the real Control API: PostgreSQL, the
  local Keycloak realm and the Go control plane (accounts role). No browser, Next.js, data plane or MCP process.

.DESCRIPTION
  Nothing is mocked. The stack part of scripts/ui-e2e.ps1 is repeated here, under its own Compose project and its own
  ports, and everything is removed afterwards (containers, volumes, processes), also when the test fails.
  The sign-in is a real OIDC login against Keycloak, done by the test itself (sdk/control-api-ts/contract/session.ts).
  Two ports are fixed by the realm (deploy/dev/keycloak/robotelos-realm.json): Keycloak answers as http://127.0.0.1:8081,
  which the admin seed below names as the issuer, and the sign-in may only return to one of the realm ports (3000, 3100 ... 3800). The
  control plane serves /api/v1 and /auth/callback on that one port (ROBOTELOS_CONTRACT_PORT, default 3700).
  It needs Docker, Go, Node 20 and pnpm. Every credential here is a disposable, published development value.

.EXAMPLE
  scripts/sdk-contract.ps1
#>
param()

$ErrorActionPreference = 'Stop'
$rng = [System.Security.Cryptography.RandomNumberGenerator]::Create() # works in Windows PowerShell 5.1 and PowerShell 7
$root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$project = if ($env:ROBOTELOS_CONTRACT_PROJECT) { $env:ROBOTELOS_CONTRACT_PROJECT } else { 'robotelos-sdkc' }
$postgresPort = if ($env:ROBOTELOS_CONTRACT_POSTGRES_PORT) { $env:ROBOTELOS_CONTRACT_POSTGRES_PORT } else { '54361' }
$keycloakPort = '8081' # the issuer the admin seed and the realm name
$webPort = if ($env:ROBOTELOS_CONTRACT_PORT) { $env:ROBOTELOS_CONTRACT_PORT } else { '3700' }
function Get-FreePort {
  $listener = [System.Net.Sockets.TcpListener]::new([System.Net.IPAddress]::Loopback, 0)
  $listener.Start()
  $port = $listener.LocalEndpoint.Port
  $listener.Stop()
  $port
}
$grpcPort = if ($env:ROBOTELOS_CONTRACT_GRPC_PORT) { $env:ROBOTELOS_CONTRACT_GRPC_PORT } else { Get-FreePort }
$work = Join-Path ([System.IO.Path]::GetTempPath()) "robotelos-sdkc-$PID"
New-Item -ItemType Directory -Force $work | Out-Null

$compose = @('compose', '-p', $project, '-f', (Join-Path $root 'deploy/dev/docker-compose.yaml'))
$env:ROBOTELOS_POSTGRES_PORT = $postgresPort
$env:ROBOTELOS_KEYCLOAK_PORT = $keycloakPort
$env:ROBOTELOS_KEYCLOAK_ORIGIN = "http://127.0.0.1:$keycloakPort"

function Wait-Until([string] $what, [scriptblock] $ready, [int] $seconds = 120) {
  $deadline = (Get-Date).AddSeconds($seconds)
  while ((Get-Date) -lt $deadline) {
    try { if (& $ready) { return } } catch { }
    Start-Sleep -Seconds 2
  }
  throw "Timed out waiting for $what."
}

function New-RandomKeyFile([string] $path) {
  $bytes = New-Object byte[] 32
  $rng.GetBytes($bytes)
  [Convert]::ToBase64String($bytes) | Set-Content -NoNewline $path
}

$controlPlane = $null
$failed = $true
$pushed = $false
try {
  Write-Host '== starting PostgreSQL and Keycloak'
  docker @compose up -d --wait postgres
  if ($LASTEXITCODE -ne 0) { throw 'PostgreSQL did not start' }
  docker @compose --profile web up -d keycloak
  if ($LASTEXITCODE -ne 0) { throw 'Keycloak did not start' }
  Wait-Until 'Keycloak' { (Invoke-WebRequest -UseBasicParsing "http://127.0.0.1:$keycloakPort/realms/robotelos/.well-known/openid-configuration").StatusCode -eq 200 } 180

  Write-Host '== applying the migrations'
  $env:ROBOTELOS_DATABASE_URL = "postgres://robotelos:local-only@127.0.0.1:$postgresPort/robotelos?sslmode=disable"
  Push-Location $root
  $pushed = $true
  go run ./cmd/robotelos db migrate up
  if ($LASTEXITCODE -ne 0) { throw 'migrations failed' }
  Get-Content -Raw deploy/dev/web-role.sql | docker @compose exec -T postgres psql -U robotelos -d robotelos -v ON_ERROR_STOP=1 | Out-Null
  if ($LASTEXITCODE -ne 0) { throw 'web roles failed' }
  # Give the published local Alex identity a stable Robotelos user id so the platform-admin allowlist matches it.
  $alexId = '5a0e6c1b-0c2d-4f0a-9d11-0000000000a1'
  $seedIdentitySql = "INSERT INTO robotelos_users (user_id, email, display_name) VALUES ('$alexId', 'alex@example.test', 'Alex Example') ON CONFLICT (user_id) DO NOTHING;`n" +
    "INSERT INTO robotelos_external_identities (issuer, subject, user_id, email, email_verified) VALUES ('http://127.0.0.1:8081/realms/robotelos', '$alexId', '$alexId', 'alex@example.test', true) ON CONFLICT (issuer, subject) DO NOTHING;"
  $seedIdentitySql | docker @compose exec -T postgres psql -U robotelos -d robotelos -v ON_ERROR_STOP=1 | Out-Null
  if ($LASTEXITCODE -ne 0) { throw 'local admin identity seed failed' }

  Write-Host '== starting the control plane'
  $exe = Join-Path $work $(if ($IsWindows -or $env:OS -eq 'Windows_NT') { 'controlplane.exe' } else { 'controlplane' })
  go build -o $exe ./cmd/robotelos-control-plane
  if ($LASTEXITCODE -ne 0) { throw 'build failed' }
  $jwtKey = Join-Path $work 'protocol-jwt.secret'
  $sealKey = Join-Path $work 'credential-seal.key'
  New-RandomKeyFile $jwtKey
  New-RandomKeyFile $sealKey
  $env:ROBOTELOS_CONTROLPLANE_ROLES = 'accounts'
  $env:ROBOTELOS_WEB_HTTP_ADDR = "127.0.0.1:$webPort"
  $env:ROBOTELOS_WEB_DATABASE_URL = "postgres://robotelos_web:local-only-web@127.0.0.1:$postgresPort/robotelos?sslmode=disable"
  $env:ROBOTELOS_CONTROL_DATABASE_URL = "postgres://robotelos:local-only@127.0.0.1:$postgresPort/robotelos?sslmode=disable"
  $env:ROBOTELOS_PLATFORM_ADMINS = $alexId
  $env:ROBOTELOS_WEB_OIDC_ISSUER = "http://127.0.0.1:$keycloakPort/realms/robotelos"
  $env:ROBOTELOS_WEB_OIDC_CLIENT_ID = 'robotelos-web'
  $env:ROBOTELOS_WEB_OIDC_CLIENT_SECRET = 'local-only-client-secret'
  $env:ROBOTELOS_WEB_OIDC_REDIRECT_URL = "http://127.0.0.1:$webPort/auth/callback"
  $env:ROBOTELOS_WEB_COOKIE_SECURE = 'false' # local HTTP only
  $env:ROBOTELOS_API_GRPC_ADDR = "127.0.0.1:$grpcPort"
  $env:ROBOTELOS_API_OIDC_AUDIENCE = 'robotelos-api'
  $env:ROBOTELOS_WEB_PUBLIC_URL = "http://127.0.0.1:$webPort"
  $pageTokenKey = New-Object byte[] 32
  $rng.GetBytes($pageTokenKey)
  $env:ROBOTELOS_API_PAGE_TOKEN_KEYS = [Convert]::ToBase64String($pageTokenKey)
  $env:ROBOTELOS_WEB_PROTOCOL_JWT_SECRET_FILE = $jwtKey
  $env:ROBOTELOS_WEB_PROTOCOL_JWT_ISSUER = 'robotelos-control'
  $env:ROBOTELOS_WEB_PROTOCOL_JWT_AUDIENCE = 'robotelos-gateway'
  $env:ROBOTELOS_WEB_CREDENTIAL_KEY_FILE = $sealKey
  $env:ROBOTELOS_WEB_SECRET_STORE_DIR = Join-Path $work 'secrets'
  $env:ROBOTELOS_ENVIRONMENT = 'test'
  $env:ROBOTELOS_MCP_EGRESS_ALLOW = 'localhost'
  $env:ROBOTELOS_MCP_EGRESS_ALLOW_HTTP = 'true'
  $log = Join-Path $work 'controlplane.log'
  $controlPlane = Start-Process -FilePath $exe -PassThru -NoNewWindow -RedirectStandardOutput $log -RedirectStandardError "$log.err"
  Wait-Until 'the control plane' { (Invoke-WebRequest -UseBasicParsing "http://127.0.0.1:$webPort/healthz").StatusCode -eq 200 } 60
  Pop-Location
  $pushed = $false

  Write-Host '== running the contract test'
  Push-Location (Join-Path $root 'sdk/control-api-ts')
  $pushed = $true
  pnpm install --frozen-lockfile
  if ($LASTEXITCODE -ne 0) { throw 'pnpm install failed' }
  $env:ROBOTELOS_CONTRACT_BASE_URL = "http://127.0.0.1:$webPort"
  pnpm contract
  $code = $LASTEXITCODE
  Pop-Location
  $pushed = $false
  $failed = ($code -ne 0)
  $script:exitCode = $code
}
finally {
  if ($pushed) { Pop-Location }
  $ErrorActionPreference = 'Continue' # Windows PowerShell 5.1 turns the stderr of docker into an error otherwise
  Write-Host '== stopping the stack'
  if ($controlPlane -and -not $controlPlane.HasExited) { Stop-Process -Id $controlPlane.Id -Force }
  if ($failed) {
    foreach ($file in @("$work/controlplane.log", "$work/controlplane.log.err")) {
      if (Test-Path $file) {
        Write-Host "-- $(Split-Path $file -Leaf) (tail)"
        Get-Content $file -Tail 25 -ErrorAction SilentlyContinue | ForEach-Object { Write-Host $_ }
      }
    }
  }
  docker @compose --profile web down -v 2>&1 | Out-Null
  Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
}
if ($null -ne $script:exitCode) { exit $script:exitCode }
