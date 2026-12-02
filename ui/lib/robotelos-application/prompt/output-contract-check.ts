import { type JsonSchemaNode, jsonSchemaToZod } from './json-schema-to-zod';

/** One thing wrong with an output contract: WHERE (a JSON pointer, `''` for the root) and what. */
export interface OutputContractProblem {
  readonly pointer: string;
  readonly message: string;
}

export interface OutputContractCheck {
  /** Each makes every call fail: the contract is refused. */
  readonly errors: readonly OutputContractProblem[];
  /** Saved anyway, but the author should know: parts that check nothing, dead alternatives. */
  readonly warnings: readonly OutputContractProblem[];
}

export interface OutputContractCheckInput {
  readonly outputMode?: string | null;
  readonly outputSchema?: unknown;
  readonly outputEnumValues?: readonly string[] | null;
  readonly outputStrict?: boolean | null;
  /**
   * The stored version's contract, on an update. Unchanged from it, a keyword read as malformed is
   * a warning, not a refusal: the prompt is in use as it is, and a content-only edit must not be
   * blocked by the checker's reading of a schema the runtime runs fine. What makes every call fail
   * is refused either way.
   */
  readonly previous?: {
    readonly outputMode?: string | null;
    readonly outputSchema?: unknown;
    readonly outputStrict?: boolean | null;
  } | null;
}

/**
 * A prompt's output contract, checked when the prompt is saved (#1452), the same way the runtime
 * will hold answers to it.
 *
 * Until now only "is a schema there" was checked, so a broken one was found by the first call:
 * every call then failed — "cannot build" for a schema the runtime cannot read, "does not match"
 * for one no answer can satisfy, the model taking the blame. Three things are checked here:
 *
 *  - each keyword holds what JSON Schema says it may (`minItems` a count, `required` a list of
 *    names, `pattern` a regular expression …) and each `$ref` inside the schema resolves;
 *  - no node contradicts itself (a minimum above its maximum, an empty `enum`, a `required` name a
 *    closed object can never have …) — a bounded list, not a satisfiability solver;
 *  - the runtime can build it, with the very function it builds contracts with.
 *
 * A contradiction inside one alternative (`anyOf`, `oneOf`, `not`, `if`/`then`/`else`) only kills
 * that alternative, so it is a warning. An advisory contract whose parts the runtime cannot build
 * is saved with a warning: those parts accept anything by design. Runs in the browser as well as
 * on the server, so it uses no code generation (the web app's CSP has no `unsafe-eval`).
 */
export function checkPromptOutputContract(
  input: OutputContractCheckInput,
): OutputContractCheck {
  const mode = input.outputMode ?? 'text';
  const errors: OutputContractProblem[] = [];
  const warnings: OutputContractProblem[] = [];

  if (mode === 'enum') {
    if ((input.outputEnumValues ?? []).length === 0) {
      errors.push({
        pointer: '',
        message: 'output mode "enum" needs at least one enum value',
      });
    }
    return { errors, warnings };
  }
  if (mode !== 'object' && mode !== 'array') {
    return { errors, warnings };
  }

  const schema = input.outputSchema;
  if (!isPlainObject(schema)) {
    errors.push({
      pointer: '',
      message: `output mode "${mode}" needs a JSON Schema object`,
    });
    return { errors, warnings };
  }

  const unchanged = sameContract(input, input.previous);
  walk(schema, '', 'mandatory', {
    root: schema,
    errors,
    warnings,
    malformedIsError: !unchanged,
    followed: new Set(),
  });
  dropWarningsWhereRefused(errors, warnings);

  if (mode === 'array' && !rootMayBeArray(schema)) {
    errors.push({
      pointer: '',
      message:
        'output mode "array" needs a schema whose root is an array ("type": "array")',
    });
  }

  // Building is the runtime's own verdict; asked only of a contract that is otherwise sound, so
  // the author sees the precise reason above rather than the converter's.
  if (errors.length === 0) {
    const strict = input.outputStrict ?? true;
    const unbuildable = buildFailure(schema);
    if (unbuildable !== undefined && strict) {
      errors.push({
        pointer: '',
        message: `the runtime cannot build this contract: ${unbuildable}`,
      });
    } else if (unbuildable !== undefined) {
      warnings.push({
        pointer: '',
        message: `parts of this advisory contract cannot be checked and accept any value: ${unbuildable}`,
      });
    }
  }

  return { errors, warnings };
}

