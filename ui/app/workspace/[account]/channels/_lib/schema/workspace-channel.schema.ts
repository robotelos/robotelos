import { z } from 'zod';

const channelKeySchema = z
  .string()
  .min(1)
  .max(63)
  .regex(/^[a-z][a-z0-9_]*$/, {
    message: 'Use lowercase letters, digits, underscores; start with a letter.',
  });

export const CreateWorkspaceChannelSchema = z.object({
  channel_key: channelKeySchema,
  display_name: z.string().min(1).max(128),
  description: z.string().max(2000).optional().nullable(),
  sort_order: z.coerce.number().int().min(0).max(999_999),
  enabled: z.boolean(),
});

/** The key is not part of an update; the version is the one the form was built on. */
export const UpdateWorkspaceChannelSchema = z.object({
  id: z.string().guid(),
  version: z.number().int().min(1),
  display_name: z.string().min(1).max(128),
  description: z.string().max(2000).optional().nullable(),
  sort_order: z.coerce.number().int().min(0).max(999_999),
  enabled: z.boolean(),
});
