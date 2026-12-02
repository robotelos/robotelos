import { z } from 'zod';

const ContextDependencySchema = z.object({
  requiredPaths: z.array(z.string()).prefault([]),
  optionalPaths: z.array(z.string()).prefault([]),
});

// Enum values for skills (keep in sync with DB when added)
export const SkillLanguageSchema = z.enum(['English']);
export const SkillToneSchema = z.enum([
  'Aggressive',
  'Professional',
  'Polite',
  'Direct',
]);
export const SkillKnowledgeLevelSchema = z.enum([
  'Beginner',
  'Intermediate',
  'Expert',
]);
export const SkillEmotionalStateSchema = z.enum([
  'Frustrated',
  'Neutral',
  'Confused',
  'Impatient',
]);

export const skillSchema = z.object({
  name: z
    .string()
    .min(1, 'Name is required')
    .max(64, 'Name must be 64 characters or less')
    .regex(
      /^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/,
      'Name must contain only lowercase letters, numbers, and hyphens. Must start and end with a letter or number.',
    )
    .refine(
      (val) => !val.includes('--'),
      'Name cannot contain consecutive hyphens (--)',
    ),
  description: z.string().nullable().optional(),
  instructions: z.string().min(1, 'Instructions are required'),
  modality: z.enum(['text', 'voice', 'both']),
  channels: z.array(z.string()).min(1, 'At least one channel is required'),
  examples: z.array(z.string().min(1)).min(5, 'Provide at least 5 examples'),
  // The MCP tools the skill allows (ids from the MCP servers); the whole list is stated on every save.
  toolIds: z.array(z.string()).optional(),
  features: z
    .object({
      contextDependency: ContextDependencySchema.optional(),
      labels: z.record(z.string(), z.string()).optional(),
    })
    .optional(),
});

export type SkillLanguage = z.infer<typeof SkillLanguageSchema>;
export type SkillTone = z.infer<typeof SkillToneSchema>;
export type SkillKnowledgeLevel = z.infer<typeof SkillKnowledgeLevelSchema>;
export type SkillEmotionalState = z.infer<typeof SkillEmotionalStateSchema>;

export const skillLanguageOptions = SkillLanguageSchema.options;
export const skillToneOptions = SkillToneSchema.options;
export const skillKnowledgeLevelOptions = SkillKnowledgeLevelSchema.options;
export const skillEmotionalStateOptions = SkillEmotionalStateSchema.options;