/**
 * The checked problems as `<pointer>: <reason>`, one per line by default — or joined by
 * `separator`, for a place that does not show line breaks (a form field's message).
 */
export function describeOutputContractProblems(
  problems: readonly OutputContractProblem[],
  separator = '\n',
): string {
  return problems
    .map((p) => `${p.pointer === '' ? '(root)' : p.pointer}: ${p.message}`)
    .join(separator);
}

const TYPE_NAMES: ReadonlySet<string> = new Set([
  'string',
  'number',
  'integer',
  'boolean',
  'object',
  'array',
  'null',
]);

const COUNT_KEYWORDS = [
  'minLength',
  'maxLength',
  'minItems',
  'maxItems',
  'minProperties',
  'maxProperties',
  'minContains',
  'maxContains',
] as const;

const NUMBER_KEYWORDS = [
  'minimum',
  'maximum',
  'exclusiveMinimum',
  'exclusiveMaximum',
  'multipleOf',
] as const;

/** Keywords whose value is one subschema. */
const SINGLE_SUBSCHEMAS = [
  'additionalProperties',
  'unevaluatedProperties',
  'propertyNames',
  'contains',
  'additionalItems',
  'unevaluatedItems',
] as const;

/** Keywords whose value maps names to subschemas. */
const MAPPED_SUBSCHEMAS = [
  'properties',
  'patternProperties',
  '$defs',
  'definitions',
  'dependentSchemas',
] as const;

interface WalkState {
  readonly root: Record<string, unknown>;
  readonly errors: OutputContractProblem[];
  readonly warnings: OutputContractProblem[];
  /** False for a contract unchanged from the stored version (see `previous`). */
  readonly malformedIsError: boolean;
  /** Definitions already walked as mandatory through a `$ref`: a recursive schema ends. */
  readonly followed: Set<string>;
}

/**
 * Where a node sits, for how much a contradiction in it matters:
 *  - `mandatory`: every answer has a value here (the root, a required property, an `allOf` part, the
 *    items of a list that cannot be empty, the target of a `$ref` from such a place) — a
 *    contradiction that rules out every type the node allows makes every call fail: refused;
 *  - `optional`: an answer may leave it out (an optional property, `additionalProperties`, an
 *    unused definition …) — warned;
 *  - `alternative`: one branch of `anyOf`/`oneOf`, or under `not`/`if`/`then`/`else` — warned.
 */
type Place = 'mandatory' | 'optional' | 'alternative';

