import { Ajv, type ErrorObject, type ValidateFunction } from 'ajv';
import { Ajv2019 } from 'ajv/dist/2019.js';
import { Ajv2020 } from 'ajv/dist/2020.js';
import { type ZodTypeAny, z } from 'zod';

/**
 * A JSON Schema node as a prompt stores it. The named fields are the ones the fallback converter
 * reads; any other JSON Schema keyword is carried through to `z.fromJSONSchema` and ajv.
 */
export interface JsonSchemaNode {
  type?: string | string[];
  properties?: Record<string, JsonSchemaNode>;
  required?: string[];
  items?: JsonSchemaNode;
  enum?: Array<string | number | boolean>;
  minimum?: number;
  maximum?: number;
  minLength?: number;
  maxLength?: number;
  [keyword: string]: unknown;
}

const EMPTY_OBJECT: Record<string, JsonSchemaNode> = Object.freeze({});

function inferType(schema: JsonSchemaNode): string | undefined {
  if (schema.enum && schema.enum.length > 0) {
    return typeof schema.enum[0];
  }
  if (schema.properties) {
    return 'object';
  }
  if (schema.items) {
    return 'array';
  }
  return undefined;
}

/**
 * The validator for a prompt's output contract, built from its JSON Schema (#1407, #1423).
 *
 * Two parts, because neither does both jobs. Zod's own JSON Schema support builds the schema
 * Mastra turns back into JSON Schema for the model, and the runtime's structured output and the
 * workflow `schema_conformance` grader both build from here, so they hold an answer to the same
 * contract. But Zod reads a node that names no `type` as "anything" (`from-json-schema.ts`:
 * `if (!type) return z.any()`), so its `required`, `maximum`, `pattern` … were dropped, and an
 * `allOf` branch shaped like that intersected to nothing. So the answer, as the model wrote it,
 * is first checked by ajv — a JSON Schema validator, the one the #1407 acceptance check used —
 * and only then parsed by Zod. Both must accept it.
 *
 * A schema Zod cannot build, or ajv cannot check, fails a strict contract with the error it
 * always had: a strict contract that cannot be enforced refuses to build rather than pass
 * everything. An advisory contract is checked as far as it can be: Zod falls back to the subset,
 * which degrades unknown parts to "anything", and ajv is left out when it cannot read the schema.
 */
export function jsonSchemaToZod(
  schema: JsonSchemaNode,
  options?: { strict?: boolean },
): ZodTypeAny {
  const strict = options?.strict ?? false;
  const unsupported = (cause: unknown) =>
    new Error(
      `Unsupported JSON Schema node for structured output: ${JSON.stringify(schema)}`,
      { cause },
    );
  const dialect = dialectOf(schema);

  let shape: ZodTypeAny;
  try {
    shape = z.fromJSONSchema(
      forZod(schema, dialect) as Parameters<typeof z.fromJSONSchema>[0],
    ) as ZodTypeAny;
  } catch (cause) {
    if (strict) {
      throw unsupported(cause);
    }
    shape = subsetJsonSchemaToZod(schema, options);
  }

  let validate: ValidateFunction;
  try {
    validate = compileForAjv(schema, dialect);
  } catch (cause) {
    if (strict) {
      throw unsupported(cause);
    }
    return shape;
  }

  // Ajv sees the answer before Zod does: Zod fills a `default` in, so an answer that left a
  // required field out would otherwise reach ajv repaired. In output mode `z.toJSONSchema`
  // describes a pipe by its output side, so the model is still shown `shape` — a copy of it:
  // where the schema refers back to its own root (`$ref` into a recursive `$defs` entry), the
  // root itself would otherwise be moved into the definitions, and the model shown none of it.
  return z
    .unknown()
    .superRefine((value, ctx) => {
      if (validate(value)) {
        return;
      }
      // The caller is told what was expected from the issue's kind (#930), and Zod's kinds are
      // the ones it knows. So where Zod sees the breach too, its issues are reported, as before
      // #1423; ajv's own are added for the places Zod alone would have let through.
      const zodResult = shape.safeParse(value);
      const zodIssues: ReadonlyArray<{ path: PropertyKey[] }> =
        zodResult.success ? [] : zodResult.error.issues;
      const reported = new Set(zodIssues.map((issue) => pathKey(issue.path)));
      const ajvIssues = ajvIssuesOf(validate.errors ?? [], value).filter(
        (issue) => !reported.has(pathKey(issue.path)),
      );
      for (const issue of [...zodIssues, ...ajvIssues]) {
        ctx.addIssue(issue as Parameters<typeof ctx.addIssue>[0]);
      }
    })
    .pipe(shape.clone());
}

function pathKey(path: readonly PropertyKey[]): string {
  return JSON.stringify(path.map(String));
}

