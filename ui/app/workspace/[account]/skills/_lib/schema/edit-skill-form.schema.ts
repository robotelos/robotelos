import { z } from 'zod';

const ContextDependencySchema = z.object({
  requiredPaths: z.array(z.string()).prefault([]),
  optionalPaths: z.array(z.string()).prefault([]),
});

// Schema for main skill fields (name, description)
export const EditSkillBasicSchema = z.object({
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
});

// Schema for skill version fields (instructions, modality, channels, examples)
export const EditSkillVersionSchema = z.object({
  instructions: z.string().min(1, 'Instructions are required'),
  modality: z.enum(['text', 'voice', 'both']),
  channels: z.array(z.string()).min(1, 'At least one channel is required'),
  examples: z.array(z.string().min(1)).min(5, 'Provide at least 5 examples'),
  features: z
    .object({
      contextDependency: ContextDependencySchema.optional(),
      labels: z.record(z.string(), z.string()).optional(),
    })
    .optional(),
});

// Combined schema for form validation
export const EditSkillFormSchema = EditSkillBasicSchema.merge(
  EditSkillVersionSchema,
);

export type EditSkillBasic = z.infer<typeof EditSkillBasicSchema>;
export type EditSkillVersion = z.infer<typeof EditSkillVersionSchema>;
export type EditSkillForm = z.infer<typeof EditSkillFormSchema>;