function walk(
  node: unknown,
  pointer: string,
  place: Place,
  state: WalkState,
): void {
  if (typeof node === 'boolean') {
    return;
  }
  if (!isPlainObject(node)) {
    state.errors.push({
      pointer,
      message: 'a schema must be an object or a boolean',
    });
    return;
  }

  const malformed = malformedKeywords(node);
  for (const message of malformed) {
    (state.malformedIsError ? state.errors : state.warnings).push({
      pointer,
      message,
    });
  }
  if (malformed.length === 0) {
    for (const contradiction of contradictionsOf(node)) {
      const fatal = place === 'mandatory' && contradiction.rulesOutEveryType;
      if (fatal) {
        state.errors.push({ pointer, message: contradiction.message });
      } else {
        state.warnings.push({
          pointer,
          message:
            place === 'alternative'
              ? `this alternative can never match: ${contradiction.message}`
              : !contradiction.rulesOutEveryType
                ? `${contradiction.message}, so only values of another type can match here`
                : `no value can match here: ${contradiction.message}`,
        });
      }
    }
  }

  const ref = node.$ref;
  if (typeof ref === 'string' && ref.startsWith('#')) {
    const target = resolve(state.root, ref);
    if (target === undefined) {
      state.errors.push({
        pointer,
        message: `$ref "${ref}" points at nothing in this schema`,
      });
    } else if (
      place === 'mandatory' &&
      target.pointer !== '' &&
      !state.followed.has(target.pointer)
    ) {
      // A required place's definition is required too; reported where it is defined.
      state.followed.add(target.pointer);
      walk(target.node, target.pointer, 'mandatory', state);
    }
  }

  const below = (inherited: Place): Place =>
    inherited === 'alternative' ? 'alternative' : 'optional';
  const required = new Set(
    Array.isArray(node.required)
      ? node.required.filter((n) => typeof n === 'string')
      : [],
  );

  for (const key of MAPPED_SUBSCHEMAS) {
    const map = node[key];
    if (isPlainObject(map)) {
      for (const [name, child] of Object.entries(map)) {
        const childPlace =
          key === 'properties' && place === 'mandatory' && required.has(name)
            ? 'mandatory'
            : below(place);
        walk(child, `${pointer}/${key}/${escape(name)}`, childPlace, state);
      }
    }
  }
  for (const key of SINGLE_SUBSCHEMAS) {
    if (key in node && node[key] !== undefined) {
      walk(node[key], `${pointer}/${key}`, below(place), state);
    }
  }
  // A list position below `minItems` is in every answer; past it, an answer may stop short.
  const minItems = typeof node.minItems === 'number' ? node.minItems : 0;
  const atPosition = (i: number): Place =>
    i < minItems ? place : below(place);
  if (Array.isArray(node.items)) {
    node.items.forEach((child, i) =>
      walk(child, `${pointer}/items/${i}`, atPosition(i), state),
    );
  } else if (node.items !== undefined) {
    walk(
      node.items,
      `${pointer}/items`,
      minItems >= 1 ? place : below(place),
      state,
    );
  }
  if (Array.isArray(node.prefixItems)) {
    node.prefixItems.forEach((child, i) =>
      walk(child, `${pointer}/prefixItems/${i}`, atPosition(i), state),
    );
  }
  if (Array.isArray(node.allOf)) {
    node.allOf.forEach((child, i) =>
      walk(child, `${pointer}/allOf/${i}`, place, state),
    );
  }
  for (const key of ['anyOf', 'oneOf'] as const) {
    const list = node[key];
    if (Array.isArray(list)) {
      list.forEach((child, i) =>
        walk(child, `${pointer}/${key}/${i}`, 'alternative', state),
      );
    }
  }
  for (const key of ['not', 'if', 'then', 'else'] as const) {
    if (node[key] !== undefined) {
      walk(node[key], `${pointer}/${key}`, 'alternative', state);
    }
  }
}

/** A node refused at one place need not also be warned about from another. */
function dropWarningsWhereRefused(
  errors: readonly OutputContractProblem[],
  warnings: OutputContractProblem[],
): void {
  const refused = new Set(errors.map((e) => e.pointer));
  const kept = warnings.filter((w) => !refused.has(w.pointer));
  const unique = kept.filter(
    (w, i) =>
      kept.findIndex(
        (o) => o.pointer === w.pointer && o.message === w.message,
      ) === i,
  );
  warnings.splice(0, warnings.length, ...unique);
}

