import {
  checkPromptOutputContract,
  describeOutputContractProblems,
} from '@robotelos/application/prompt';

/**
 * What the editor says about an output contract (#1452): the same check the save runs, so a
 * broken contract is reported on the schema field while it is being edited instead of by the first
 * failed call. `error` blocks the save; `warning` (an advisory contract's parts that cannot be
 * checked, an alternative that can never match) does not.
 *
 * A blank schema (`null`) in object or array mode is refused here too: it reached the server
 * otherwise, whose refusal a production server action does not carry back. A schema that is not
 * valid JSON never gets here — the field's JSON check reports it first.
 */
export function outputContractFeedback(input: {
  outputMode: string;
  outputSchema: Record<string, unknown> | null;
  outputStrict: boolean;
  /** The stored version's contract: unchanged from it, a malformed keyword only warns. */
  previous?: {
    outputMode: string | null;
    outputSchema: unknown;
    outputStrict: boolean | null;
  } | null;
}): { error?: string; warning?: string } {
  const { errors, warnings } = checkPromptOutputContract({
    outputMode: input.outputMode,
    outputSchema: input.outputSchema,
    outputStrict: input.outputStrict,
    // Enum values are checked by the field that holds them.
    outputEnumValues: input.outputMode === 'enum' ? ['-'] : null,
    previous: input.previous ?? null,
  });
  // One line: a form message does not show line breaks.
  return {
    ...(errors.length > 0
      ? { error: describeOutputContractProblems(errors, '; ') }
      : {}),
    ...(warnings.length > 0
      ? { warning: describeOutputContractProblems(warnings, '; ') }
      : {}),
  };
}

/**
 * The schema field read the way the save will read it: the parsed schema, and the message the field
 * shows — not valid JSON, not an object, or the contract check's own. A SyntaxError thrown out of a
 * submit reached no field, so the wizard showed only a generic failure (StabilityBot on !1212).
 */
export function readOutputSchemaField(input: {
  outputMode: string;
  outputSchemaText: string;
  outputStrict: boolean;
}): {
  schema: Record<string, unknown> | null;
  error?: string;
  warning?: string;
} {
  if (input.outputMode !== 'object' && input.outputMode !== 'array') {
    return { schema: null };
  }
  let schema: Record<string, unknown> | null = null;
  if (input.outputSchemaText.trim()) {
    let parsed: unknown;
    try {
      parsed = JSON.parse(input.outputSchemaText);
    } catch (error) {
      return {
        schema: null,
        error: `The output schema is not valid JSON: ${
          error instanceof Error ? error.message : String(error)
        }`,
      };
    }
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return {
        schema: null,
        error: 'The output schema must be a JSON object.',
      };
    }
    schema = parsed as Record<string, unknown>;
  }
  return {
    schema,
    ...outputContractFeedback({
      outputMode: input.outputMode,
      outputSchema: schema,
      outputStrict: input.outputStrict,
    }),
  };
}
