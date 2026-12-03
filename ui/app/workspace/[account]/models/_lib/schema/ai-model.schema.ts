import { MODEL_CAPABILITIES } from '@robotelos/domain/model-capabilities';
import { z } from 'zod';

export const AiModelProviderSchema = z.enum([
  'openai',
  'azure',
  'anthropic',
  'google',
  'aws',
  'huggingface',
  'cohere',
  'ollama',
]);
export const AiModelAuthStrategySchema = z.enum([
  'api_key',
  'iam',
  'service_account',
  'oauth',
  'none',
]);
export const AiModelTypeSchema = z.enum(['chat', 'embedding', 'image']);

const AiModelBaseSchema = z.object({
  name: z
    .string()
    .min(1, 'Name is required')
    .max(64, 'Name must be 64 characters or less'),
  provider: AiModelProviderSchema,
  model_id: z.string().min(1, 'Model ID is required'),
  auth_strategy: AiModelAuthStrategySchema,
  auth_config: z.record(z.string(), z.any()),
  labels: z.record(z.string(), z.string()).optional(),
  is_active: z.boolean().default(true),
  model_type: AiModelTypeSchema.default('chat'),

  // Declared metadata — what this model supports. Optional: a model configured
  // before these fields existed, or one whose limits the user does not know,
  // stays valid and simply renders without them.
  context_window: z.coerce
    .number()
    .int()
    .positive('Context window must be greater than 0')
    .optional()
    .nullable(),
  max_output_tokens: z.coerce
    .number()
    .int()
    .positive('Max output tokens must be greater than 0')
    .optional()
    .nullable(),
  // Vocabulary comes from the domain rather than a literal list here, so the
  // form, the API and the reader can never disagree about what a valid flag is.
  capabilities: z.array(z.enum(MODEL_CAPABILITIES)).prefault([]),
});

/**
 * The strategy 'none' (no credential) is valid only with ollama, and ollama only with 'none':
 * the same rule the Control API enforces.
 */
function pairsProviderWithStrategy(m: { provider: string; auth_strategy: string }) {
  return (m.provider === 'ollama') === (m.auth_strategy === 'none');
}
const PAIRING_MESSAGE = {
  message: 'Auth strategy none is valid only with the ollama provider, and ollama only with none',
  path: ['auth_strategy'],
};

export const AiModelSchema = AiModelBaseSchema.refine(pairsProviderWithStrategy, PAIRING_MESSAGE);

export type AiModel = z.infer<typeof AiModelSchema>;

export const WriteAiModelSchema = AiModelBaseSchema.extend({
  id: z.string().guid().optional(),
}).refine(pairsProviderWithStrategy, PAIRING_MESSAGE);

export type WriteAiModel = z.infer<typeof WriteAiModelSchema>;