/** What JSON Schema says each keyword may hold, for the keywords a contract uses. */
function malformedKeywords(node: Record<string, unknown>): string[] {
  const problems: string[] = [];

  if ('type' in node) {
    const types = Array.isArray(node.type) ? node.type : [node.type];
    for (const type of types) {
      if (typeof type !== 'string' || !TYPE_NAMES.has(type)) {
        problems.push(
          `"type" ${JSON.stringify(type)} is not a JSON Schema type (string, number, integer, boolean, object, array, null)`,
        );
      }
    }
    // The list form must be unique (an empty one is a contradiction, reported there).
    const repeated = types.filter(
      (type, i) => typeof type === 'string' && types.indexOf(type) !== i,
    );
    for (const type of new Set(repeated)) {
      problems.push(`"type" lists ${JSON.stringify(type)} more than once`);
    }
  }

  for (const key of COUNT_KEYWORDS) {
    const value = node[key];
    if (
      value !== undefined &&
      !(typeof value === 'number' && Number.isInteger(value) && value >= 0)
    ) {
      problems.push(
        `"${key}" must be a whole number of 0 or more, not ${JSON.stringify(value)}`,
      );
    }
  }
  for (const key of NUMBER_KEYWORDS) {
    const value = node[key];
    // Draft-04 wrote the exclusive bounds as booleans beside minimum/maximum: well-formed for this
    // check. Whether the runtime can build them is the build step's verdict (since #1423 it cannot,
    // strict: ajv reads them as numbers only).
    const draft04 =
      (key === 'exclusiveMinimum' || key === 'exclusiveMaximum') &&
      typeof value === 'boolean';
    if (
      value !== undefined &&
      !draft04 &&
      !(typeof value === 'number' && Number.isFinite(value))
    ) {
      problems.push(`"${key}" must be a number, not ${JSON.stringify(value)}`);
    }
  }
  if (typeof node.multipleOf === 'number' && node.multipleOf <= 0) {
    problems.push(
      `"multipleOf" must be greater than 0, not ${node.multipleOf}`,
    );
  }
  if (
    'required' in node &&
    !(
      Array.isArray(node.required) &&
      node.required.every((n) => typeof n === 'string')
    )
  ) {
    problems.push('"required" must be a list of property names');
  }
  for (const key of MAPPED_SUBSCHEMAS) {
    if (key in node && !isPlainObject(node[key])) {
      problems.push(`"${key}" must be an object mapping names to schemas`);
    }
  }
  for (const key of ['allOf', 'anyOf', 'oneOf', 'prefixItems'] as const) {
    if (
      key in node &&
      !(Array.isArray(node[key]) && (node[key] as unknown[]).length > 0)
    ) {
      problems.push(`"${key}" must be a non-empty list of schemas`);
    }
  }
  if ('enum' in node && !Array.isArray(node.enum)) {
    problems.push('"enum" must be a list of values');
  }
  if ('pattern' in node) {
    if (typeof node.pattern !== 'string') {
      problems.push('"pattern" must be a regular expression string');
    } else {
      try {
        new RegExp(node.pattern);
      } catch (error) {
        problems.push(
          `"pattern" is not a valid regular expression: ${error instanceof Error ? error.message : String(error)}`,
        );
      }
    }
  }
  if ('$ref' in node && typeof node.$ref !== 'string') {
    problems.push('"$ref" must be a string');
  }
  return problems;
}

interface Contradiction {
  readonly message: string;
  /** False when the node allows another type the contradiction does not touch. */
  readonly rulesOutEveryType: boolean;
}

const ALL_TYPES: readonly string[] = [
  'string',
  'number',
  'boolean',
  'object',
  'array',
  'null',
];

/** The types a node allows (`integer` read as `number`); every type when it names none. */
function allowedTypes(node: Record<string, unknown>): ReadonlySet<string> {
  const declared = Array.isArray(node.type)
    ? node.type
    : node.type === undefined
      ? ALL_TYPES
      : [node.type];
  return new Set(declared.map((t) => (t === 'integer' ? 'number' : String(t))));
}

