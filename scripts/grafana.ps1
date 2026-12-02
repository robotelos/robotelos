# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Starts or stops the local Grafana stack with Robotelos's dashboards and alert rules, for Windows
# without make. See docs/architecture/observability.md.
#
#   pwsh scripts/grafana.ps1              # start and wait until it is healthy
#   pwsh scripts/grafana.ps1 -Stop        # stop and remove its container (the data goes with it)
#
# ROBOTELOS_GRAFANA_PORT, ROBOTELOS_OTLP_GRPC_PORT and ROBOTELOS_OTLP_HTTP_PORT change the published
# ports. -Project is the Compose project, so that the stack of one worktree is its own.

param(
    [switch]$Stop,
    [string]$Project = 'robotelos-grafana'
)

$ErrorActionPreference = 'Stop'
$file = Join-Path (Split-Path -Parent $PSScriptRoot) 'deploy/dev/docker-compose.yaml'
$compose = @('compose', '-p', $Project, '-f', $file, '--profile', 'telemetry')

if ($Stop) {
    & docker @compose down otel-lgtm
    exit $LASTEXITCODE
}

& docker @compose up -d --wait otel-lgtm
if ($LASTEXITCODE -ne 0) { throw "docker compose up failed with exit code $LASTEXITCODE" }

$port = if ($env:ROBOTELOS_GRAFANA_PORT) { $env:ROBOTELOS_GRAFANA_PORT } else { '3330' }
$otlp = if ($env:ROBOTELOS_OTLP_HTTP_PORT) { $env:ROBOTELOS_OTLP_HTTP_PORT } else { '4318' }
Write-Host "Grafana: http://127.0.0.1:$port (dashboards in the folder Robotelos)"
Write-Host "Send telemetry with OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:$otlp OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf"
