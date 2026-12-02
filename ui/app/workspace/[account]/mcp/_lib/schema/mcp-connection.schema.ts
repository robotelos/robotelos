import { z } from 'zod';

import { McpTransportTypeSchema } from './mcp-server.schema';

const emptyStringToUndefined = <T extends z.ZodTypeAny>(schema: T) =>
  z.preprocess((value) => {
    if (typeof value === 'string' && value.trim().length === 0) {
      return undefined;
    }

    return value;
  }, schema.optional());

const McpConnectionBaseSchema = z.object({
  name: z.string().min(1).max(255),
  title: emptyStringToUndefined(z.string().max(255)),
  description: emptyStringToUndefined(z.string()),
  url: z.string().url(),
  transport_type: McpTransportTypeSchema.default('streamable_http'),
  // The environment of the server's first binding, which holds the address: "all" is the default binding, which
  // serves every environment that has none of its own.
  environment_name: z.enum(['dev', 'stg', 'prod', 'all']).default('prod'),
  forward_user_token: z.boolean().default(false),
});

const CreateMcpApiKeyConnectionSchema = McpConnectionBaseSchema.extend({
  auth_type: z.literal('api_key'),
  api_key: z.string().min(1),
  header_name: emptyStringToUndefined(z.string().min(1)),
});

const CreateMcpBasicAuthConnectionSchema = McpConnectionBaseSchema.extend({
  auth_type: z.literal('basic_auth'),
  username: z.string().min(1),
  password: z.string().min(1),
});

const CreateMcpNoAuthConnectionSchema = McpConnectionBaseSchema.extend({
  auth_type: z.literal('none'),
});

/**
 * Canonical auth contract for connection-layer creation.
 * This is intentionally discriminated by `auth_type` so each auth mode has a
 * stable payload shape for UI, server actions, and vault credential storage.
 */
export const CreateMcpConnectionSchema = z.discriminatedUnion('auth_type', [
  CreateMcpApiKeyConnectionSchema,
  CreateMcpBasicAuthConnectionSchema,
  CreateMcpNoAuthConnectionSchema,
]);

export type CreateMcpConnectionInput = z.infer<
  typeof CreateMcpConnectionSchema
>;
