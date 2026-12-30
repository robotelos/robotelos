# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

<#
.SYNOPSIS
  Runs the browser tests of ui/ against the real stack: PostgreSQL, the local Keycloak realm, the Go control plane
  (accounts role) and the gateway with its mock agent, with the Next.js dev server started by Playwright.

.DESCRIPTION
  Nothing is mocked. The script starts the containers of deploy/dev under its own Compose project, applies
  the migrations, starts the control plane, runs `pnpm exec playwright test` with the arguments given, and
  removes everything afterwards (the containers and their volumes), also when the tests fail.
  It also starts the mock MCP server of the repository (runtime/cmd/mcpmock, port 3030, the address the MCP
  tests of the prototype expect) and lets the control plane call it (ROBOTELOS_MCP_EGRESS_ALLOW=localhost over
  plain HTTP): a server of a customer is otherwise only called over https and never at a local address.
  It needs Docker, Go and pnpm. Every credential here is a disposable, published development value.

.EXAMPLE
  scripts/ui-e2e.ps1
  scripts/ui-e2e.ps1 e2e/models --project=live
#>
param(
  [Parameter(ValueFromRemainingArguments = $true)]
  [string[]] $PlaywrightArgs
)

$ErrorActionPreference = 'Stop'
$root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$project = if ($env:ROBOTELOS_E2E_PROJECT) { $env:ROBOTELOS_E2E_PROJECT } else { 'robotelos-e2e' }
$postgresPort = if ($env:ROBOTELOS_E2E_POSTGRES_PORT) { $env:ROBOTELOS_E2E_POSTGRES_PORT } else { '54339' }
$keycloakPort = if ($env:ROBOTELOS_E2E_KEYCLOAK_PORT) { $env:ROBOTELOS_E2E_KEYCLOAK_PORT } else { '8081' }
$webPort = if ($env:ROBOTELOS_E2E_API_PORT) { $env:ROBOTELOS_E2E_API_PORT } else { '8090' }
$protocolPort = if ($env:ROBOTELOS_E2E_PROTOCOL_PORT) { $env:ROBOTELOS_E2E_PROTOCOL_PORT } else { '8787' }
$mcpPort = if ($env:ROBOTELOS_E2E_MCP_PORT) { $env:ROBOTELOS_E2E_MCP_PORT } else { '3030' } # the MCP tests of the prototype expect 3030
# The realm lists the ports 3000, 3100 ... 3600 among its redirect URIs: another port cannot sign in.
$uiPort = if ($env:ROBOTELOS_E2E_UI_PORT) { $env:ROBOTELOS_E2E_UI_PORT } else { '3000' }
function Get-FreePort {
  $listener = [System.Net.Sockets.TcpListener]::new([System.Net.IPAddress]::Loopback, 0)
  $listener.Start()
  $port = $listener.LocalEndpoint.Port
  $listener.Stop()
  $port
}
# The control plane's native API, which the Robotelos MCP server forwards to, and that MCP server: free ports, since a
# developer's own MCP server often holds the usual one. ($mcpPort is the mock MCP server of the tests.)
$grpcPort = if ($env:ROBOTELOS_E2E_GRPC_PORT) { $env:ROBOTELOS_E2E_GRPC_PORT } else { Get-FreePort }
$robotelosMcpPort = if ($env:ROBOTELOS_E2E_ROBOTELOS_MCP_PORT) { $env:ROBOTELOS_E2E_ROBOTELOS_MCP_PORT } else { Get-FreePort }
$work = Join-Path ([System.IO.Path]::GetTempPath()) "robotelos-e2e-$PID"
New-Item -ItemType Directory -Force $work | Out-Null

$compose = @('compose', '-p', $project, '-f', (Join-Path $root 'deploy/dev/docker-compose.yaml'))
$env:ROBOTELOS_POSTGRES_PORT = $postgresPort
$env:ROBOTELOS_KEYCLOAK_PORT = $keycloakPort
$env:ROBOTELOS_KEYCLOAK_ORIGIN = "http://127.0.0.1:$keycloakPort" # the issuer Keycloak names itself by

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
  [System.Security.Cryptography.RandomNumberGenerator]::Fill($bytes)
  [Convert]::ToBase64String($bytes) | Set-Content -NoNewline $path
}

