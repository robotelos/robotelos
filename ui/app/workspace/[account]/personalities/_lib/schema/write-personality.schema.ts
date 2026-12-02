import { WorkspaceScope } from '@robotelos/domain';
import { z } from 'zod';

export const WritePersonalitySchema = z.object({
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
  description: z.string().max(500).nullable().optional(),
  content: z.string().min(1, 'Personality content is required'),
  scope: z.nativeEnum(WorkspaceScope),
  /** Expected current version for optimistic locking (optional on create) */
  version: z.number().int().min(1).optional(),
});

export type WritePersonalitySchemaType = z.infer<typeof WritePersonalitySchema>;
