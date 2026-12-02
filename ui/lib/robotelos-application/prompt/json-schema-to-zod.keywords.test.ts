import { describe, expect, it } from 'vitest';
import { z } from 'zod';

import { type JsonSchemaNode, jsonSchemaToZod } from './json-schema-to-zod';

/**
 * #1407: the output contract is the JSON Schema the prompt declares, all of it.
 *
 * The hand-written converter understood a subset: some keywords it dropped without a word, so an
 * answer that broke them passed, and some it could not build, so a strict prompt using them
 * failed every call. Each case below is one keyword, with one value it must accept and one it
 * must refuse. The same converter feeds the runtime and the workflow `schema_conformance` grader,
 * so both now hold an answer to the same schema.
 */
type Case = readonly [
  keyword: string,
  schema: Record<string, unknown>,
  valid: unknown,
  invalid: unknown,
];

const cases: readonly Case[] = [
  [
    'minItems',
    { type: 'array', items: { type: 'string' }, minItems: 2 },
    ['a', 'b'],
    ['a'],
  ],
  [
    'maxItems',
    { type: 'array', items: { type: 'string' }, maxItems: 1 },
    ['a'],
    ['a', 'b'],
  ],
  [
    'uniqueItems',
    { type: 'array', items: { type: 'string' }, uniqueItems: true },
    ['a', 'b'],
    ['a', 'a'],
  ],
  [
    'additionalProperties: false',
    {
      type: 'object',
      properties: { a: { type: 'string' } },
      additionalProperties: false,
    },
    { a: 'x' },
    { a: 'x', b: 'y' },
  ],
  [
    'pattern',
    { type: 'string', pattern: '^INV-[0-9]{4}$' },
    'INV-0001',
    'INV-1',
  ],
  [
    'format: date',
    { type: 'string', format: 'date' },
    '2026-10-08',
    'yesterday',
  ],
  [
    'format: email',
    { type: 'string', format: 'email' },
    'a@b.de',
    'not-an-email',
  ],
  ['number enum', { enum: [1, 2, 3] }, 2, 4],
  ['boolean const', { const: true }, true, false],
  ['string const', { const: 'invoice' }, 'invoice', 'receipt'],
  ['multipleOf', { type: 'number', multipleOf: 0.5 }, 1.5, 1.25],
  ['exclusiveMinimum', { type: 'number', exclusiveMinimum: 0 }, 0.1, 0],
  ['exclusiveMaximum', { type: 'number', exclusiveMaximum: 10 }, 9.9, 10],
  ['nullable type array', { type: ['string', 'null'] }, null, 42],
  ['anyOf', { anyOf: [{ type: 'string' }, { type: 'number' }] }, 3, true],
  [
    'oneOf',
    {
      oneOf: [
        {
          type: 'object',
          required: ['iban'],
          properties: { iban: { type: 'string' } },
          additionalProperties: false,
        },
        {
          type: 'object',
          required: ['card'],
          properties: { card: { type: 'string' } },
          additionalProperties: false,
        },
      ],
    },
    { iban: 'DE00' },
    { cash: true },
  ],
  [
    'allOf',
    {
      allOf: [
        {
          type: 'object',
          required: ['a'],
          properties: { a: { type: 'string' } },
        },
        {
          type: 'object',
          required: ['b'],
          properties: { b: { type: 'number' } },
        },
      ],
    },
    { a: 'x', b: 1 },
    { a: 'x' },
  ],
  [
    '$ref into $defs',
    {
      type: 'object',
      required: ['customer'],
      properties: { customer: { $ref: '#/$defs/party' } },
      $defs: {
        party: {
          type: 'object',
          required: ['name'],
          properties: { name: { type: 'string', minLength: 1 } },
        },
      },
    },
    { customer: { name: 'ACME' } },
    { customer: { name: '' } },
  ],
  [
    'nested required',
    {
      type: 'object',
      required: ['items'],
      properties: {
        items: {
          type: 'array',
          items: {
            type: 'object',
            required: ['sku', 'qty'],
            properties: {
              sku: { type: 'string' },
              qty: { type: 'integer', minimum: 1 },
            },
          },
        },
      },
    },
    { items: [{ sku: 'x', qty: 1 }] },
    { items: [{ sku: 'x' }] },
  ],
  // #1423: a node that names no `type` still constrains the values of the type its keywords
  // belong to. Zod read such a node as "anything", and `allOf` intersected that away.
  [
    'allOf with a type-less required branch',
    {
      allOf: [
        {
          type: 'object',
          properties: { a: { type: 'string' }, b: { type: 'string' } },
        },
        { required: ['b'] },
      ],
    },
    { a: 'x', b: 'y' },
    { a: 'x' },
  ],
  [
    'allOf with a required branch whose properties live in the other branch',
    {
      allOf: [
        {
          type: 'object',
          properties: { a: { type: 'string' }, b: { type: 'string' } },
        },
        { type: 'object', required: ['b'] },
      ],
    },
    { a: 'x', b: 'y' },
    { a: 'x' },
  ],
  [
    'object keywords without type',
    { properties: { a: { type: 'string' } }, required: ['a'] },
    { a: 'x' },
    { a: 1 },
  ],
  ['maximum without type', { maximum: 3 }, 3, 5],
  ['pattern without type', { pattern: '^x$' }, 'x', 'y'],
  [
    'allOf with a type-less minLength branch',
    { allOf: [{ type: 'string' }, { minLength: 2 }] },
    'ab',
    'a',
  ],
  [
    'allOf with a type-less format branch',
    { allOf: [{ type: 'string' }, { format: 'date' }] },
    '2026-10-09',
    'yesterday',
  ],
  [
    'draft-07 tuple items, no $schema',
    { type: 'array', items: [{ type: 'string' }, { type: 'number' }] },
    ['a', 1],
    ['a', 'b'],
  ],
  [
    'draft-07 $schema',
    {
      $schema: 'http://json-schema.org/draft-07/schema#',
      properties: { a: { type: 'string' } },
      required: ['a'],
    },
    { a: 'x' },
    {},
  ],
  [
    'draft-07 $schema without the trailing #',
    {
      $schema: 'http://json-schema.org/draft-07/schema',
      properties: { a: { type: 'string' } },
      required: ['a'],
    },
    { a: 'x' },
    {},
  ],
  [
    'pattern with escapes zod reads without the u flag',
    { type: 'string', pattern: '^[A-Z]{2}\\-\\d+\\_x\\ y$' },
    'DE-12_x y',
    'DE12',
  ],
  [
    'nullable without type (OpenAPI, ignored as zod ignores it)',
    {
      type: 'object',
      properties: { a: { nullable: true, allOf: [{ type: 'string' }] } },
    },
    { a: 'x' },
    { a: 1 },
  ],
  [
    'a property NAMED nullable',
    {
      type: 'object',
      properties: { nullable: { type: 'boolean' } },
      required: ['nullable'],
    },
    { nullable: true },
    {},
  ],
  [
    'draft-04 boolean exclusiveMaximum',
    {
      $schema: 'http://json-schema.org/draft-04/schema#',
      type: 'number',
      maximum: 3,
      exclusiveMaximum: true,
    },
    2,
    3,
  ],
  [
    'draft-07 definitions under a $schema without the trailing #',
    {
      $schema: 'http://json-schema.org/draft-07/schema',
      type: 'object',
      properties: { a: { $ref: '#/definitions/n' } },
      required: ['a'],
      definitions: { n: { type: 'number', maximum: 3 } },
    },
    { a: 1 },
    { a: 5 },
  ],
  [
    'a $defs ref under a declared 2019-09',
    {
      $schema: 'https://json-schema.org/draft/2019-09/schema',
      type: 'object',
      properties: { a: { $ref: '#/$defs/n' } },
      required: ['a'],
      $defs: { n: { type: 'number', maximum: 3 } },
    },
    { a: 1 },
    { a: 5 },
  ],
  [
    'draft-07 dependencies, no $schema',
    { type: 'object', dependencies: { a: ['b'] } },
    { a: 1, b: 2 },
    { a: 1 },
  ],
  [
    'recursive $ref at the root',
    {
      $defs: {
        node: {
          type: 'object',
          properties: {
            v: { type: 'number' },
            kids: { type: 'array', items: { $ref: '#/$defs/node' } },
          },
          required: ['v'],
        },
      },
      $ref: '#/$defs/node',
    },
    { v: 1, kids: [{ v: 2 }] },
    { v: 1, kids: [{}] },
  ],
  [
    'required, with a default the answer left out',
    {
      type: 'object',
      properties: { a: { type: 'string', default: 'x' } },
      required: ['a'],
    },
    { a: 'y' },
    {},
  ],
];

