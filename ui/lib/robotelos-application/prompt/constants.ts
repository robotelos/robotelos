import type { PromptArg } from '@robotelos/domain/prompt';

/**
 * Well-known requestContext arguments injected by agent-runtime into every prompt render.
 * Prompts with `features.hasRequestContext = true` can use these variables.
 *
 * Consumers (template editor, playground) import this constant to display
 * the request-context args alongside prompt-specific args.
 */
export const REQUEST_CONTEXT_ARGS: PromptArg[] = [
  {
    name: 'request.accountId',
    description: 'Tenant account ID (UUID)',
    required: true,
  },
  {
    name: 'request.userId',
    description: 'Authenticated user ID (UUID)',
    required: true,
  },
  {
    name: 'request.agentReleaseId',
    description: 'Deployed agent release identifier',
    required: true,
  },
  {
    name: 'request.environmentName',
    description: 'Deployment environment (dev / stg / prod)',
    required: true,
  },
  {
    name: 'request.channelId',
    description: 'Communication channel (web / app / whatsapp / ivr / a2a)',
    required: true,
  },
  {
    name: 'request.threadId',
    description: 'Conversation thread ID',
    required: false,
  },
  {
    name: 'request.metadata',
    description: 'Custom metadata object passed by the caller',
    required: false,
  },
  {
    name: 'runtime',
    description: 'Execution-derived runtime context',
    required: false,
  },
];

/**
 * Generate sample mock data from a list of PromptArgs.
 * The returned object has one entry per arg, keyed by name,
 * with a placeholder string as the value.
 */
export function generateMockDataFromArgs(
  args: PromptArg[],
): Record<string, string> {
  return Object.fromEntries(
    args.map((arg) => {
      const placeholder = `[${arg.name}]`;
      return [arg.name, placeholder];
    }),
  );
}
