import { describe, expect, it } from 'vitest';

import {
  type OutputContractCheckInput,
  checkPromptOutputContract,
} from './output-contract-check';

/**
 * #1452: a prompt's output contract is checked when the prompt is saved, the same way the runtime
 * will hold answers to it — so a broken one is refused while it is being edited, not found later
 * by a failed call that blames the agent or the model.
 *
 * Every refusal names the node (a JSON pointer) and what is wrong with it.
 */
function check(
  outputSchema: unknown,
  overrides: Partial<OutputContractCheckInput> = {},
) {
  return checkPromptOutputContract({
    outputMode: 'object',
    outputSchema,
    outputStrict: true,
    ...overrides,
  });
}

const VALID = {
  type: 'object',
  required: ['score'],
  additionalProperties: false,
  properties: { score: { type: 'integer', minimum: 1, maximum: 5 } },
};

describe('checkPromptOutputContract (#1452)', () => {
  it('passes a well-formed, satisfiable contract', () => {
    expect(check(VALID)).toEqual({ errors: [], warnings: [] });
  });

  it('does not look at a schema for a text or enum contract', () => {
    expect(check({ type: 5 }, { outputMode: 'text' }).errors).toEqual([]);
    expect(
      check(null, { outputMode: 'enum', outputEnumValues: ['a'] }).errors,
    ).toEqual([]);
  });

  it('refuses an enum contract with no values', () => {
    expect(
      check(null, { outputMode: 'enum', outputEnumValues: [] }).errors,
    ).toEqual([
      expect.objectContaining({ message: expect.stringMatching(/enum value/) }),
    ]);
  });

  it.each([['object' as const], ['array' as const]])(
    'refuses a %s contract with no schema',
    (outputMode) => {
      expect(check(null, { outputMode }).errors).toHaveLength(1);
    },
  );

  /** One case per contradiction kind, each beside a neighbour that is fine. */
  it.each([
    [
      'minimum above maximum',
      { type: 'number', minimum: 5, maximum: 3 },
      { type: 'number', minimum: 3, maximum: 3 },
    ],
    [
      'exclusiveMinimum not below exclusiveMaximum',
      { type: 'number', exclusiveMinimum: 3, exclusiveMaximum: 3 },
      { type: 'number', exclusiveMinimum: 2, exclusiveMaximum: 3 },
    ],
    [
      'exclusiveMinimum not below maximum',
      { type: 'number', exclusiveMinimum: 3, maximum: 3 },
      { type: 'number', exclusiveMinimum: 2, maximum: 3 },
    ],
    [
      'minLength above maxLength',
      { type: 'string', minLength: 4, maxLength: 2 },
      { type: 'string', minLength: 2, maxLength: 2 },
    ],
    [
      'minItems above maxItems',
      { type: 'array', items: { type: 'string' }, minItems: 3, maxItems: 1 },
      { type: 'array', items: { type: 'string' }, minItems: 1, maxItems: 1 },
    ],
    [
      'minProperties above maxProperties',
      { type: 'object', minProperties: 2, maxProperties: 1 },
      { type: 'object', minProperties: 1, maxProperties: 1 },
    ],
    ['an empty enum', { enum: [] }, { enum: ['a'] }],
  ])('refuses %s, and passes its neighbour', (_kind, broken, fine) => {
    const schema = (node: unknown) => ({
      type: 'object',
      required: ['field'],
      properties: { field: node },
    });
    const refused = check(schema(broken));
    expect(refused.errors).toEqual([
      expect.objectContaining({ pointer: '/properties/field' }),
    ]);
    expect(check(schema(fine)).errors).toEqual([]);
  });

  it('names the node and the reason in the message', () => {
    const [error] = check({
      type: 'object',
      required: ['score'],
      properties: { score: { type: 'integer', minimum: 5, maximum: 3 } },
    }).errors;
    expect(error).toEqual({
      pointer: '/properties/score',
      message: 'minimum 5 is greater than maximum 3',
    });
  });

  it('refuses a required name a closed object can never have', () => {
    const { errors } = check({
      type: 'object',
      required: ['a', 'b'],
      additionalProperties: false,
      properties: { a: { type: 'string' } },
    });
    expect(errors).toEqual([
      {
        pointer: '',
        message:
          '"b" is required, but additionalProperties is false and "b" is not in properties',
      },
    ]);
  });

  it('passes the same required name on an open object', () => {
    expect(
      check({
        type: 'object',
        required: ['a', 'b'],
        properties: { a: { type: 'string' } },
      }).errors,
    ).toEqual([]);
  });

  it('refuses a $ref that points at nothing, naming where it is', () => {
    const { errors } = check({
      type: 'object',
      properties: { summary: { $ref: '#/$defs/missing' } },
    });
    expect(errors).toEqual([
      expect.objectContaining({
        pointer: '/properties/summary',
        message: expect.stringContaining('#/$defs/missing'),
      }),
    ]);
  });

  it('passes a $ref that resolves, recursion included', () => {
    expect(
      check({
        type: 'object',
        properties: { node: { $ref: '#/$defs/node' } },
        $defs: {
          node: {
            type: 'object',
            properties: {
              children: { type: 'array', items: { $ref: '#/$defs/node' } },
            },
          },
        },
      }).errors,
    ).toEqual([]);
  });

  /** A keyword of the wrong kind: JSON Schema says what each may hold. */
  it.each([
    ['an unknown type name', { type: 'text' }],
    ['a type that is not a name', { type: 5 }],
    ['minItems that is not a count', { type: 'array', minItems: 'two' }],
    ['a negative maxLength', { type: 'string', maxLength: -1 }],
    ['minimum that is not a number', { type: 'number', minimum: '1' }],
    ['required that is not a list of names', { type: 'object', required: 'a' }],
    ['properties that is not an object', { type: 'object', properties: [] }],
    ['enum that is not a list', { enum: 'a' }],
    [
      'a pattern that is not a regular expression',
      { type: 'string', pattern: '(' },
    ],
  ])('refuses %s', (_kind, node) => {
    const { errors } = check({ type: 'object', properties: { field: node } });
    expect(errors).toEqual([
      expect.objectContaining({ pointer: '/properties/field' }),
    ]);
  });

  it('escapes a property name in the pointer', () => {
    const { errors } = check({
      type: 'object',
      required: ['a/b~c'],
      properties: { 'a/b~c': { type: 'number', minimum: 2, maximum: 1 } },
    });
    expect(errors[0]?.pointer).toBe('/properties/a~1b~0c');
  });

  it('finds a contradiction deep inside items, $defs and allOf, where an answer must go', () => {
    const { errors } = check({
      type: 'object',
      required: ['list', 'ref'],
      properties: {
        list: {
          type: 'array',
          minItems: 1,
          items: { type: 'string', minLength: 3, maxLength: 1 },
        },
        ref: { $ref: '#/$defs/x' },
      },
      allOf: [
        {
          required: ['n'],
          properties: { n: { type: 'number', minimum: 2, maximum: 1 } },
        },
      ],
      $defs: { x: { type: 'array', minItems: 2, maxItems: 0 } },
    });
    expect(errors.map((e) => e.pointer).sort()).toEqual([
      '/$defs/x',
      '/allOf/0/properties/n',
      '/properties/list/items',
    ]);
  });

  /**
   * A contradiction in one alternative of `anyOf`/`oneOf` (or under `not`, `if`/`then`/`else`)
   * makes that alternative dead, not the contract: warned, not refused.
   */
  it('warns about a dead alternative instead of refusing the contract', () => {
    const result = check({
      anyOf: [
        { type: 'object', properties: { a: { type: 'string' } } },
        { type: 'number', minimum: 5, maximum: 3 },
      ],
    });
    expect(result.errors).toEqual([]);
    expect(result.warnings).toEqual([
      expect.objectContaining({ pointer: '/anyOf/1' }),
    ]);
  });

  it('refuses an array contract whose root is not an array', () => {
    const { errors } = check(
      { type: 'object', properties: { a: { type: 'string' } } },
      { outputMode: 'array' },
    );
    expect(errors).toEqual([
      expect.objectContaining({
        pointer: '',
        message: expect.stringMatching(/array/),
      }),
    ]);
    expect(
      check(
        { type: 'array', items: { type: 'string' } },
        { outputMode: 'array' },
      ).errors,
    ).toEqual([]);
  });

  /**
   * Strict: what the runtime cannot build fails every call, so it is refused. Advisory: the
   * runtime degrades those parts to "anything" by design, so the contract is saved with a warning.
   */
  it('refuses a strict contract the runtime cannot build', () => {
    const { errors } = check({
      type: 'object',
      properties: { s: { $ref: 'https://example.com/s.json' } },
    });
    expect(errors).toHaveLength(1);
  });

  it('saves the same contract when advisory, with a warning', () => {
    const result = check(
      {
        type: 'object',
        properties: { s: { $ref: 'https://example.com/s.json' } },
      },
      { outputStrict: false },
    );
    expect(result.errors).toEqual([]);
    expect(result.warnings).toEqual([
      expect.objectContaining({ message: expect.stringMatching(/any value/) }),
    ]);
  });

  it('still refuses an advisory contract that can never be satisfied', () => {
    expect(
      check({ type: 'number', minimum: 5, maximum: 3 }, { outputStrict: false })
        .errors,
    ).toHaveLength(1);
  });

  it('reads the three staging prompts that were saved without complaint as broken', () => {
    // reqly so-negative-* (#1452 "Measured on staging").
    expect(
      check({
        type: 'object',
        required: ['summary'],
        properties: { summary: { $ref: '#/$defs/missing' } },
      }).errors,
    ).not.toEqual([]);
    expect(
      check({
        type: 'object',
        required: ['score', 'reason'],
        additionalProperties: false,
        properties: {
          score: { type: 'integer', minimum: 5, maximum: 3 },
          reason: { type: 'string', minLength: 1 },
        },
      }).errors,
    ).not.toEqual([]);
    expect(
      check(
        {
          type: 'array',
          minItems: 3,
          maxItems: 1,
          items: { type: 'string', minLength: 1 },
        },
        { outputMode: 'array' },
      ).errors,
    ).not.toEqual([]);
  });

  /**
   * #1452 review: refuse only what makes EVERY call fail. A contradiction where an answer need not
   * go (an optional property, an empty list's items, an unused definition), or one that rules out
   * only some of the types a node allows, leaves valid answers — warned, not refused.
   */
  describe('only where every answer must go, and only when it rules out every type', () => {
    it('warns about a contradiction in an optional property', () => {
      const result = check({
        type: 'object',
        properties: { score: { type: 'integer', minimum: 5, maximum: 3 } },
      });
      expect(result.errors).toEqual([]);
      expect(result.warnings).toEqual([
        expect.objectContaining({ pointer: '/properties/score' }),
      ]);
    });

    it('warns about the items of a list that may be empty', () => {
      const result = check({
        type: 'object',
        required: ['list'],
        properties: {
          list: {
            type: 'array',
            items: { type: 'string', minLength: 3, maxLength: 1 },
          },
        },
      });
      expect(result.errors).toEqual([]);
      expect(result.warnings).toHaveLength(1);
    });

    it('warns about an unused definition, and about additionalProperties', () => {
      const result = check({
        type: 'object',
        additionalProperties: { type: 'number', minimum: 2, maximum: 1 },
        $defs: { unused: { type: 'string', minLength: 2, maxLength: 1 } },
      });
      expect(result.errors).toEqual([]);
      expect(result.warnings.map((w) => w.pointer).sort()).toEqual([
        '/$defs/unused',
        '/additionalProperties',
      ]);
    });

    it('says nothing about a length bound on a number, which does not apply to it', () => {
      expect(
        check({
          type: 'object',
          required: ['n'],
          properties: { n: { type: 'number', minLength: 4, maxLength: 2 } },
        }),
      ).toEqual({ errors: [], warnings: [] });
    });

    it.each([
      [
        'a nullable number',
        { type: ['number', 'null'], minimum: 5, maximum: 3 },
      ],
      ['a node of any type', { minimum: 5, maximum: 3 }],
    ])('warns when %s can still be matched by another type', (_kind, node) => {
      const result = check({
        type: 'object',
        required: ['n'],
        properties: { n: node },
      });
      expect(result.errors).toEqual([]);
      expect(result.warnings).toHaveLength(1);
    });

    it('refuses a required $ref to a definition no value can satisfy, naming the definition', () => {
      const { errors } = check({
        type: 'object',
        required: ['n'],
        properties: { n: { $ref: '#/$defs/score' } },
        $defs: { score: { type: 'integer', minimum: 5, maximum: 3 } },
      });
      expect(errors).toEqual([
        {
          pointer: '/$defs/score',
          message: 'minimum 5 is greater than maximum 3',
        },
      ]);
    });
  });

  /**
   * StabilityBot on !1212: draft-04 bounds were accepted, but not counted — `minimum` equal to
   * `maximum` with either made exclusive leaves no number. Equal and inclusive is one number.
   */
  /**
   * StabilityBot on !1212: a `type` list was checked name by name only. An empty list admits no
   * value — every call fails where an answer must go, so it is refused even in a contract left
   * unchanged. A repeated name is malformed JSON Schema (the list must be unique).
   */
  /**
   * StabilityBot on !1212: names were looked up with `in`, which also finds what every object
   * inherits. A JSON Schema has only what it lists: `#/__proto__` points at nothing, and a closed
   * object cannot have a required "constructor" it does not list.
   */
  /**
   * StabilityBot on !1212: a tuple position below `minItems` exists in every answer, so it is a
   * place an answer must go — its contradiction refused, like a required property's. Positions at
   * or past `minItems` may be missing: warned.
   */
  /**
   * StabilityBot on !1212 asked to refuse a closed object whose required name no composition
   * branch defines. Measured against the runtime (jsonSchemaToZod, strict): with `anyOf`, `oneOf`
   * or `allOf` beside it, `{ a: 'x' }` IS accepted, so those stay exempt — refusing them would
   * block a contract that works. `patternProperties` is different: the runtime accepts a name only
   * when a pattern matches it, so it exempts only the names its patterns match.
   */
  /**
   * StabilityBot on !1212: bounds were compared as numbers, so an integer range holding no integer
   * (`minimum: 0.5, maximum: 0.5`) passed. For a node that can only be an integer, that range is a
   * contradiction; a node that also allows `number` still has 0.5.
   */
  describe('an integer range that holds no integer', () => {
    it.each([
      [
        { minimum: 0.5, maximum: 0.5 },
        'no integer lies between minimum 0.5 and maximum 0.5',
      ],
      [
        { minimum: 1.2, maximum: 1.8 },
        'no integer lies between minimum 1.2 and maximum 1.8',
      ],
      [
        { exclusiveMinimum: 1, exclusiveMaximum: 2 },
        'no integer lies between exclusiveMinimum 1 and exclusiveMaximum 2',
      ],
    ])('refuses %o where an answer must go', (bounds, message) => {
      expect(
        check({
          type: 'object',
          required: ['n'],
          properties: { n: { type: 'integer', ...bounds } },
        }).errors,
      ).toEqual([{ pointer: '/properties/n', message }]);
    });

    it.each([
      ['an integer in range', { type: 'integer', minimum: 0.5, maximum: 1.5 }],
      [
        'a number, which has 0.5',
        { type: 'number', minimum: 0.5, maximum: 0.5 },
      ],
      [
        'integer or number',
        { type: ['integer', 'number'], minimum: 0.5, maximum: 0.5 },
      ],
    ])('accepts %s', (_case, node) => {
      expect(
        check({ type: 'object', required: ['n'], properties: { n: node } })
          .errors,
      ).toEqual([]);
    });
  });

  describe('a closed object with patternProperties', () => {
    const closed = {
      type: 'object',
      required: ['a'],
      additionalProperties: false,
    };

    it('refuses a required name no pattern matches', () => {
      expect(
        check({ ...closed, patternProperties: { '^z': { type: 'string' } } })
          .errors,
      ).toEqual([
        {
          pointer: '',
          message:
            '"a" is required, but additionalProperties is false and "a" is not in properties',
        },
      ]);
    });

    it.each([
      [
        'a pattern matching it',
        { patternProperties: { '^a$': { type: 'string' } } },
      ],
      [
        'an anyOf branch, which the runtime lets through',
        { anyOf: [{ properties: { b: {} } }] },
      ],
    ])('accepts a required name covered by %s', (_case, extra) => {
      expect(check({ ...closed, ...extra }).errors).toEqual([]);
    });
  });

  describe('a tuple position minItems makes every answer have', () => {
    const contradictory = { type: 'string', minLength: 3, maxLength: 1 };

    it.each([
      ['prefixItems', { prefixItems: [contradictory] }, '/prefixItems/0'],
      ['tuple-form items', { items: [contradictory] }, '/items/0'],
    ])('refuses it in %s', (_form, tuple, pointer) => {
      expect(
        check({ type: 'array', minItems: 1, ...tuple }, { outputMode: 'array' })
          .errors,
      ).toEqual([
        { pointer, message: 'minLength 3 is greater than maxLength 1' },
      ]);
    });

    it.each([
      ['without minItems', { prefixItems: [contradictory] }],
      [
        'at the minItems position',
        { minItems: 1, prefixItems: [{ type: 'string' }, contradictory] },
      ],
    ])('warns about it %s', (_case, tuple) => {
      const result = check(
        { type: 'array', ...tuple },
        { outputMode: 'array' },
      );
      expect(result.errors).toEqual([]);
      expect(result.warnings).toHaveLength(1);
    });
  });

  describe('only names the schema itself lists', () => {
    it.each(['#/__proto__', '#/constructor', '#/$defs/toString'])(
      'refuses a required $ref %s, which points at nothing',
      (ref) => {
        expect(
          check({
            type: 'object',
            required: ['n'],
            properties: { n: { $ref: ref } },
            $defs: {},
          }).errors,
        ).toEqual([
          {
            pointer: '/properties/n',
            message: `$ref "${ref}" points at nothing in this schema`,
          },
        ]);
      },
    );

    it('refuses a required "constructor" a closed object does not list', () => {
      expect(
        check({
          type: 'object',
          required: ['constructor'],
          additionalProperties: false,
          properties: { a: { type: 'string' } },
        }).errors,
      ).toEqual([
        {
          pointer: '',
          message:
            '"constructor" is required, but additionalProperties is false and "constructor" is not in properties',
        },
      ]);
    });
  });

  describe('a type list', () => {
    it('refuses an empty one where an answer must go, even unchanged from the stored version', () => {
      const schema = {
        type: 'object',
        required: ['n'],
        properties: { n: { type: [] } },
      };
      for (const previous of [
        null,
        { outputMode: 'object', outputSchema: schema, outputStrict: true },
      ]) {
        expect(check(schema, { previous }).errors).toEqual([
          {
            pointer: '/properties/n',
            message: '"type" lists no type, so nothing can match it',
          },
        ]);
      }
    });

    it('refuses a repeated name', () => {
      expect(
        check({
          type: 'object',
          properties: { n: { type: ['string', 'string'] } },
        }).errors,
      ).toEqual([
        {
          pointer: '/properties/n',
          message: '"type" lists "string" more than once',
        },
      ]);
    });
  });

  describe('draft-04 exclusive bounds count in a contradiction', () => {
    it.each([
      ['exclusiveMinimum', { minimum: 5, maximum: 5, exclusiveMinimum: true }],
      ['exclusiveMaximum', { minimum: 5, maximum: 5, exclusiveMaximum: true }],
    ])('refuses equal bounds made exclusive by %s: true', (_key, bounds) => {
      expect(
        check({
          type: 'object',
          required: ['n'],
          properties: { n: { type: 'number', ...bounds } },
        }).errors,
      ).toEqual([
        {
          pointer: '/properties/n',
          message:
            'minimum 5 is not below maximum 5, and one of them is exclusive',
        },
      ]);
    });

    it('accepts equal bounds that are both inclusive', () => {
      expect(
        check({
          type: 'object',
          required: ['n'],
          properties: { n: { type: 'number', minimum: 5, maximum: 5 } },
        }).errors,
      ).toEqual([]);
    });

    it('accepts them set to false in an advisory contract', () => {
      // Strict, the runtime cannot build any boolean bound since #1423 (see below).
      expect(
        check(
          {
            type: 'object',
            required: ['n'],
            properties: {
              n: {
                type: 'number',
                minimum: 5,
                maximum: 5,
                exclusiveMinimum: false,
                exclusiveMaximum: false,
              },
            },
          },
          { outputStrict: false },
        ).errors,
      ).toEqual([]);
    });
  });

  describe('JSON Schema the runtime reads fine is not refused', () => {
    /**
     * The runtime's own verdict moved with #1423: its converter now validates a contract with ajv
     * before building it, and ajv reads `exclusiveMinimum`/`exclusiveMaximum` as numbers only. A
     * strict contract with draft-04 booleans therefore fails every call — refused; an advisory one
     * accepts any value there — warned. The keyword check itself still reads them as draft-04.
     */
    const draft04 = {
      type: 'object',
      required: ['n'],
      properties: {
        n: {
          type: 'number',
          minimum: 0,
          exclusiveMinimum: true,
          maximum: 9,
          exclusiveMaximum: true,
        },
      },
    };

    it('refuses draft-04 boolean bounds in a strict contract: the runtime cannot build them', () => {
      expect(check(draft04).errors).toEqual([
        expect.objectContaining({
          pointer: '',
          message: expect.stringContaining(
            'the runtime cannot build this contract',
          ),
        }),
      ]);
    });

    it('warns about them in an advisory contract, which then accepts any value there', () => {
      const result = check(draft04, { outputStrict: false });
      expect(result.errors).toEqual([]);
      expect(result.warnings).toEqual([
        expect.objectContaining({
          message: expect.stringContaining('accept any value'),
        }),
      ]);
    });

    it.each([
      [
        'an allOf branch',
        { allOf: [{ properties: { a: { type: 'string' } } }] },
      ],
      [
        'a sibling $ref',
        {
          $ref: '#/$defs/base',
          $defs: { base: { properties: { a: { type: 'string' } } } },
        },
      ],
    ])(
      'accepts a required name a closed object gets from %s',
      (_kind, extra) => {
        expect(
          check({
            type: 'object',
            required: ['a'],
            additionalProperties: false,
            ...extra,
          }).errors,
        ).toEqual([]);
      },
    );

    it.each([
      [
        'a $ref',
        {
          $ref: '#/$defs/list',
          $defs: { list: { type: 'array', items: { type: 'string' } } },
        },
      ],
      ['allOf', { allOf: [{ type: 'array' }, { items: { type: 'string' } }] }],
      ['anyOf', { anyOf: [{ type: 'array' }, { type: 'null' }] }],
    ])('accepts an array contract whose root is %s', (_kind, schema) => {
      expect(check(schema, { outputMode: 'array' }).errors).toEqual([]);
    });

    it('reports a $ref with a broken escape instead of throwing', () => {
      const run = () =>
        check({
          type: 'object',
          properties: { a: { $ref: '#/$defs/a%2' } },
          $defs: { a: { type: 'string' } },
        });
      expect(run).not.toThrow();
      expect(run().errors).toEqual([
        expect.objectContaining({ pointer: '/properties/a' }),
      ]);
    });
  });

  /**
   * #1452 review: a content-only edit of a prompt that works today must not be blocked by a
   * keyword the checker reads as malformed. Unchanged from the stored version, a malformed keyword
   * is a warning; what makes every call fail stays a refusal either way.
   */
  describe('a contract unchanged from the stored version', () => {
    const malformed = {
      type: 'object',
      properties: { list: { type: 'array', minItems: 'two' } },
    };

    // Advisory: a prompt that works today — the runtime accepts any value where it cannot check.
    // A STRICT contract with a malformed keyword fails every call since #1423 (the runtime cannot
    // build it), so it is refused even unchanged, like any contract every call fails on.
    it('warns about a malformed keyword an advisory contract already had', () => {
      const result = check(malformed, {
        outputStrict: false,
        previous: {
          outputMode: 'object',
          outputSchema: malformed,
          outputStrict: false,
        },
      });
      expect(result.errors).toEqual([]);
      expect(result.warnings).toEqual(
        expect.arrayContaining([
          expect.objectContaining({ pointer: '/properties/list' }),
        ]),
      );
    });

    it('refuses it unchanged in a strict contract, which the runtime cannot build', () => {
      expect(
        check(malformed, {
          previous: {
            outputMode: 'object',
            outputSchema: malformed,
            outputStrict: true,
          },
        }).errors,
      ).toEqual([
        expect.objectContaining({
          message: expect.stringContaining(
            'the runtime cannot build this contract',
          ),
        }),
      ]);
    });

    it('refuses the same keyword in a contract that changed', () => {
      expect(
        check(malformed, {
          previous: {
            outputMode: 'object',
            outputSchema: { type: 'object' },
            outputStrict: true,
          },
        }).errors,
      ).toHaveLength(1);
    });

    it('still refuses a stored contract no answer can satisfy', () => {
      const unsatisfiable = {
        type: 'object',
        required: ['n'],
        properties: { n: { type: 'number', minimum: 5, maximum: 3 } },
      };
      expect(
        check(unsatisfiable, {
          previous: {
            outputMode: 'object',
            outputSchema: unsatisfiable,
            outputStrict: true,
          },
        }).errors,
      ).toHaveLength(1);
    });
  });
});