describe('jsonSchemaToZod enforces the JSON Schema keywords (#1407)', () => {
  it.each(cases)('%s', (_keyword, schema, valid, invalid) => {
    const zod = jsonSchemaToZod(schema as JsonSchemaNode, { strict: true });
    expect(zod.safeParse(valid).success).toBe(true);
    expect(zod.safeParse(invalid).success).toBe(false);
  });

  it('constrains a type-less keyword only on its own type, as JSON Schema does (#1423)', () => {
    const zod = jsonSchemaToZod({ maximum: 3 }, { strict: true });
    expect(zod.safeParse('not a number').success).toBe(true);
    expect(zod.safeParse({ a: 1 }).success).toBe(true);
  });

  it('holds an advisory contract to the same schema (#1423)', () => {
    const zod = jsonSchemaToZod({ maximum: 3 });
    expect(zod.safeParse(3).success).toBe(true);
    expect(zod.safeParse(5).success).toBe(false);
  });

  it('reports where the answer broke the contract, without quoting it (#1423)', () => {
    const zod = jsonSchemaToZod(
      {
        type: 'object',
        properties: { lines: { type: 'array', items: { maximum: 3 } } },
      },
      { strict: true },
    );
    const result = zod.safeParse({ lines: [1, 987654] });
    expect(result.success).toBe(false);
    const issue = result.error?.issues[0];
    expect(issue?.path).toEqual(['lines', 1]);
    expect(JSON.stringify(result.error?.issues)).not.toContain('987654');
  });

  it("keeps zod's own issue when zod sees the breach too (#1423)", () => {
    const zod = jsonSchemaToZod(
      {
        type: 'object',
        properties: {
          risk: { type: 'string' },
          n: { type: 'number', maximum: 5 },
        },
        required: ['risk'],
      },
      { strict: true },
    );
    const issues = zod.safeParse({ risk: 7, n: 9 }).error?.issues;
    expect(issues).toEqual([
      expect.objectContaining({
        code: 'invalid_type',
        expected: 'string',
        path: ['risk'],
        // Zod's own wording: an issue mapped from ajv never says what it received.
        message: expect.stringContaining('received number'),
      }),
      expect.objectContaining({ code: 'too_big', maximum: 5, path: ['n'] }),
    ]);
  });

  it.each([
    [
      'a type',
      {
        allOf: [{ type: 'object' }, { properties: { a: { type: 'string' } } }],
      },
      { a: 1 },
      {
        code: 'invalid_type',
        expected: 'string',
        message: 'Expected string',
        path: ['a'],
      },
    ],
    ['a maximum', { maximum: 3 }, 5, { code: 'too_big', maximum: 3, path: [] }],
    [
      'a minLength',
      { allOf: [{ type: 'string' }, { minLength: 2 }] },
      'a',
      { code: 'too_small', minimum: 2, path: [] },
    ],
    [
      'an enum',
      { allOf: [{ type: 'string' }, { enum: ['low', 'high'] }] },
      'mid',
      { code: 'invalid_value', values: ['low', 'high'], path: [] },
    ],
    [
      'an unknown key',
      { allOf: [{ type: 'object' }, { additionalProperties: false }] },
      { k: 1 },
      // The key is the model's: it is never carried.
      { code: 'unrecognized_keys', keys: [], path: [] },
    ],
  ])(
    "reports a breach only ajv sees in zod's terms: %s (#1423)",
    (_label, schema, value, expected) => {
      const issues = jsonSchemaToZod(schema as JsonSchemaNode, {
        strict: true,
      }).safeParse(value).error?.issues;
      expect(issues).toEqual([expect.objectContaining(expected)]);
    },
  );

  it('builds a strict contract with annotations and formats only zod knows (#1423)', () => {
    const zod = jsonSchemaToZod(
      {
        type: 'object',
        title: 'Contact',
        'x-owner': 'billing',
        properties: {
          phone: { type: 'string', format: 'e164', examples: ['+4930123'] },
        },
        required: ['phone'],
      },
      { strict: true },
    );
    expect(zod.safeParse({ phone: '+4930123456' }).success).toBe(true);
    expect(zod.safeParse({ phone: 'call me' }).success).toBe(false);
  });

  it.each([
    'https://json-schema.org/draft/2020-12/schema',
    'https://json-schema.org/draft/2020-12/schema#',
    'https://json-schema.org/draft/2019-09/schema',
    'http://json-schema.org/draft-07/schema#',
    'http://json-schema.org/draft-07/schema',
    'https://json-schema.org/draft-07/schema#',
    'http://json-schema.org/draft-06/schema#',
    'http://json-schema.org/draft-04/schema#',
    'http://json-schema.org/schema#',
    5,
  ])('reads a contract declaring $schema %s (#1423)', ($schema) => {
    const zod = jsonSchemaToZod(
      {
        $schema,
        type: 'object',
        properties: { a: { type: 'number', maximum: 3 } },
        required: ['a'],
      },
      { strict: true },
    );
    expect(zod.safeParse({ a: 1 }).success).toBe(true);
    expect(zod.safeParse({ a: 5 }).success).toBe(false);
    expect(zod.safeParse({}).success).toBe(false);
  });

  it('refuses a strict contract that is invalid in the dialect it names (#1423)', () => {
    // 2020-12 has no array form of `items`.
    const tupleIn2020: Record<string, unknown> = {
      $schema: 'https://json-schema.org/draft/2020-12/schema',
      type: 'array',
      items: [{ type: 'string' }],
    };
    expect(() =>
      jsonSchemaToZod(tupleIn2020 as JsonSchemaNode, { strict: true }),
    ).toThrow('Unsupported JSON Schema node');
    // Advisory, it builds: checked as far as it can be.
    expect(() => jsonSchemaToZod(tupleIn2020 as JsonSchemaNode)).not.toThrow();
  });

  it('reports the breaches only ajv sees next to the ones zod reports (#1423)', () => {
    const zod = jsonSchemaToZod(
      {
        type: 'object',
        properties: {
          risk: { type: 'string' },
          score: { allOf: [{ type: 'number' }, { maximum: 3 }] },
        },
      },
      { strict: true },
    );
    const issues = zod.safeParse({ risk: 7, score: 9 }).error?.issues;
    expect(issues?.map((issue) => issue.path)).toEqual([['risk'], ['score']]);
  });

  it('reports a failed anyOf once, not once per alternative (#1423)', () => {
    const zod = jsonSchemaToZod(
      { anyOf: [{ maximum: 3 }, { minimum: 10 }] },
      { strict: true },
    );
    expect(zod.safeParse(2).success).toBe(true);
    expect(zod.safeParse(5).error?.issues).toHaveLength(1);
  });

  it('still converts to the JSON Schema the model is shown (#1423)', () => {
    const zod = jsonSchemaToZod(
      {
        type: 'object',
        properties: { a: { type: 'string', maxLength: 4 } },
        required: ['a'],
      },
      { strict: true },
    );
    const shown = z.toJSONSchema(zod, { target: 'draft-07' }) as {
      properties?: Record<string, unknown>;
      required?: string[];
    };
    expect(shown.properties?.a).toMatchObject({
      type: 'string',
      maxLength: 4,
    });
    expect(shown.required).toEqual(['a']);
  });

  it('still refuses a schema it cannot build when strict, with the existing message', () => {
    expect(() =>
      jsonSchemaToZod({ type: 'unknown-type' } as JsonSchemaNode, {
        strict: true,
      }),
    ).toThrow('Unsupported JSON Schema node');
  });
});
