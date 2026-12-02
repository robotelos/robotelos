import { describe, expect, it } from 'vitest';

import { jsonSchemaToZod } from './json-schema-to-zod';

describe('jsonSchemaToZod', () => {
  it('parses object schemas', () => {
    const schema = jsonSchemaToZod({
      type: 'object',
      properties: {
        passed: { type: 'boolean' },
        score: { type: 'number', minimum: 0, maximum: 1 },
      },
      required: ['passed', 'score'],
    });

    expect(schema.parse({ passed: true, score: 0.8 })).toEqual({
      passed: true,
      score: 0.8,
    });
  });

  it('throws on unsupported nodes in strict mode', () => {
    expect(() =>
      jsonSchemaToZod({ type: 'unknown-type' as 'string' }, { strict: true }),
    ).toThrow('Unsupported JSON Schema node');
  });

  it('falls back to z.any() when not strict', () => {
    const schema = jsonSchemaToZod({});
    expect(schema.parse({ anything: true })).toEqual({ anything: true });
  });
});
