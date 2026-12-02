import type {
  AgentReleaseContextContract,
  VariableCatalogEntry,
} from '@robotelos/domain';

import { TemplateVariable } from '../types';

const DEFAULT_REQUEST_EXAMPLE = {
  accountId: '550e8400-e29b-41d4-a716-446655440000',
  userId: '7c9e6679-7425-40de-944b-e07fc1f90ae7',
  agentReleaseId: 'agent-v1-prod',
  environmentName: 'prod',
  channelId: 'web',
  threadId: 'thread-abc123',
  metadata: {
    userAgent: 'Mozilla/5.0',
    locale: 'en-US',
    sessionStart: '2026-02-14T15:00:00Z',
  },
};

const DEFAULT_RUNTIME_EXAMPLE = {
  flags: {
    escalationRequired: false,
  },
};

function isRecord(value: unknown): value is Record<string, unknown> {
  return Boolean(value) && typeof value === 'object' && !Array.isArray(value);
}

function inferType(value: unknown) {
  switch (typeof value) {
    case 'number':
      return 'number';
    case 'boolean':
      return 'boolean';
    default:
      return 'string';
  }
}

function describePath(path: string) {
  if (path.startsWith('request.')) {
    return `Agent request context variable at ${path}`;
  }

  if (path.startsWith('runtime.')) {
    return `Agent runtime context variable at ${path}`;
  }

  return `Template variable at ${path}`;
}

function flattenSchemaVariables(
  schema: unknown,
  prefix: string,
  variables: TemplateVariable[],
) {
  if (!isRecord(schema)) {
    return;
  }

  const properties = isRecord(schema.properties)
    ? (schema.properties as Record<string, unknown>)
    : undefined;

  if (!properties || Object.keys(properties).length === 0) {
    if (prefix) {
      variables.push({
        name: prefix,
        type:
          schema.type === 'number' || schema.type === 'integer'
            ? 'number'
            : schema.type === 'boolean'
              ? 'boolean'
              : 'string',
        description:
          typeof schema.description === 'string'
            ? schema.description
            : describePath(prefix),
      });
    }
    return;
  }

  for (const [key, value] of Object.entries(properties)) {
    const path = prefix ? `${prefix}.${key}` : key;
    flattenSchemaVariables(value, path, variables);
  }
}

function flattenExampleVariables(
  example: unknown,
  prefix: string,
  variables: TemplateVariable[],
) {
  if (!isRecord(example)) {
    if (prefix) {
      variables.push({
        name: prefix,
        type: inferType(example),
        description: describePath(prefix),
        mockValue: example,
      });
    }
    return;
  }

  for (const [key, value] of Object.entries(example)) {
    const path = prefix ? `${prefix}.${key}` : key;
    variables.push({
      name: path,
      type: isRecord(value) ? 'object' : inferType(value),
      description: describePath(path),
      mockValue: value,
    });
    flattenExampleVariables(value, path, variables);
  }
}

function pushCatalogVariables(
  catalog: VariableCatalogEntry[] | undefined,
  variables: TemplateVariable[],
) {
  for (const item of catalog ?? []) {
    variables.push({
      name: item.path,
      type: item.valueType ?? 'string',
      description: item.description ?? describePath(item.path),
    });
  }
}

function dedupeVariables(variables: TemplateVariable[]) {
  const deduped = new Map<string, TemplateVariable>();

  for (const variable of variables) {
    deduped.set(variable.name, {
      ...(deduped.get(variable.name) ?? {}),
      ...variable,
    });
  }

  return [...deduped.values()];
}

