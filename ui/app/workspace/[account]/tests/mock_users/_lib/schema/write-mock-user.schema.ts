import { z } from 'zod';

export const MockUserActorKindSchema = z.enum(['account_member', 'customer']);

export const WriteMockUserSchema = z.object({
  name: z.string().min(1, 'Name is required'),
  description: z.string().nullable().optional(),
  user_id: z.string().min(1, 'User ID is required'),
  actor_kind: MockUserActorKindSchema.default('account_member'),
  scope: z.enum(['team', 'personal']),
  linked_auth_user_id: z.preprocess(
    (value) => {
      if (value === undefined || value === null) {
        return null;
      }
      const trimmed = String(value).trim();
      return trimmed === '' ? null : trimmed;
    },
    z.union([z.string().guid(), z.null()]),
  ),
});

export type WriteMockUser = z.infer<typeof WriteMockUserSchema>;

/** Same fields as create; scope can be changed on edit when permitted by the server action. */
export const WriteMockUserUpdateSchema = WriteMockUserSchema;

export type WriteMockUserUpdate = z.infer<typeof WriteMockUserUpdateSchema>;
