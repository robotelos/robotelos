import { describe, expect, it } from 'vitest';

import {
  outputContractFeedback,
  readOutputSchemaField,
} from './output-contract-feedback';
import { WritePromptSchema } from './schema/write-prompt.schema';

/**
 * #1452 in the editor: a broken output contract is reported on the schema field while it is being
 * edited — the same check the save itself runs — instead of by the first failed call.
 */
const UNSATISFIABLE = {
  type: 'object',
  required: ['score'],
  properties: { score: { type: 'integer', minimum: 5, maximum: 3 } },
};

describe('outputContractFeedback (#1452)', () => {
  it('names the node and the reason for a contract that can never be satisfied', () => {
    expect(
      outputContractFeedback({
        outputMode: 'object',
        outputSchema: UNSATISFIABLE,
        outputStrict: true,
      }),
    ).toEqual({
      error: '/properties/score: minimum 5 is greater than maximum 3',
    });
  });

  it('says nothing about a sound contract', () => {
    expect(
      outputContractFeedback({
        outputMode: 'object',
        outputSchema: { type: 'object', properties: { a: { type: 'string' } } },
        outputStrict: true,
      }),
    ).toEqual({});
  });

  it('warns, without refusing, about advisory parts that cannot be checked', () => {
    const feedback = outputContractFeedback({
      outputMode: 'object',
      outputSchema: {
        type: 'object',
        properties: { s: { $ref: 'https://example.com/s.json' } },
      },
      outputStrict: false,
    });
    expect(feedback.error).toBeUndefined();
    expect(feedback.warning).toMatch(/any value/);
  });

  /**
   * StabilityBot on !1212: a blank schema in object/array mode reached the server, whose refusal a
   * production server action does not carry back — the editor showed a generic failure. It is the
   * field's error, said before the round trip.
   */
  it.each(['object', 'array'])(
    'refuses a blank schema in %s mode on the field',
    (outputMode) => {
      expect(
        outputContractFeedback({
          outputMode,
          outputSchema: null,
          outputStrict: true,
        }),
      ).toEqual({
        error: `(root): output mode "${outputMode}" needs a JSON Schema object`,
      });
    },
  );
});

/**
 * StabilityBot on !1212: `updatePromptAction` parses WritePromptSchema, which cannot see the
 * stored contract — so its contract check refused a content-only edit of a prompt whose stored
 * contract has a malformed keyword, which the service saves with a warning (an unchanged contract
 * is not blocked). The contract is the service's to judge, with the stored version; the editor and
 * the wizard run the same check on the field beforehand. The schema keeps only the presence checks.
 */
describe('WritePromptSchema leaves the contract to the service (#1452)', () => {
  const base = { name: 'score', content: 'Rate it.' };

  it.each([
    ['a contract no answer can satisfy', UNSATISFIABLE],
    [
      'a stored contract with a malformed keyword',
      {
        type: 'object',
        properties: { list: { type: 'array', minItems: 'two' } },
      },
    ],
  ])('passes %s through', (_case, outputSchema) => {
    expect(
      WritePromptSchema.safeParse({
        ...base,
        outputMode: 'object',
        outputSchema,
      }).success,
    ).toBe(true);
  });

  it('still requires a schema in object mode', () => {
    expect(
      WritePromptSchema.safeParse({ ...base, outputMode: 'object' }).success,
    ).toBe(false);
  });
});

/**
 * StabilityBot on !1212: in the wizard an unreadable schema (`{ broken`) threw out of the submit;
 * a SyntaxError matched none of its toasts, so the user read "could not create the prompt" and
 * nothing on the field. Reading the field returns what the field shows.
 */
describe('readOutputSchemaField (#1452)', () => {
  it('says on the field that the schema is not valid JSON', () => {
    const result = readOutputSchemaField({
      outputMode: 'object',
      outputSchemaText: '{ broken',
      outputStrict: true,
    });
    expect(result.schema).toBeNull();
    expect(result.error).toMatch(/^The output schema is not valid JSON/);
  });

  it('says so for JSON that is not an object', () => {
    expect(
      readOutputSchemaField({
        outputMode: 'array',
        outputSchemaText: '[1]',
        outputStrict: true,
      }).error,
    ).toBe('The output schema must be a JSON object.');
  });

  it('returns the parsed schema and the contract check for readable JSON', () => {
    const result = readOutputSchemaField({
      outputMode: 'object',
      outputSchemaText: JSON.stringify(UNSATISFIABLE),
      outputStrict: true,
    });
    expect(result.schema).toEqual(UNSATISFIABLE);
    expect(result.error).toContain(
      '/properties/score: minimum 5 is greater than maximum 3',
    );
  });

  it('reads nothing outside object and array mode', () => {
    expect(
      readOutputSchemaField({
        outputMode: 'text',
        outputSchemaText: '{ broken',
        outputStrict: true,
      }),
    ).toEqual({ schema: null });
  });
});
