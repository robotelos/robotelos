type AuthConfig = Record<string, unknown>;

const AUTH_CONFIG_VALUE_ALIASES: Record<string, readonly string[]> = {
  apiKey: ['apiKey', 'api_key', 'gatewayApiKey', 'gateway_api_key'],
  apiMode: ['apiMode', 'api_mode'],
  apiVersion: ['apiVersion', 'api_version'],
  baseURL: [
    'baseURL',
    'baseUrl',
    'base_url',
    'endpoint',
    'gatewayUrl',
    'gateway_url',
  ],
  deploymentName: ['deploymentName', 'deployment_name'],
  organization: ['organization', 'org'],
  project: ['project'],
  resourceName: ['resourceName', 'resource_name'],
  useDeploymentBasedUrls: [
    'useDeploymentBasedUrls',
    'use_deployment_based_urls',
  ],
};

const METADATA_AUTH_CONFIG_FALLBACK_KEYS = [
  'apiMode',
  'apiVersion',
  'baseURL',
  'baseUrl',
  'base_url',
  'deploymentName',
  'deployment_name',
  'endpoint',
  'gatewayProvider',
  'gateway_provider',
  'gatewayUrl',
  'gateway_url',
  'resourceName',
  'resource_name',
  'useDeploymentBasedUrls',
  'use_deployment_based_urls',
] as const;

function snakeCaseKey(key: string) {
  return key.replace(/([a-z0-9])([A-Z])/g, '$1_$2').toLowerCase();
}

function authConfigAliasesFor(key: string) {
  return AUTH_CONFIG_VALUE_ALIASES[key] ?? [key, snakeCaseKey(key)];
}

function stringValue(config: AuthConfig, key: string) {
  const value = config[key];

  return typeof value === 'string' ? value : '';
}

export function getAuthConfigStringValue(
  config: AuthConfig | undefined,
  key: string,
) {
  if (!config) {
    return '';
  }

  for (const alias of authConfigAliasesFor(key)) {
    const value = stringValue(config, alias);

    if (value) {
      return value;
    }
  }

  return '';
}

export function canonicalizeAuthConfigForSubmit(config: AuthConfig) {
  const next = { ...config };
  const apiKey = getAuthConfigStringValue(next, 'apiKey');
  const baseURL = getAuthConfigStringValue(next, 'baseURL');

  if (apiKey && typeof next.apiKey !== 'string') {
    next.apiKey = apiKey;
  }

  if (baseURL && typeof next.baseURL !== 'string') {
    next.baseURL = baseURL;
  }

  return next;
}

export function mergeAuthConfigMetadataFallbacks(
  authConfig: AuthConfig | null | undefined,
  metadata: AuthConfig | null | undefined,
) {
  const next = { ...(authConfig ?? {}) };

  if (!metadata) {
    return next;
  }

  for (const key of METADATA_AUTH_CONFIG_FALLBACK_KEYS) {
    if (next[key] !== undefined) {
      continue;
    }

    const value = metadata[key];

    if (typeof value === 'string' || typeof value === 'boolean') {
      next[key] = value;
    }
  }

  return next;
}

export function removeAuthConfigAliases(config: AuthConfig, key: string) {
  const next = { ...config };

  for (const alias of authConfigAliasesFor(key)) {
    delete next[alias];
  }

  return next;
}