/** A node no value of the kind a keyword applies to can satisfy, by its own keywords. */
function contradictionsOf(node: Record<string, unknown>): Contradiction[] {
  const problems: Contradiction[] = [];
  const allowed = allowedTypes(node);
  const num = (key: string) =>
    typeof node[key] === 'number' ? (node[key] as number) : undefined;
  /** A bound on `kind` values only: none of them, if the node allows no such value. */
  const onKind = (kind: string, message: string) => {
    if (!allowed.has(kind)) {
      return;
    }
    problems.push({ message, rulesOutEveryType: allowed.size === 1 });
  };

  const bound = (
    kind: string,
    low: string,
    high: string,
    strictly: boolean,
  ) => {
    const lo = num(low);
    const hi = num(high);
    if (
      lo !== undefined &&
      hi !== undefined &&
      (strictly ? lo >= hi : lo > hi)
    ) {
      onKind(
        kind,
        `${low} ${lo} is ${strictly ? 'not below' : 'greater than'} ${high} ${hi}`,
      );
    }
  };
  const boundsBefore = problems.length;
  bound('number', 'minimum', 'maximum', false);
  // Draft-04 makes `minimum`/`maximum` themselves exclusive with a boolean: equal bounds, one of
  // them exclusive, leave no number (greater ones are reported just above).
  const lo = num('minimum');
  const hi = num('maximum');
  if (
    lo !== undefined &&
    lo === hi &&
    (node.exclusiveMinimum === true || node.exclusiveMaximum === true)
  ) {
    onKind(
      'number',
      `minimum ${lo} is not below maximum ${hi}, and one of them is exclusive`,
    );
  }
  bound('number', 'exclusiveMinimum', 'exclusiveMaximum', true);
  bound('number', 'exclusiveMinimum', 'maximum', true);
  bound('number', 'minimum', 'exclusiveMaximum', true);
  // An integer-only node needs an integer in range, not just a non-empty range (0.5..0.5 has none).
  // Reported only when the bounds are not contradictory already.
  if (problems.length === boundsBefore && integerOnly(node)) {
    const gap = emptyIntegerRange(node);
    if (gap) {
      onKind('number', gap);
    }
  }
  bound('string', 'minLength', 'maxLength', false);
  bound('array', 'minItems', 'maxItems', false);
  bound('object', 'minProperties', 'maxProperties', false);
  bound('array', 'minContains', 'maxContains', false);

  if (Array.isArray(node.type) && node.type.length === 0) {
    problems.push({
      message: '"type" lists no type, so nothing can match it',
      rulesOutEveryType: true,
    });
  }
  if (Array.isArray(node.enum) && node.enum.length === 0) {
    problems.push({
      message: '"enum" lists no value, so nothing can match it',
      rulesOutEveryType: true,
    });
  }

  // Properties can also come from composition (`allOf`, `anyOf`, a sibling `$ref` …), which this
  // does not follow — and measured against the runtime (jsonSchemaToZod, strict), a closed object
  // beside composition accepts such a name. Only a closed object without composition is read here.
  // `patternProperties` is no such exemption: the runtime admits a name only when a pattern
  // matches it, so a name is covered by a pattern that matches it.
  const composed = [
    'allOf',
    'anyOf',
    'oneOf',
    '$ref',
    'dependentSchemas',
    'if',
  ].some((key) => node[key] !== undefined);
  if (
    node.additionalProperties === false &&
    Array.isArray(node.required) &&
    !composed
  ) {
    const properties = isPlainObject(node.properties) ? node.properties : {};
    const patterns = isPlainObject(node.patternProperties)
      ? Object.keys(node.patternProperties)
      : [];
    for (const name of node.required) {
      if (
        typeof name === 'string' &&
        !hasOwn(properties, name) &&
        !patterns.some((pattern) => mayMatch(pattern, name))
      ) {
        onKind(
          'object',
          `"${name}" is required, but additionalProperties is false and "${name}" is not in properties`,
        );
      }
    }
  }
  return problems;
}

/** The converter's own reason, or `undefined` when the runtime can build the contract. */
function buildFailure(schema: Record<string, unknown>): string | undefined {
  try {
    jsonSchemaToZod(schema as JsonSchemaNode, { strict: true });
    return undefined;
  } catch (error) {
    const cause = error instanceof Error ? error.cause : undefined;
    if (cause instanceof Error) {
      return cause.message;
    }
    return error instanceof Error ? error.message : String(error);
  }
}

/**
 * Whether the root can be an array: the runtime wraps whatever the schema is as `{items: <schema>}`,
 * so only a root that NAMES a type and leaves `array` out is a contract nobody meant.
 */
function rootMayBeArray(schema: Record<string, unknown>): boolean {
  const type = schema.type;
  if (type === undefined) {
    return true;
  }
  return Array.isArray(type) ? type.includes('array') : type === 'array';
}

/**
 * The node a local `$ref` (`#`, `#/a/b`) names, with its pointer; `undefined` when it names none —
 * a broken percent-escape included, which `decodeURIComponent` would throw on.
 */