export const DEFAULT_AGENT_CONTEXT_VARIABLES: TemplateVariable[] =
  dedupeVariables([
    {
      name: 'request',
      type: 'object',
      description: 'Invocation-derived context available to prompts and skills',
      mockValue: DEFAULT_REQUEST_EXAMPLE,
    },
    {
      name: 'runtime',
      type: 'object',
      description: 'Execution-derived context available to prompts and skills',
      mockValue: DEFAULT_RUNTIME_EXAMPLE,
    },
    {
      name: 'request.accountId',
      type: 'string (UUID)',
      description: 'Unique identifier for the tenant account',
      mockValue: DEFAULT_REQUEST_EXAMPLE.accountId,
    },
    {
      name: 'request.userId',
      type: 'string (UUID)',
      description: 'Authenticated user identifier',
      mockValue: DEFAULT_REQUEST_EXAMPLE.userId,
    },
    {
      name: 'request.agentReleaseId',
      type: 'string',
      description: 'Deployed agent release identifier',
      mockValue: DEFAULT_REQUEST_EXAMPLE.agentReleaseId,
    },
    {
      name: 'request.environmentName',
      type: 'string',
      description: 'Environment name carried by the request context',
      mockValue: DEFAULT_REQUEST_EXAMPLE.environmentName,
    },
    {
      name: 'request.channelId',
      type: 'string',
      description: 'Communication channel identifier',
      mockValue: DEFAULT_REQUEST_EXAMPLE.channelId,
    },
    {
      name: 'request.threadId',
      type: 'string',
      description: 'Conversation thread identifier',
      mockValue: DEFAULT_REQUEST_EXAMPLE.threadId,
    },
    {
      name: 'request.metadata.locale',
      type: 'string',
      description: 'Locale value inside request metadata',
      mockValue: DEFAULT_REQUEST_EXAMPLE.metadata.locale,
    },
    {
      name: 'runtime.flags.escalationRequired',
      type: 'boolean',
      description: 'Example runtime-derived feature flag',
      mockValue: DEFAULT_RUNTIME_EXAMPLE.flags.escalationRequired,
    },
  ]);

export const MASTRA_REQUEST_CONTEXT_VARIABLES = DEFAULT_AGENT_CONTEXT_VARIABLES;

export function buildTemplateVariablesFromContextContract(
  contract?: AgentReleaseContextContract | null,
): TemplateVariable[] {
  if (!contract) {
    return DEFAULT_AGENT_CONTEXT_VARIABLES;
  }

  const variables: TemplateVariable[] = [
    {
      name: 'request',
      type: 'object',
      description: 'Invocation-derived context available to prompts and skills',
      mockValue: contract.request.example ?? DEFAULT_REQUEST_EXAMPLE,
    },
    {
      name: 'runtime',
      type: 'object',
      description: 'Execution-derived context available to prompts and skills',
      mockValue: contract.runtime?.example ?? DEFAULT_RUNTIME_EXAMPLE,
    },
  ];

  flattenSchemaVariables(contract.request.schema, 'request', variables);
  flattenExampleVariables(contract.request.example, 'request', variables);

  if (contract.runtime) {
    flattenSchemaVariables(contract.runtime.schema, 'runtime', variables);
    flattenExampleVariables(contract.runtime.example, 'runtime', variables);
  }

  pushCatalogVariables(contract.catalog, variables);

  return dedupeVariables(variables);
}

/**
 * Generate default mock data from variable definitions.
 */
export function generateMockData(
  variables: TemplateVariable[],
): Record<string, unknown> {
  const mockData: Record<string, unknown> = {};

  for (const variable of variables) {
    if (variable.mockValue === undefined) {
      continue;
    }

    const parts = variable.name.split('.');
    let current: Record<string, unknown> = mockData;

    for (let i = 0; i < parts.length - 1; i += 1) {
      const part = parts[i];

      if (!part) {
        continue;
      }

      if (!current[part] || typeof current[part] !== 'object') {
        current[part] = {};
      }

      current = current[part] as Record<string, unknown>;
    }

    const lastPart = parts[parts.length - 1];
    if (lastPart) {
      current[lastPart] = variable.mockValue;
    }
  }

  return mockData;
}