/**
 * Ajv's errors as Zod issues. A failed `anyOf`/`oneOf` is one issue: ajv also lists why each
 * alternative failed, which read as if every alternative were required.
 */
function ajvIssuesOf(
  errors: readonly ErrorObject[],
  value: unknown,
): Array<{ path: PropertyKey[] }> {
  const unions = errors
    .filter((error) => error.keyword === 'anyOf' || error.keyword === 'oneOf')
    .map((error) => `${error.schemaPath}/`);
  return errors
    .filter(
      (error) => !unions.some((union) => error.schemaPath.startsWith(union)),
    )
    .map((error) => issueOf(error, value));
}

/**
 * An ajv error as the Zod issue that names the same expectation, so the caller is told "Expected
 * at most 3" rather than "Invalid value". Every field, the message included, comes from the
 * schema, never the value: an issue can reach an end customer (#930).
 */
function issueOf(
  error: ErrorObject,
  value: unknown,
): { path: PropertyKey[] } & Record<string, unknown> {
  const path = pathOf(error, value);
  const params = error.params as Record<string, unknown>;
  const exclusive = error.keyword.startsWith('exclusive');
  switch (error.keyword) {
    case 'type': {
      const expected = String(params.type).split(',').join(' | ');
      return {
        code: 'invalid_type',
        expected,
        message: `Expected ${expected}`,
        path,
      };
    }
    case 'minimum':
    case 'exclusiveMinimum':
    case 'minLength':
    case 'minItems':
    case 'minProperties':
      return {
        code: 'too_small',
        minimum: params.limit,
        inclusive: !exclusive,
        origin: originOf(error.keyword),
        message: `Expected ${exclusive ? 'more than' : 'at least'} ${String(params.limit)}`,
        path,
      };
    case 'maximum':
    case 'exclusiveMaximum':
    case 'maxLength':
    case 'maxItems':
    case 'maxProperties':
      return {
        code: 'too_big',
        maximum: params.limit,
        inclusive: !exclusive,
        origin: originOf(error.keyword),
        message: `Expected ${exclusive ? 'less than' : 'at most'} ${String(params.limit)}`,
        path,
      };
    case 'enum':
    case 'const': {
      const values =
        error.keyword === 'enum'
          ? (params.allowedValues as unknown[])
          : [params.allowedValue];
      return {
        code: 'invalid_value',
        values,
        message: `Expected one of ${values.map((allowed) => `'${String(allowed)}'`).join(' | ')}`,
        path,
      };
    }
    case 'additionalProperties':
      // The key is the model's, so it is not carried: the caller never sees it (#930).
      return {
        code: 'unrecognized_keys',
        keys: [],
        message: 'Unrecognized key(s) in object',
        path,
      };
    case 'required':
      return {
        code: 'custom',
        message: 'Required',
        path: [...path, String(params.missingProperty)],
      };
    default:
      // Ajv builds these from the schema ("must match pattern \"^x$\"").
      return {
        code: 'custom',
        message: error.message ?? 'Invalid value',
        path,
      };
  }
}

function originOf(keyword: string): string {
  if (keyword.endsWith('Length')) return 'string';
  if (keyword.endsWith('Items')) return 'array';
  if (keyword.endsWith('Properties')) return 'object';
  return 'number';
}

/** Where ajv found the error, as a Zod path: array indexes are numbers, as Zod reports them. */
function pathOf(error: ErrorObject, value: unknown): PropertyKey[] {
  if (error.instancePath === '') {
    return [];
  }
  const path: PropertyKey[] = [];
  let node = value;
  for (const raw of error.instancePath.slice(1).split('/')) {
    const segment = raw.replace(/~1/g, '/').replace(/~0/g, '~');
    const key = Array.isArray(node) ? Number(segment) : segment;
    path.push(key);
    node =
      node !== null && typeof node === 'object'
        ? (node as Record<PropertyKey, unknown>)[key]
        : undefined;
  }
  return path;
}

/**
 * The JSON Schema dialect a contract is read in. Ajv checks 2020-12, 2019-09 and draft-07;
 * draft-06 and draft-04 are read as draft-07, with draft-04's boolean `exclusiveMinimum` /
 * `exclusiveMaximum` turned into bounds. A contract that declares none — or one nothing here
 * knows — is read as 2020-12, as Zod reads it, unless it is written in draft-07's own forms
 * (the array form of `items`, `additionalItems`, `dependencies`), which 2020-12 would ignore.
 */
type Dialect = '2020-12' | '2019-09' | 'draft-07' | 'draft-04';

const DECLARED_DIALECTS: Record<string, Dialect> = {
  'json-schema.org/draft/2020-12/schema': '2020-12',
  'json-schema.org/draft/2019-09/schema': '2019-09',
  'json-schema.org/draft-07/schema': 'draft-07',
  'json-schema.org/draft-06/schema': 'draft-07',
  'json-schema.org/draft-04/schema': 'draft-04',
};

