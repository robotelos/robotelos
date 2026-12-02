# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

<#
.SYNOPSIS
  Lets MCP clients (Claude, Codex, ...) register themselves with Keycloak and get tokens the Robotelos MCP server accepts.

.DESCRIPTION
  The Robotelos MCP server is an OAuth resource server: it tells a client that the OIDC issuer is its authorization
  server, and it verifies the access tokens that issuer gives out (audience robotelos-api). The authorization server is
  Keycloak, so what an MCP client needs from Keycloak is done here, through the admin API, and can be run again:

    1. a client scope `robotelos-api` with an audience mapper, and made a default scope of the realm, so every client that
       registers gets tokens with the audience the MCP server and the Control API check;
    1b. the scopes of an MCP client: `mcp:read` is a default scope of the realm, so a client that registers itself can read and
       nothing else; `mcp:write` (which includes reading) is not a default of anything, a platform administrator gives it
       to one client by trusting it. The first-party `robotelos-cli` client gets both;
    1c. a service-account client for the platform administration page (default `robotelos-platform-admin`), with the roles
       to view and manage clients of this realm only, so the control plane can list, trust, block and delete the clients
       that registered;
    2. the anonymous "Trusted Hosts" client registration policy: the registration request may come from any host (an
       MCP client registers from wherever it runs), and the redirect URIs of a client must be on a trusted host.
       Everything else of the default policies stays: consent is required, the full scope is disabled, and the number
       of clients is limited.

  Keycloak serves the registration endpoint (Dynamic Client Registration, RFC 7591) and the authorization server
  metadata itself. Nothing here is a secret of the platform: the admin credentials are of your Keycloak.

.EXAMPLE
  scripts/keycloak-mcp-clients.ps1 -KeycloakUrl http://127.0.0.1:8081 -AdminPassword local-only-admin
#>
param(
  [string] $KeycloakUrl = 'http://127.0.0.1:8081',
  [string] $Realm = 'robotelos',
  [string] $AdminUser = 'admin',
  [string] $AdminPassword = $env:ROBOTELOS_KEYCLOAK_ADMIN_PASSWORD,
  [string] $Audience = 'robotelos-api',
  # Where the secret of the platform administration client is written (the control plane reads it); empty writes nothing.
  [string] $AdminClientSecretFile = '',
  [string] $AdminClientId = 'robotelos-platform-admin',
  # The hosts a registered client's redirect URIs may name: loopback for desktop clients such as Codex, and the hosted
  # clients you allow. Add the host of any other client you want to admit.
  [string[]] $TrustedHosts = @('localhost', '127.0.0.1', 'claude.ai', 'claude.com')
)

$ErrorActionPreference = 'Stop'
if (-not $AdminPassword) { throw 'Pass -AdminPassword or set ROBOTELOS_KEYCLOAK_ADMIN_PASSWORD.' }
$KeycloakUrl = $KeycloakUrl.TrimEnd('/')

$token = (Invoke-RestMethod -Method Post -Uri "$KeycloakUrl/realms/master/protocol/openid-connect/token" -Body @{
    client_id = 'admin-cli'; grant_type = 'password'; username = $AdminUser; password = $AdminPassword }).access_token
$headers = @{ Authorization = "Bearer $token" }
$admin = "$KeycloakUrl/admin/realms/$Realm"
function Invoke-KeycloakAdmin([string] $Method, [string] $Path, $Body = $null) {
  $request = @{ Method = $Method; Uri = "$admin$Path"; Headers = $headers; ContentType = 'application/json' }
  if ($null -ne $Body) { $request.Body = ($Body | ConvertTo-Json -Depth 10) }
  Invoke-RestMethod @request
}

# 1. The audience scope.
$scopes = Invoke-KeycloakAdmin GET '/client-scopes'
$scope = $scopes | Where-Object { $_.name -eq $Audience } | Select-Object -First 1
if (-not $scope) {
  Invoke-KeycloakAdmin POST '/client-scopes' @{
    name = $Audience; protocol = 'openid-connect'
    attributes = @{ 'include.in.token.scope' = 'true'; 'display.on.consent.screen' = 'true'; 'consent.screen.text' = 'Use Robotelos on your behalf' }
    protocolMappers = @(@{
        name = "$Audience-audience"; protocol = 'openid-connect'; protocolMapper = 'oidc-audience-mapper'
        config = @{ 'included.custom.audience' = $Audience; 'access.token.claim' = 'true'; 'id.token.claim' = 'false' } })
  } | Out-Null
  $scopes = Invoke-KeycloakAdmin GET '/client-scopes'
  $scope = $scopes | Where-Object { $_.name -eq $Audience } | Select-Object -First 1
  Write-Host "created the client scope $Audience"
}
$defaults = Invoke-KeycloakAdmin GET '/default-default-client-scopes'
if (-not ($defaults | Where-Object { $_.id -eq $scope.id })) {
  Invoke-KeycloakAdmin PUT "/default-default-client-scopes/$($scope.id)" | Out-Null
  Write-Host "made $Audience a default client scope of the realm"
}

