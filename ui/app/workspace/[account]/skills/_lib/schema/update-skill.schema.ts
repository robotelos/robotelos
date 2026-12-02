import { z } from 'zod';

import { skillSchema } from './write-skill.schema';

export const UpdateskillSchema = skillSchema.extend({
  id: z.string(),
  version: z.number(),
});

export type UpdateSkill = z.infer<typeof UpdateskillSchema>;