/** The spelling `z.fromJSONSchema` recognises, for each dialect read here. */
const ZOD_SPELLING: Record<Dialect, string> = {
  '2020-12': 'https://json-schema.org/draft/2020-12/schema',
  // Zod knows no 2019-09. The only thing its version decides is where a `$ref` looks: `$defs`
  // under 2020-12, `definitions` otherwise. 2019-09 is the dialect that introduced `$defs`, so it
  // is read as 2020-12 — on purpose, not by Zod's default for a spelling it does not know.
  '2019-09': 'https://json-schema.org/draft/2020-12/schema',
  'draft-07': 'http://json-schema.org/draft-07/schema#',
  'draft-04': 'http://json-schema.org/draft-04/schema#',
};

function dialectOf(schema: JsonSchemaNode): Dialect {
  const declared =
    typeof schema.$schema === 'string'
      ? DECLARED_DIALECTS[
          schema.$schema.replace(/^https?:\/\//, '').replace(/#$/, '')
        ]
      : undefined;
  if (declared) {
    return declared;
  }
  let draft07Forms = false;
  visitSchemas(schema, (node) => {
    if (
      Array.isArray(node.items) ||
      node.additionalItems !== undefined ||
      node.dependencies !== undefined
    ) {
      draft07Forms = true;
    }
  });
  return draft07Forms ? 'draft-07' : '2020-12';
}

/** The schema as Zod reads it: `$schema` spelt the one way Zod recognises (`detectVersion`). */
function forZod(schema: JsonSchemaNode, dialect: Dialect): JsonSchemaNode {
  const spelling = ZOD_SPELLING[dialect];
  if (schema.$schema === undefined || schema.$schema === spelling) {
    return schema;
  }
  return { ...schema, $schema: spelling };
}

const VALIDATORS = new Map<string, ValidateFunction>();
const VALIDATOR_CACHE_SIZE = 64;

/**
 * The ajv validator for the contract. Ajv is told the dialect by its class, so `$schema` is left
 * out; so is OpenAPI's `nullable`, which is no JSON Schema keyword — Zod ignores it too — and which
 * ajv refuses without a sibling `type`.
 *
 * One ajv per schema, because an instance keeps every schema it compiled and refuses a second
 * one with the same `$id`; the validators are kept for the last few schemas, because contracts
 * are built per turn and the grader builds each one twice.
 */
function compileForAjv(
  schema: JsonSchemaNode,
  dialect: Dialect,
): ValidateFunction {
  const prepared = JSON.parse(JSON.stringify(schema)) as JsonSchemaNode;
  delete prepared.$schema;
  visitSchemas(prepared, (node) => {
    delete node.nullable;
    if (dialect === 'draft-04') {
      for (const [flag, bound] of [
        ['exclusiveMinimum', 'minimum'],
        ['exclusiveMaximum', 'maximum'],
      ] as const) {
        if (typeof node[flag] === 'boolean') {
          if (node[flag] && typeof node[bound] === 'number') {
            node[flag] = node[bound];
            delete node[bound];
          } else {
            delete node[flag];
          }
        }
      }
    }
  });

  const key = `${dialect}\n${JSON.stringify(prepared)}`;
  const cached = VALIDATORS.get(key);
  if (cached) {
    VALIDATORS.delete(key);
    VALIDATORS.set(key, cached);
    return cached;
  }
  const validate = newAjv(dialect).compile(prepared);
  VALIDATORS.set(key, validate);
  if (VALIDATORS.size > VALIDATOR_CACHE_SIZE) {
    VALIDATORS.delete(VALIDATORS.keys().next().value!);
  }
  return validate;
}

function newAjv(dialect: Dialect): Ajv {
  const options = {
    allErrors: true,
    // Annotations (`title`, `examples`, `x-…`) and formats only Zod knows (`e164`) are not errors
    // in a contract: Zod still checks those formats.
    strict: false,
    // Patterns as Zod reads them, with `new RegExp(pattern)`: under the `u` flag ajv uses by
    // default, an escape such as `\-` is a syntax error, and the contract would not build.
    unicodeRegExp: false,
    logger: false as const,
  };
  const ajv =
    dialect === '2020-12'
      ? new Ajv2020(options)
      : dialect === '2019-09'
        ? new Ajv2019(options)
        : new Ajv(options);
  for (const [name, format] of Object.entries(ZOD_FORMATS)) {
    const check = format();
    ajv.addFormat(name, {
      type: 'string',
      validate: (value: string) => check.safeParse(value).success,
    });
  }
  return ajv;
}

/**
 * The formats ajv checks, by Zod's own definition — the ones `z.fromJSONSchema` maps a JSON
 * Schema `format` to — so the two never disagree about what an email or a date is. Built on
 * demand: a page that imports this module for something else must not pay for ajv.
 */
const ZOD_FORMATS: Record<string, () => ZodTypeAny> = {
  email: () => z.email(),
  uri: () => z.url(),
  uuid: () => z.uuid(),
  'date-time': () => z.iso.datetime({ offset: true }),
  date: () => z.iso.date(),
  duration: () => z.iso.duration(),
  hostname: () => z.hostname(),
  ipv4: () => z.ipv4(),
  ipv6: () => z.ipv6(),
};

/** The keywords whose value is a subschema, a list of them, or a map of named ones. */
const SUBSCHEMA = [
  'not',
  'if',
  'then',
  'else',
  'contains',
  'additionalProperties',
  'additionalItems',
  'propertyNames',
  'unevaluatedItems',
  'unevaluatedProperties',
  'items',
] as const;
const SUBSCHEMA_LISTS = [
  'allOf',
  'anyOf',
  'oneOf',
  'prefixItems',
  'items',
] as const;
const SUBSCHEMA_MAPS = [
  'properties',
  'patternProperties',
  '$defs',
  'definitions',
  'dependentSchemas',
  'dependencies',
] as const;

/**
 * Calls `visit` on every schema object in the tree — never on a value (`enum`, `const`,
 * `default`, `examples`) or on a property NAME, which may be any word, `nullable` included.
 */
function visitSchemas(
  node: unknown,
  visit: (schema: JsonSchemaNode) => void,
): void {
  if (node === null || typeof node !== 'object' || Array.isArray(node)) {
    return;
  }
  const schema = node as JsonSchemaNode;
  visit(schema);
  for (const keyword of SUBSCHEMA) {
    visitSchemas(schema[keyword], visit);
  }
  for (const keyword of SUBSCHEMA_LISTS) {
    const list = schema[keyword];
    if (Array.isArray(list)) {
      for (const entry of list) visitSchemas(entry, visit);
    }
  }
  for (const keyword of SUBSCHEMA_MAPS) {
    const map = schema[keyword];
    if (map !== null && typeof map === 'object' && !Array.isArray(map)) {
      // `dependencies` maps to a schema or to a list of names; `visitSchemas` skips the lists.
      for (const entry of Object.values(map)) visitSchemas(entry, visit);
    }
  }
}

/** The hand-written subset, kept only as the advisory fallback. */
function subsetJsonSchemaToZod(
  schema: JsonSchemaNode,
  options?: { strict?: boolean },
): ZodTypeAny {
  const baseType =
    (typeof schema.type === 'string' ? schema.type : undefined) ??
    inferType(schema);
  const strict = options?.strict ?? false;

  switch (baseType) {
    case 'object': {
      const properties = schema.properties ?? EMPTY_OBJECT;
      const required = new Set(schema.required ?? []);
      const shape: Record<string, ZodTypeAny> = {};
      for (const [key, value] of Object.entries(properties)) {
        let field = subsetJsonSchemaToZod(value ?? {}, options);
        if (!required.has(key)) {
          field = field.optional();
        }
        shape[key] = field;
      }
      return z.object(shape);
    }
    case 'array':
      return z.array(subsetJsonSchemaToZod(schema.items ?? {}, options));
    case 'number': {
      let result = z.number();
      if (typeof schema.minimum === 'number')
        result = result.min(schema.minimum);
      if (typeof schema.maximum === 'number')
        result = result.max(schema.maximum);
      return result;
    }
    case 'integer': {
      let result = z.number().int();
      if (typeof schema.minimum === 'number')
        result = result.min(schema.minimum);
      if (typeof schema.maximum === 'number')
        result = result.max(schema.maximum);
      return result;
    }
    case 'boolean':
      return z.boolean();
    case 'string': {
      if (schema.enum && schema.enum.length > 0) {
        const enumValues = schema.enum.map(String);
        const [first, ...rest] = enumValues;
        if (first) {
          return z.enum([first, ...rest] as [string, ...string[]]);
        }
      }
      let result = z.string();
      if (typeof schema.minLength === 'number')
        result = result.min(schema.minLength);
      if (typeof schema.maxLength === 'number')
        result = result.max(schema.maxLength);
      return result;
    }
    default:
      if (strict) {
        throw new Error(
          `Unsupported JSON Schema node for structured output: ${JSON.stringify(schema)}`,
        );
      }
      return z.any();
  }
}

export function normalizePromptJsonSchema(
  schema: Record<string, unknown> | null | undefined,
): JsonSchemaNode | null {
  if (!schema || typeof schema !== 'object' || Array.isArray(schema)) {
    return null;
  }
  return schema as JsonSchemaNode;
}
