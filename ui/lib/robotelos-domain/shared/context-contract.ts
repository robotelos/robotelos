export type JsonSchemaRecord = Record<string, unknown>;

export interface VariableCatalogEntry {
  path: string;
  label?: string;
  valueType?: 'string' | 'number' | 'boolean' | 'object';
  description?: string;
}

export interface AgentReleaseContextNamespaceContract {
  schema?: JsonSchemaRecord;
  example?: Record<string, unknown>;
}

export interface AgentReleaseContextContract {
  request: AgentReleaseContextNamespaceContract;
  runtime?: AgentReleaseContextNamespaceContract;
  catalog?: VariableCatalogEntry[];
}

export interface ContextDependency {
  requiredPaths: string[];
  optionalPaths: string[];
}