$controlPlane = $null
$mcpMock = $null
$protocolServer = $null
$failed = $true
try {
  Write-Host '== starting PostgreSQL and Keycloak'
  docker @compose up -d --wait postgres
  docker @compose --profile web up -d keycloak
  Wait-Until 'Keycloak' { (Invoke-WebRequest -UseBasicParsing "http://127.0.0.1:$keycloakPort/realms/robotelos/.well-known/openid-configuration").StatusCode -eq 200 } 180

  Write-Host '== applying the migrations'
  $env:ROBOTELOS_DATABASE_URL = "postgres://robotelos:local-only@127.0.0.1:$postgresPort/robotelos?sslmode=disable"
  Push-Location $root
  go run ./cmd/robotelos-migrate up
  if ($LASTEXITCODE -ne 0) { throw 'migrations failed' }
  Get-Content -Raw deploy/dev/web-role.sql | docker @compose exec -T postgres psql -U robotelos -d robotelos -v ON_ERROR_STOP=1 | Out-Null
  if ($LASTEXITCODE -ne 0) { throw 'web roles failed' }
  # Give the published local Alex identity a stable Robotelos user id so the local
  # platform-admin allowlist matches the principal the Control API authenticates.
  $alexId = '5a0e6c1b-0c2d-4f0a-9d11-0000000000a1'
  $seedIdentitySql = "INSERT INTO robotelos_users (user_id, email, display_name) VALUES ('$alexId', 'alex@example.test', 'Alex Example') ON CONFLICT (user_id) DO NOTHING;`n" +
    "INSERT INTO robotelos_external_identities (issuer, subject, user_id, email, email_verified) VALUES ('http://127.0.0.1:$keycloakPort/realms/robotelos', '$alexId', '$alexId', 'alex@example.test', true) ON CONFLICT (issuer, subject) DO NOTHING;"
  $seedIdentitySql | docker @compose exec -T postgres psql -U robotelos -d robotelos -v ON_ERROR_STOP=1 | Out-Null
  if ($LASTEXITCODE -ne 0) { throw 'local admin identity seed failed' }
  # The fleet of the gateway below. A conversation token names the environment (dev) and this fleet, and the control plane
  # issues one only for an active fleet granted to the account. The tests create Projects as they go, so in this test
  # database (and only here) a trigger grants the fleet to every account, the existing ones and the new ones.
  $fleetId = '00000000-0000-4000-8000-00000000e2e0'
  $fleetSql = @"
INSERT INTO fleets (id, name, fleet_class) VALUES ('$fleetId', 'ui-e2e', 'nonprod') ON CONFLICT (id) DO NOTHING;
INSERT INTO fleet_account_grants (fleet_id, account_id) SELECT '$fleetId', id FROM accounts ON CONFLICT DO NOTHING;
CREATE OR REPLACE FUNCTION ui_e2e_grant_fleet() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER AS `$`$
BEGIN
  INSERT INTO fleet_account_grants (fleet_id, account_id) VALUES ('$fleetId', NEW.id) ON CONFLICT DO NOTHING;
  RETURN NEW;
END `$`$;
DROP TRIGGER IF EXISTS ui_e2e_grant_fleet ON accounts;
CREATE TRIGGER ui_e2e_grant_fleet AFTER INSERT ON accounts FOR EACH ROW EXECUTE FUNCTION ui_e2e_grant_fleet();
"@
  $fleetSql | docker @compose exec -T postgres psql -U robotelos -d robotelos -v ON_ERROR_STOP=1 | Out-Null
  if ($LASTEXITCODE -ne 0) { throw 'the fleet of the gateway could not be seeded' }

  Write-Host '== starting the control plane'
  $exe = Join-Path $work $(if ($IsWindows -or $env:OS -eq 'Windows_NT') { 'controlplane.exe' } else { 'controlplane' })
  go build -o $exe ./cmd/robotelos-control-plane
  if ($LASTEXITCODE -ne 0) { throw 'build failed' }
  $jwtKey = Join-Path $work 'protocol-jwt.secret'
  $sealKey = Join-Path $work 'credential-seal.key'
  New-RandomKeyFile $jwtKey
  New-RandomKeyFile $sealKey

  Write-Host '== letting MCP clients register with Keycloak'
  # Dynamic client registration, the robotelos-api audience and the client that administers the registered clients, as an
  # operator does it (scripts/keycloak-mcp-clients.ps1).
  $mcpAdminSecret = Join-Path $work 'mcp-admin-client.secret'
  & (Join-Path $PSScriptRoot 'keycloak-mcp-clients.ps1') -KeycloakUrl "http://127.0.0.1:$keycloakPort" -AdminPassword 'local-only-admin' -AdminClientSecretFile $mcpAdminSecret | Out-Host
  $env:ROBOTELOS_MCP_ADMIN_CLIENT_ID = 'robotelos-platform-admin'
  $env:ROBOTELOS_MCP_ADMIN_CLIENT_SECRET_FILE = $mcpAdminSecret
  $env:ROBOTELOS_CONTROLPLANE_ROLES = 'accounts'
  $env:ROBOTELOS_WEB_HTTP_ADDR = "127.0.0.1:$webPort"
  $env:ROBOTELOS_WEB_DATABASE_URL = "postgres://robotelos_web:local-only-web@127.0.0.1:$postgresPort/robotelos?sslmode=disable"
  # The local Alex identity is a platform admin for the copied admin UI journeys.
  # The API still checks this configured subject on every admin operation.
  $env:ROBOTELOS_CONTROL_DATABASE_URL = "postgres://robotelos:local-only@127.0.0.1:$postgresPort/robotelos?sslmode=disable"
  $env:ROBOTELOS_PLATFORM_ADMINS = $alexId
  # A meter that is down: the usage, plan and billing services exist, and every meter call is refused (port 9 on the loopback
  # has no listener). The allowance spec (e2e/admin/usage-allowance.live.spec.ts) saves an allowance while the meter is down. No
  # meter is called at startup, and no other live spec reaches the meter.
  $env:ROBOTELOS_OPENMETER_URL = 'http://127.0.0.1:9'
  $env:ROBOTELOS_WEB_OIDC_ISSUER = "http://127.0.0.1:$keycloakPort/realms/robotelos"
  $env:ROBOTELOS_WEB_OIDC_CLIENT_ID = 'robotelos-web'
  $env:ROBOTELOS_WEB_OIDC_CLIENT_SECRET = 'local-only-client-secret'
  $env:ROBOTELOS_WEB_OIDC_REDIRECT_URL = "http://127.0.0.1:$uiPort/auth/callback"
  $env:ROBOTELOS_WEB_COOKIE_SECURE = 'false' # local HTTP only
  # The native gRPC API (CLI and MCP): it verifies the access tokens of Keycloak, audience robotelos-api.
  $env:ROBOTELOS_API_GRPC_ADDR = "127.0.0.1:$grpcPort"
  $env:ROBOTELOS_API_OIDC_AUDIENCE = 'robotelos-api'
  $env:ROBOTELOS_WEB_PUBLIC_URL = "http://127.0.0.1:$webPort"
  $pageTokenKey = New-Object byte[] 32
  [System.Security.Cryptography.RandomNumberGenerator]::Fill($pageTokenKey)
  $env:ROBOTELOS_API_PAGE_TOKEN_KEYS = [Convert]::ToBase64String($pageTokenKey)
  $env:ROBOTELOS_WEB_PROTOCOL_JWT_SECRET_FILE = $jwtKey
  $env:ROBOTELOS_WEB_PROTOCOL_JWT_ISSUER = 'robotelos-control'
  $env:ROBOTELOS_WEB_PROTOCOL_JWT_AUDIENCE = 'robotelos-gateway'
  # The credential intake: the key and the directory of the development secret store are set together, and the file
  # store only starts where the environment says development or test.
  $env:ROBOTELOS_WEB_CREDENTIAL_KEY_FILE = $sealKey
  $env:ROBOTELOS_WEB_SECRET_STORE_DIR = Join-Path $work 'secrets'
  $env:ROBOTELOS_ENVIRONMENT = 'test'
  # The platform calls the MCP servers of an account: only a local development stack may reach a local address.
  $env:ROBOTELOS_MCP_EGRESS_ALLOW = 'localhost'
  $env:ROBOTELOS_MCP_EGRESS_ALLOW_HTTP = 'true'
  $log = Join-Path $work 'controlplane.log'
  $controlPlane = Start-Process -FilePath $exe -PassThru -NoNewWindow -RedirectStandardOutput $log -RedirectStandardError "$log.err"
  Wait-Until 'the control plane' { (Invoke-WebRequest -UseBasicParsing "http://127.0.0.1:$webPort/healthz").StatusCode -eq 200 } 60

  Write-Host '== starting the MCP server'
  $mcpExe = Join-Path $work $(if ($IsWindows -or $env:OS -eq 'Windows_NT') { 'robotelos-mcp.exe' } else { 'robotelos-mcp' })
  go build -o $mcpExe ./cmd/robotelos-mcp-server
  if ($LASTEXITCODE -ne 0) { throw 'MCP server build failed' }
  $env:ROBOTELOS_MCP_HTTP_ADDR = "127.0.0.1:$robotelosMcpPort"
  $env:ROBOTELOS_MCP_PUBLIC_URL = "http://127.0.0.1:$robotelosMcpPort"
  $env:ROBOTELOS_MCP_API_ADDR = "127.0.0.1:$grpcPort"
  $env:ROBOTELOS_MCP_OIDC_ISSUER = "http://127.0.0.1:$keycloakPort/realms/robotelos"
  $env:ROBOTELOS_MCP_OIDC_AUDIENCE = 'robotelos-api'
  $mcpLog = Join-Path $work 'mcp.log'
  $mcpServer = Start-Process -FilePath $mcpExe -PassThru -NoNewWindow -RedirectStandardOutput $mcpLog -RedirectStandardError "$mcpLog.err"
  Wait-Until 'the MCP server' { (Invoke-WebRequest -UseBasicParsing "http://127.0.0.1:$robotelosMcpPort/healthz").StatusCode -eq 200 } 30

  Write-Host '== starting the gateway'
  # The data plane in its gateway role (deploy/gateway/README.md) on the same database, with the mock agent. It accepts the
  # conversation tokens the control plane issues (the same secret file, issuer and audience): the playground talks to it
  # through the UI's /robocop proxy. HTTP and server sent events only; gRPC is off. Its login roles are those of
  # deploy/dev/web-role.sql.
  $protoExe = Join-Path $work $(if ($IsWindows -or $env:OS -eq 'Windows_NT') { 'dataplane.exe' } else { 'dataplane' })
  go build -o $protoExe ./cmd/robotelos-data-plane
  if ($LASTEXITCODE -ne 0) { throw 'gateway build failed' }
  $env:ROBOTELOS_DATAPLANE_ROLES = 'gateway'
  $env:ROBOTELOS_GATEWAY_AGENT = 'mock'
  $env:ROBOTELOS_GATEWAY_MOCK_AGENT_DELAY = '50ms'
  $env:ROBOTELOS_GATEWAY_DATABASE_URL = $env:ROBOTELOS_WEB_DATABASE_URL
  $env:ROBOTELOS_GATEWAY_WORKER_DATABASE_URL = "postgres://robotelos_gateway_worker:local-only-worker@127.0.0.1:$postgresPort/robotelos?sslmode=disable"
  $env:ROBOTELOS_GATEWAY_JWT_SECRET_FILE = $jwtKey
  $env:ROBOTELOS_GATEWAY_JWT_ISSUER = $env:ROBOTELOS_WEB_PROTOCOL_JWT_ISSUER
  $env:ROBOTELOS_GATEWAY_JWT_AUDIENCE = $env:ROBOTELOS_WEB_PROTOCOL_JWT_AUDIENCE
  # A token is accepted only for this gateway's environment and fleet (HS256 is allowed in dev, never in prod).
  $env:ROBOTELOS_GATEWAY_ENVIRONMENT = 'dev'
  $env:ROBOTELOS_GATEWAY_FLEET_ID = $fleetId
  $env:ROBOTELOS_GATEWAY_HTTP_ADDR = "127.0.0.1:$protocolPort"
  $env:ROBOTELOS_GATEWAY_GRPC_ADDR = 'off'
  $protoLog = Join-Path $work 'gateway.log'
  $protocolServer = Start-Process -FilePath $protoExe -PassThru -NoNewWindow -RedirectStandardOutput $protoLog -RedirectStandardError "$protoLog.err"
  Wait-Until 'the gateway' { (Invoke-WebRequest -UseBasicParsing "http://127.0.0.1:$protocolPort/readyz").StatusCode -eq 200 } 60

  Write-Host '== starting the mock MCP server'
  $mockExe = Join-Path $work $(if ($IsWindows -or $env:OS -eq 'Windows_NT') { 'mcpmock.exe' } else { 'mcpmock' })
  go build -o $mockExe ./runtime/cmd/mcpmock
  if ($LASTEXITCODE -ne 0) { throw 'mcpmock build failed' }
  $mockLog = Join-Path $work 'mcpmock.log'
  $env:MCP_MOCK_ADDR = "127.0.0.1:$mcpPort"
  $env:E2E_MCP_SERVER_PORT = $mcpPort # e2e/mcp/support/mcp-api.ts
  $mcpMock = Start-Process -FilePath $mockExe -PassThru -NoNewWindow -RedirectStandardOutput $mockLog -RedirectStandardError "$mockLog.err"
  Wait-Until 'the mock MCP server' { (Invoke-WebRequest -UseBasicParsing "http://127.0.0.1:$mcpPort/health").StatusCode -eq 200 } 30

  Write-Host '== running the browser tests'
  Pop-Location
  # The UI imports the TypeScript client of the Control API, whose dist/ is built, not committed. pnpm keeps a copy of
  # it in ui/node_modules, so the UI is installed again after the build.
  Write-Host '== building the Control API client and installing the UI'
  Push-Location (Join-Path $root 'sdk/control-api-ts')
  pnpm install --frozen-lockfile --config.strict-dep-builds=false
  if ($LASTEXITCODE -ne 0) { throw 'installing the Control API client failed' }
  pnpm build
  if ($LASTEXITCODE -ne 0) { throw 'building the Control API client failed' }
  Pop-Location
  Push-Location (Join-Path $root 'ui')
  pnpm install --frozen-lockfile
  if ($LASTEXITCODE -ne 0) { throw 'installing the UI failed' }
  $env:ROBOTELOS_WEB_API_URL = "http://127.0.0.1:$webPort"
  $env:ROBOTELOS_WEB_ORIGIN = "http://127.0.0.1:$uiPort"
  $env:ROBOTELOS_UI_PORT = $uiPort
  # The UI proxies /robocop to the gateway; the playground lists the mock agent because this control plane serves no agents yet.
  $env:ROBOTELOS_PROTOCOL_URL = "http://127.0.0.1:$protocolPort"
  $env:ROBOTELOS_E2E_PROTOCOL_PORT = $protocolPort # playwright.config.ts gives the Next.js server its protocol address from this
  # The tests that sign their own conversation tokens (e2e/playground, lib/robocop/conformance.test.ts) sign as the control plane does.
  $env:ROBOTELOS_E2E_PROTOCOL_JWT_SECRET_FILE = $jwtKey
  $env:ROBOTELOS_E2E_PROTOCOL_JWT_ISSUER = $env:ROBOTELOS_WEB_PROTOCOL_JWT_ISSUER
  $env:ROBOTELOS_E2E_PROTOCOL_JWT_AUDIENCE = $env:ROBOTELOS_WEB_PROTOCOL_JWT_AUDIENCE
  # The gateway's environment and fleet: the Next.js server asks for tokens for them, the tests sign with them.
  $env:ROBOTELOS_E2E_PROTOCOL_ENVIRONMENT = 'dev'
  $env:ROBOTELOS_E2E_PROTOCOL_FLEET_ID = $fleetId
  # The live playground needs the mock agent configured. The `gateway` project has a test of the page with no agent to talk
  # to, which only runs without it: set ROBOTELOS_E2E_NO_CONFIGURED_AGENTS=1 for a run of that project alone.
  if (-not $env:ROBOTELOS_E2E_NO_CONFIGURED_AGENTS) { $env:NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS = '[{"id":"mock","name":"Mock agent"}]' }
  $env:PLAYWRIGHT_LIVE_BASE_URL = "http://127.0.0.1:$uiPort"
  $env:ROBOTELOS_E2E_POSTGRES_CONTAINER = "$project-postgres-1" # e2e/support/stack.ts looks into the database through it
  $env:ROBOTELOS_E2E_MCP_URL = "http://127.0.0.1:$robotelosMcpPort"
  $env:ROBOTELOS_E2E_KEYCLOAK_URL = "http://127.0.0.1:$keycloakPort"
  $conformanceCode = 0
  if ($env:ROBOTELOS_E2E_CONFORMANCE) {
    # The contract test of the TypeScript client needs this gateway and no browser; it runs only when asked for.
    Write-Host '== running the contract test of the protocol client'
    pnpm exec vitest run lib/robocop/conformance.test.ts
    $conformanceCode = $LASTEXITCODE
  }
  pnpm exec playwright test @PlaywrightArgs
  $code = $LASTEXITCODE
  if ($code -eq 0) { $code = $conformanceCode }
  Pop-Location
  $failed = ($code -ne 0)
  $script:exitCode = $code
}
finally {
  Write-Host '== stopping the stack'
  if ($controlPlane -and -not $controlPlane.HasExited) { Stop-Process -Id $controlPlane.Id -Force }
  if ($mcpMock -and -not $mcpMock.HasExited) { Stop-Process -Id $mcpMock.Id -Force }
  if ($mcpServer -and -not $mcpServer.HasExited) { Stop-Process -Id $mcpServer.Id -Force }
  if ($protocolServer -and -not $protocolServer.HasExited) { Stop-Process -Id $protocolServer.Id -Force }
  if ($failed) {
    # The reason a request failed is in the log of the control plane, not in the browser.
    foreach ($file in @("$work/controlplane.log", "$work/controlplane.log.err", "$work/gateway.log", "$work/gateway.log.err", "$work/mcp.log", "$work/mcp.log.err")) {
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