# 1b. The scopes of an MCP client.
function Add-KeycloakScope([string] $Name, [string] $ConsentText, [bool] $RealmDefault) {
  $all = Invoke-KeycloakAdmin GET '/client-scopes'
  $found = $all | Where-Object { $_.name -eq $Name } | Select-Object -First 1
  if (-not $found) {
    Invoke-KeycloakAdmin POST '/client-scopes' @{
      name = $Name; protocol = 'openid-connect'
      attributes = @{ 'include.in.token.scope' = 'true'; 'display.on.consent.screen' = 'true'; 'consent.screen.text' = $ConsentText }
    } | Out-Null
    $all = Invoke-KeycloakAdmin GET '/client-scopes'
    $found = $all | Where-Object { $_.name -eq $Name } | Select-Object -First 1
    Write-Host "created the client scope $Name"
  }
  if ($RealmDefault) {
    $current = Invoke-KeycloakAdmin GET '/default-default-client-scopes'
    if (-not ($current | Where-Object { $_.id -eq $found.id })) {
      Invoke-KeycloakAdmin PUT "/default-default-client-scopes/$($found.id)" | Out-Null
      Write-Host "made $Name a default client scope of the realm"
    }
  }
  $found
}
$readScope = Add-KeycloakScope 'mcp:read' 'Read your Robotelos resources' $true
$writeScope = Add-KeycloakScope 'mcp:write' 'Change your Robotelos resources' $false

# The first-party CLI client may read and write.
$cliList = Invoke-KeycloakAdmin GET '/clients?clientId=robotelos-cli'
$cli = $cliList | Select-Object -First 1
if ($cli) {
  foreach ($s in @($readScope, $writeScope)) {
    Invoke-KeycloakAdmin PUT "/clients/$($cli.id)/default-client-scopes/$($s.id)" | Out-Null
  }
}

# 1c. The client of the platform administration page.
$adminList = Invoke-KeycloakAdmin GET "/clients?clientId=$AdminClientId"
$adminClient = $adminList | Select-Object -First 1
if (-not $adminClient) {
  Invoke-KeycloakAdmin POST '/clients' @{
    clientId = $AdminClientId; name = 'Robotelos platform administration'; enabled = $true; protocol = 'openid-connect'
    publicClient = $false; serviceAccountsEnabled = $true; standardFlowEnabled = $false; directAccessGrantsEnabled = $false
    description = 'Lists, trusts, blocks and deletes the OAuth clients that registered with this realm.'
  } | Out-Null
  $adminList = Invoke-KeycloakAdmin GET "/clients?clientId=$AdminClientId"
  $adminClient = $adminList | Select-Object -First 1
  Write-Host "created the client $AdminClientId"
}
# Keycloak 26 admin API wants the audience kc-admin-api on the token; the realm has a scope for it.
$allScopes = Invoke-KeycloakAdmin GET '/client-scopes'
$adminApiScope = $allScopes | Where-Object { $_.name -eq 'kc-admin-api' } | Select-Object -First 1
if ($adminApiScope) {
  Invoke-KeycloakAdmin PUT "/clients/$($adminClient.id)/default-client-scopes/$($adminApiScope.id)" | Out-Null
}
$serviceUser = Invoke-KeycloakAdmin GET "/clients/$($adminClient.id)/service-account-user"
$managementList = Invoke-KeycloakAdmin GET '/clients?clientId=realm-management'
$management = $managementList | Select-Object -First 1
$wanted = @('view-clients', 'manage-clients', 'query-clients')
$roles = @()
foreach ($roleName in $wanted) { $roles += Invoke-KeycloakAdmin GET "/clients/$($management.id)/roles/$roleName" }
Invoke-KeycloakAdmin POST "/users/$($serviceUser.id)/role-mappings/clients/$($management.id)" $roles | Out-Null
if ($AdminClientSecretFile) {
  $secret = Invoke-KeycloakAdmin GET "/clients/$($adminClient.id)/client-secret"
  Set-Content -Path $AdminClientSecretFile -Value $secret.value -NoNewline
  Write-Host "wrote the secret of $AdminClientId to $AdminClientSecretFile"
}

# 2. The anonymous registration policy.
$policies = Invoke-KeycloakAdmin GET '/components?type=org.keycloak.services.clientregistration.policy.ClientRegistrationPolicy' 
$policy = $policies | Where-Object { $_.providerId -eq 'trusted-hosts' -and $_.subType -eq 'anonymous' } | Select-Object -First 1
if (-not $policy) { throw 'the anonymous Trusted Hosts policy was not found' }
$policy.config = @{
  'trusted-hosts' = @($TrustedHosts)
  'host-sending-registration-request-must-match' = @('false')
  'client-uris-must-match' = @('true')
}
Invoke-KeycloakAdmin PUT "/components/$($policy.id)" $policy | Out-Null
Write-Host "anonymous registration: any sender; redirect URIs on $($TrustedHosts -join ', ')"
