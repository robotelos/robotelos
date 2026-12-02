import type { PromptTemplate } from '@robotelos/domain/prompt';
import type { ZodIssue } from 'zod';

import {
  jsonSchemaToZod,
  normalizePromptJsonSchema,
} from './json-schema-to-zod';

function isStrict(promptTemplate?: PromptTemplate): boolean {
  return promptTemplate?.outputStrict ?? true;
}

export function assertPromptEnumOutput(params: {
  promptTemplate?: PromptTemplate;
  outputName: string;
  value: string;
}): void {
  const { promptTemplate, outputName, value } = params;
  if (!promptTemplate || promptTemplate.outputMode !== 'enum') {
    return;
  }

  const allowed = promptTemplate.outputEnumValues ?? [];
  const valid = allowed.includes(value);

  if (!valid && isStrict(promptTemplate)) {
    throw new Error(
      `Output "${outputName}" value "${value}" is not in allowed enum values: ${allowed.join(', ')}`,
    );
  }
}

export function assertPromptStructuredOutput(params: {
  promptTemplate?: PromptTemplate;
  outputName: string;
  value: unknown;
}): void {
  const { promptTemplate, outputName, value } = params;
  if (!promptTemplate) {
    return;
  }

  const mode = promptTemplate.outputMode ?? 'text';
  if (mode === 'text' || mode === 'enum') {
    return;
  }

  const isObject =
    typeof value === 'object' && value !== null && !Array.isArray(value);
  const isArray = Array.isArray(value);
  const validType = mode === 'object' ? isObject : isArray;

  if (!validType && isStrict(promptTemplate)) {
    throw new Error(
      `Output "${outputName}" does not match output mode "${mode}"`,
    );
  }

  const schema = normalizePromptJsonSchema(promptTemplate.outputSchema);
  if (!schema) {
    return;
  }

  const validator = jsonSchemaToZod(schema, {
    strict: isStrict(promptTemplate),
  });
  const validated = validator.safeParse(value);

  if (!validated.success && isStrict(promptTemplate)) {
    const issues = validated.error.issues
      .map((issue: ZodIssue) =>
        issue.path.length > 0
          ? `${issue.path.join('.')}: ${issue.message}`
          : issue.message,
      )
      .join('; ');

    throw new Error(
      `Output "${outputName}" failed schema validation: ${issues}`,
    );
  }
}
