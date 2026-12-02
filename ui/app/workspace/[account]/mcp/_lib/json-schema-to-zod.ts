import { type ZodTypeAny, z } from 'zod';

import type { JsonSchemaNode } from './json-schema';

const EMPTY_OBJECT: Record<string, JsonSchemaNode> = Object.freeze({});

export function jsonSchemaToZod(
  schema: JsonSchemaNode | undefined,
): ZodTypeAny {
  if (!schema) {
    return z.any();
  }

  const baseType = schema.type ?? inferType(schema);

  switch (baseType) {
    case 'object':
      return buildObjectSchema(schema);
    case 'array':
      return buildArraySchema(schema);
    case 'number':
      return buildNumberSchema(schema, false);
    case 'integer':
      return buildNumberSchema(schema, true);
    case 'boolean':
      return buildBooleanSchema(schema);
    case 'string':
      return buildStringSchema(schema);
    default:
      return z.any();
  }
}

function inferType(schema: JsonSchemaNode): string | undefined {
  if (schema.enum) {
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

function buildObjectSchema(schema: JsonSchemaNode): ZodTypeAny {
  const properties = schema.properties ?? EMPTY_OBJECT;
  const required = new Set(schema.required ?? []);

  const shape: Record<string, ZodTypeAny> = {};

  for (const [key, value] of Object.entries(properties) as [
    string,
    JsonSchemaNode,
  ][]) {
    const propertySchema = value ?? {};
    let fieldSchema = jsonSchemaToZod(propertySchema);

    if (!required.has(key)) {
      fieldSchema = fieldSchema.optional();
    }

    if (propertySchema.description) {
      fieldSchema = fieldSchema.describe(propertySchema.description);
    }

    if (propertySchema.default !== undefined) {
      fieldSchema = fieldSchema.prefault(propertySchema.default);
    }

    shape[key] = fieldSchema;
  }

  return z.object(shape);
}

function buildArraySchema(schema: JsonSchemaNode): ZodTypeAny {
  const itemSchema = jsonSchemaToZod(schema.items ?? {});
  return z.array(itemSchema);
}

function buildNumberSchema(
  schema: JsonSchemaNode,
  integer: boolean,
): ZodTypeAny {
  let result = z.number();

  if (integer) {
    result = result.int();
  }

  if (typeof schema.minimum === 'number') {
    result = result.min(schema.minimum);
  }

  if (typeof schema.maximum === 'number') {
    result = result.max(schema.maximum);
  }

  return applyCommonMeta(result, schema);
}

function buildBooleanSchema(schema: JsonSchemaNode): ZodTypeAny {
  const result = z.boolean();
  return applyCommonMeta(result, schema);
}

function buildStringSchema(schema: JsonSchemaNode): ZodTypeAny {
  if (schema.enum && schema.enum.length > 0) {
    const enumValues = schema.enum.map(String);
    const [first, ...rest] = enumValues;
    if (first === undefined) {
      return z.string();
    }
    const result = z.enum([first, ...rest] as [string, ...string[]]);
    return applyCommonMeta(result, schema);
  }

  let result = z.string();

  if (typeof schema.minLength === 'number') {
    result = result.min(schema.minLength);
  }

  if (typeof schema.maxLength === 'number') {
    result = result.max(schema.maxLength);
  }

  return applyCommonMeta(result, schema);
}

function applyCommonMeta<T extends ZodTypeAny>(
  zodSchema: T,
  schema: JsonSchemaNode,
): T {
  let result: ZodTypeAny = zodSchema;

  // Default FIRST, description LAST. In Zod 4 `.default()` returns a new wrapper
  // schema and a description set before it is lost -- measured -- so a tool
  // parameter with both would silently drop its description.
  if (schema.default !== undefined) {
    result = result.prefault(schema.default as never);
  }

  if (schema.description) {
    result = result.describe(schema.description);
  }

  return result as T;
}
