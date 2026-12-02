import { z } from 'zod';

import { PersonaSchema } from './write-persona.schema';

export const UpdatePersonaSchema = PersonaSchema.extend({
  id: z.string(),
  version: z.number(),
});