function resolve(
  root: Record<string, unknown>,
  ref: string,
): { readonly node: unknown; readonly pointer: string } | undefined {
  if (ref === '#') {
    return { node: root, pointer: '' };
  }
  if (!ref.startsWith('#/')) {
    // An anchor (`#name`): not resolved here; the build check decides.
    return { node: root, pointer: '' };
  }
  let node: unknown = root;
  const keys: string[] = [];
  for (const raw of ref.slice(2).split('/')) {
    let decoded: string;
    try {
      decoded = decodeURIComponent(raw);
    } catch {
      return undefined;
    }
    const key = decoded.replace(/~1/g, '/').replace(/~0/g, '~');
    if (Array.isArray(node)) {
      node = node[Number(key)];
    } else if (isPlainObject(node) && hasOwn(node, key)) {
      node = node[key];
    } else {
      return undefined;
    }
    keys.push(key);
  }
  return node === undefined
    ? undefined
    : { node, pointer: keys.map((k) => `/${escape(k)}`).join('') };
}

/** Whether a node's numbers can only be integers: it names `integer` and not `number`. */
function integerOnly(node: Record<string, unknown>): boolean {
  const declared = Array.isArray(node.type) ? node.type : [node.type];
  return declared.includes('integer') && !declared.includes('number');
}

/**
 * Why an integer node's bounds hold no integer, or `undefined` when they hold one (or are open).
 * Draft-04 boolean `exclusiveMinimum`/`exclusiveMaximum` make `minimum`/`maximum` exclusive.
 */
function emptyIntegerRange(node: Record<string, unknown>): string | undefined {
  const num = (key: string) =>
    typeof node[key] === 'number' ? (node[key] as number) : undefined;
  const lows: Array<[string, number, number]> = [];
  const highs: Array<[string, number, number]> = [];
  const min = num('minimum');
  const max = num('maximum');
  const exMin = num('exclusiveMinimum');
  const exMax = num('exclusiveMaximum');
  if (min !== undefined) {
    lows.push([
      'minimum',
      min,
      node.exclusiveMinimum === true ? Math.floor(min) + 1 : Math.ceil(min),
    ]);
  }
  if (exMin !== undefined) {
    lows.push(['exclusiveMinimum', exMin, Math.floor(exMin) + 1]);
  }
  if (max !== undefined) {
    highs.push([
      'maximum',
      max,
      node.exclusiveMaximum === true ? Math.ceil(max) - 1 : Math.floor(max),
    ]);
  }
  if (exMax !== undefined) {
    highs.push(['exclusiveMaximum', exMax, Math.ceil(exMax) - 1]);
  }
  if (lows.length === 0 || highs.length === 0) {
    return undefined;
  }
  const low = lows.reduce((a, b) => (b[2] > a[2] ? b : a));
  const high = highs.reduce((a, b) => (b[2] < a[2] ? b : a));
  return low[2] > high[2]
    ? `no integer lies between ${low[0]} ${low[1]} and ${high[0]} ${high[1]}`
    : undefined;
}

/**
 * Whether a `patternProperties` pattern matches `name`. A pattern this cannot compile is counted as
 * matching: its own malformedness is reported where `pattern`-like keywords are checked, and an
 * unread pattern must not turn into a refusal here.
 */
function mayMatch(pattern: string, name: string): boolean {
  try {
    return new RegExp(pattern, 'u').test(name);
  } catch {
    return true;
  }
}

/**
 * Whether a JSON object lists `key` itself. `in` also finds what every object inherits
 * (`__proto__`, `constructor`, `toString`), which no parsed schema contains.
 */
function hasOwn(object: object, key: string): boolean {
  return Object.prototype.hasOwnProperty.call(object, key);
}

/** Whether a contract is the stored one: same mode, same strictness, same schema. */
function sameContract(
  next: OutputContractCheckInput,
  previous: OutputContractCheckInput['previous'],
): boolean {
  if (!previous) {
    return false;
  }
  return (
    (next.outputMode ?? 'text') === (previous.outputMode ?? 'text') &&
    (next.outputStrict ?? true) === (previous.outputStrict ?? true) &&
    canonical(next.outputSchema) === canonical(previous.outputSchema)
  );
}

/** JSON with object keys sorted, so key order does not count as a change. */
function canonical(value: unknown): string {
  return JSON.stringify(value ?? null, (_key, v: unknown) =>
    isPlainObject(v)
      ? Object.fromEntries(
          Object.keys(v)
            .sort()
            .map((k) => [k, v[k]]),
        )
      : v,
  );
}

function escape(name: string): string {
  return name.replace(/~/g, '~0').replace(/\//g, '~1');
}

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}
