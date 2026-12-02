import { WorkspaceScope } from '@robotelos/domain';
import { z } from 'zod';

const PromptArgumentSchema = z.object({
  name: z.string(),
  description: z.string(),
  required: z.boolean(),
});

const JsonValueSchema: z.ZodType<unknown> = z.lazy(() =>
  z.union([
    z.string(),
    z.number(),
    z.boolean(),
    z.null(),
    z.array(JsonValueSchema),
    z.record(z.string(), JsonValueSchema),
  ]),
);

const PromptOutputModeSchema = z.enum(['text', 'object', 'array', 'enum']);
const ContextDependencySchema = z.object({
  requiredPaths: z.array(z.string()).prefault([]),
  optionalPaths: z.array(z.string()).prefault([]),
});

export const WritePromptSchema = z
  .object({
    name: z
      .string()
      .min(1, 'Name is required')
      .max(64, 'Name must be 64 characters or less')
      .regex(
        /^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/,
        'Name must be lowercase alphanumeric with hyphens',
      )
      .refine(
        (val) => !val.includes('--'),
        'Name cannot contain consecutive hyphens',
      ),
    description: z.string().nullable().optional(),
    content: z.string().min(1, 'Content is required'),
    args: z.array(PromptArgumentSchema).optional().prefault([]),
    version: z.number().int().min(1).optional(),
    promptType: z.enum(['chat', 'completion']).optional().default('completion'),
    features: z
      .object({
        hasRequestContext: z.boolean().optional(),
        contextDependency: ContextDependencySchema.optional(),
        labels: z.record(z.string(), z.string()).optional(),
      })
      .optional()
      .prefault({}),
    outputMode: PromptOutputModeSchema.optional().default('text'),
    outputSchema: z.record(z.string(), JsonValueSchema).nullable().optional(),
    outputEnumValues: z.array(z.string()).optional().prefault([]),
    outputExamples: z.array(JsonValueSchema).optional().prefault([]),
    outputStrict: z.boolean().optional().default(true),
    scope: z.nativeEnum(WorkspaceScope).optional().default(WorkspaceScope.Team),
  })
  .superRefine((value, ctx) => {
    if (
      value.outputMode === 'enum' &&
      (value.outputEnumValues?.length ?? 0) === 0
    ) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        path: ['outputEnumValues'],
        message:
          'At least one enum value is required when output mode is enum.',
      });
    }

    if (
      (value.outputMode === 'object' || value.outputMode === 'array') &&
      !value.outputSchema
    ) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        path: ['outputSchema'],
        message: 'JSON Schema is required when output mode is object or array.',
      });
      return;
    }

    // The contract itself is the prompt service's to judge (#1452): it alone sees the stored
    // version, so an update leaving a stored contract unchanged is not blocked here for a keyword
    // it reads as malformed. The editor and the wizard run the same check on the field first.
  });

export type WritePromptSchema = z.infer<typeof WritePromptSchema>;
