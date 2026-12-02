export interface JsonSchemaNode {
  type?: string;
  title?: string;
  description?: string;
  properties?: Record<string, JsonSchemaNode>;
  required?: string[];
  items?: JsonSchemaNode;
  enum?: Array<string | number | boolean>;
  default?: unknown;
  format?: string;
  minimum?: number;
  maximum?: number;
  minLength?: number;
  maxLength?: number;
  anyOf?: JsonSchemaNode[];
  oneOf?: JsonSchemaNode[];
}

const EMPTY_SCHEMA: JsonSchemaNode = { type: 'object', properties: {} };

export function normalizeJsonSchema(schema: unknown): JsonSchemaNode {
  if (!schema) {
    return EMPTY_SCHEMA;
  }

  if (typeof schema === 'string') {
    try {
      const parsed = JSON.parse(schema);
      return normalizeJsonSchema(parsed);
    } catch {
      return EMPTY_SCHEMA;
    }
  }

  if (typeof schema === 'object') {
    return schema as JsonSchemaNode;
  }

  return EMPTY_SCHEMA;
}

export function stringifyJsonSchema(
  schema: JsonSchemaNode | null | undefined,
): string {
  return JSON.stringify(schema ?? EMPTY_SCHEMA, null, 2);
}

/**
 * True when the schema is empty or only a generic `object` shell (no properties,
 * no discriminated variants, etc.). Many MCP `tools/list` payloads omit rich JSON Schema.
 */
export function isTrivialJsonSchema(schema: unknown): boolean {
  const n = normalizeJsonSchema(schema);
  const props = n.properties;
  if (props && Object.keys(props).length > 0) {
    return false;
  }
  if (n.items) {
    return false;
  }
  if (n.enum && n.enum.length > 0) {
    return false;
  }
  if ((n.anyOf?.length ?? 0) > 0 || (n.oneOf?.length ?? 0) > 0) {
    return false;
  }
  const t = n.type;
  if (t && t !== 'object') {
    return false;
  }
  return true;
}
