export interface TemplateVariable {
  name: string; // e.g., 'requestContext.userId'
  type: string; // e.g., 'string (UUID)'
  description?: string; // Hover documentation
  mockValue?: unknown; // Default mock data
}

export interface TemplateTool {
  id: string;
  name: string;
  title?: string | null;
  serverName?: string | null;
}

export interface TemplateEditorProps {
  value: string;
  onChange: (value: string) => void;

  // Template configuration
  variables: TemplateVariable[];
  /** Variables shown in autocomplete; defaults to `variables` when omitted. */
  autocompleteVariables?: TemplateVariable[];
  availableTools?: TemplateTool[];

  // Mock data for preview
  mockData?: Record<string, unknown>;
  onMockDataChange?: (data: Record<string, unknown>) => void;

  // UI options
  showPreview?: boolean;
  showMockDataEditor?: boolean;
  height?: string;
  placeholder?: string;

  // Validation
  onValidationError?: (errors: string[]) => void;
}

export interface CompilationResult {
  output: string | null;
  error: string | null;
}
