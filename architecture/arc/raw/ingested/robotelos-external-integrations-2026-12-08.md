# Robotelos external integrations (2026-12-08)

Extract from the robotelos repository at commit 5fc2486, collected to capture the external
interfaces of the context. Each line names the evidence.

## Model providers
- runtime/dataplane/models/config.go: providers `ollama` (default, "a model server that the operator runs", ROBOTELOS_MODELS_OLLAMA_URL) and `azure` (Azure OpenAI v1 API, ROBOTELOS_MODELS_AZURE_ENDPOINT, ROBOTELOS_MODELS_AZURE_API_KEY). Model roles: interpreter, narrator, planner, react. The API key comes from the environment only and is redacted when printed.
- ADR 0009: Genkit Go is the model, tool, MCP and skills layer, one model step at a time.

## MCP servers (outbound) and MCP clients (inbound)
- ADR 0020/0024/0025: `react` runs call MCP tools; server address and credential come from the release store and a secret reference; servers with forwardUserToken fail closed (needs_live_session).
- cmd/robotelos-mcp-server, ROBOTELOS_MCP_HTTP_ADDR, ROBOTELOS_MCP_OIDC_ISSUER, ROBOTELOS_MCP_PUBLIC_URL: Robotelos offers its Control API as an MCP server to AI assistants (docs/architecture/mcp-clients.md).

## Identity provider (OIDC)
- ADR 0007: identity from an external OIDC provider, Keycloak by default; Robotelos stores no passwords.
- ROBOTELOS_WEB_OIDC_ISSUER, ROBOTELOS_API_OIDC_AUDIENCE (control plane), ROBOTELOS_GATEWAY_JWT_ISSUER and ROBOTELOS_GATEWAY_JWT_JWKS_URL (gateway), ROBOTELOS_INTAKE_ISSUER/JWKS_URL (fleet intake), ROBOTELOS_MCP_OIDC_ISSUER.

## Secret and key backend
- ADR 0005 (AWS KMS, Secrets Manager), ADR 0016 (OpenBao, Transit). runtime/controlplane/internal/signingkeys/openbao, runtime/internal/fleetsecrets. docs/architecture/design-secrets.md: write through a signed single-use grant to the fleet intake.

## Capability providers (effect services)
- ROBOTELOS_ENGINE_RESTAURANT_URL, ROBOTELOS_ENGINE_TAXI_URL (runtime/dataplane/engine_role.go): demo booking services; the devstack points them at a sandbox. Effects carry an idempotency key; ambiguous outcomes are UNKNOWN (ADR 0002, PRD acceptance outcome 6).

## Voice: LiveKit and speech
- voice/README.md: a person in a call (WebRTC through LiveKit) talks to an agent; LIVEKIT_URL, LIVEKIT_API_KEY, LIVEKIT_API_SECRET; agent dispatch; captions on the data channel.
- voice/provider: VOICE_PROVIDER = livekit-inference (default, LiveKit Inference STT and TTS over WebSocket) or speaches (local, OpenAI-compatible endpoints).
- runtime/controlplane/internal/server/accounts.go: ROBOTELOS_ELEVENLABS_API_BASE_URL feeds the control plane's voice catalog.

## Execution host
- ROBOTELOS_SUBSTRATE_ADDRESS, ROBOTELOS_SUBSTRATE_TOKEN(_FILE), ROBOTELOS_SUBSTRATE_INGRESS_ADDRESS; runtime/dataplane/internal/execution/hosts/substrate. ADR 0001, ADR 0022: Agent Substrate is the first sandbox provider.

## Telemetry backend
- OTEL_EXPORTER_OTLP_ENDPOINT and the standard OTEL_* variables; docs/architecture/observability.md; deploy/helm/robotelos-observability-dev.

## Kubernetes API
- ADR 0034: the fleet agent's Kubernetes adapter writes AgentRuntimePool.spec; the operator reconciles Deployments, Services and HPAs.

## Container registry
- ADR 0037, deploy/helm/*/values.yaml: images ghcr.io/robotelos/<name>, charts oci://ghcr.io/robotelos/charts/<chart>.

## Not built (for the record)
- Channel gateways for WhatsApp, Teams and telephony: "later" (docs/architecture/deployment-units.md).
- Tenant backend for party identity by token exchange: ADR 0036, target, nothing built.
