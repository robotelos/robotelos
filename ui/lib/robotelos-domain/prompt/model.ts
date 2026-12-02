import type { ContextDependency } from '../shared/context-contract.js';

/**
 * MCP PromptArgument — describes a variable that callers must/can supply when rendering a prompt.
 * Aligns with the MCP spec: https://spec.modelcontextprotocol.io/specification/client/prompts/
 */
export interface PromptArg {
  name: string;
  description: string;
  required: boolean;
}

/** A single content block within a PromptMessage (text only for now). */
export interface PromptMessageContent {
  type: 'text';
  text: string; // Handlebars template string
}

/**
 * MCP-aligned message with a role and one or more content blocks.
 * Stored in `prompt_versions.messages` as jsonb.
 */
export interface PromptMessage {
  role: 'system' | 'user' | 'assistant';
  content: PromptMessageContent[];
}

export type PromptOutputMode = 'text' | 'object' | 'array' | 'enum';

/**
 * Whether the prompt is used for a chat interaction (streaming conversation with an agent)
 * or a completion call (single-shot structured output from an AI service).
 */
export type PromptType = 'chat' | 'completion';

/**
 * Feature flags stored in `prompts.features` jsonb.
 * hasRequestContext — if true the prompt renders agent-runtime requestContext.* variables.
 */
export interface PromptFeatures {
  hasRequestContext?: boolean;
  contextDependency?: ContextDependency;
}

/**
 * The full prompt template entity, as returned by PromptRegistryPort implementations.
 *
 * When `messages` is non-empty they take precedence and `content` is ignored.
 * When `messages` is empty, `content` is treated as a single system message.
 */
export interface PromptTemplate {
  promptVersionId: string;
  promptId: string;
  name: string;
  description?: string;
  promptType: PromptType;
  features: PromptFeatures;
  args: PromptArg[];
  /** Structured multi-message template. Empty array = fall back to `content`. */
  messages: PromptMessage[];
  /** Output contract mode for prompt result validation/parsing. */
  outputMode?: PromptOutputMode;
  /** JSON Schema for object/array output modes. */
  outputSchema?: Record<string, unknown> | null;
  /** Allowed enum values for enum output mode. */
  outputEnumValues?: string[] | null;
  /** Optional example outputs. */
  outputExamples?: unknown[] | null;
  /** Whether output validation should be strict. */
  outputStrict?: boolean;
  /** Raw Handlebars template content (single-block fallback). */
  content: string;
}
