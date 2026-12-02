import {
  extractVariables as _extractVariables,
  renderTemplate,
} from '@robotelos/application/prompt';

import { CompilationResult } from '../types';

/**
 * Compile a Handlebars template with provided data.
 * Delegates to the shared renderTemplate from @robotelos/application/prompt.
 */
export function compileHandlebars(
  template: string,
  data: Record<string, unknown>,
): CompilationResult {
  try {
    const output = renderTemplate(template, data);
    return { output, error: null };
  } catch (error) {
    const errorMessage = error instanceof Error ? error.message : String(error);
    return { output: null, error: errorMessage };
  }
}

/**
 * Extract variable references from a Handlebars template.
 * Delegates to the shared extractVariables from @robotelos/application/prompt.
 */
export { _extractVariables as extractVariables };
