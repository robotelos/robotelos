import { z } from 'zod';

/**
 * MCP Transport Types
 */
export const McpTransportTypeSchema = z.enum(['streamable_http', 'sse']);

export type McpTransportType = z.infer<typeof McpTransportTypeSchema>;

/**
 * MCP Authentication Types
 */
export const McpAuthTypeSchema = z.enum(['none', 'api_key', 'basic_auth']);

export type McpAuthType = z.infer<typeof McpAuthTypeSchema>;

/**
 * Update MCP Server Schema (for forms). The api key and the password are write only: the API never returns
 * them, and a field left empty keeps the stored one.
 */
export const UpdateMcpServerSchema = z.object({
  name: z.string().min(1, 'Name is required').max(255),
  title: z.string().max(255).optional(),
  description: z.string().optional(),
  url: z.string().url('Invalid URL'),
  transport_type: McpTransportTypeSchema,
  auth_type: McpAuthTypeSchema,
  api_key: z.string().optional(),
  header_name: z.string().optional(),
  username: z.string().optional(),
  password: z.string().optional(),
  forward_user_token: z.boolean().default(false),
});

export type UpdateMcpServerInput = z.infer<typeof UpdateMcpServerSchema>;
