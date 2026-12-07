import { Diagnostic, linter } from '@codemirror/lint';
import { Extension } from '@codemirror/state';

import { TemplateVariable } from '../types';
import { extractVariables } from '../utils/compile-handlebars';

/**
 * Handlebars linter extension for CodeMirror 6
 * Validates template syntax and checks for undefined variables
 */
export function handlebarsLinter(variables: TemplateVariable[]): Extension {
  const variableNames = new Set(variables.map((v) => v.name));

  return linter((view) => {
    const diagnostics: Diagnostic[] = [];
    const text = view.state.doc.toString();

    // Extract all variables used in the template
    const usedVariables = extractVariables(text);

    // Check for undefined variables
    for (const variable of usedVariables) {
      if (!variableNames.has(variable)) {
        // Find all occurrences of this undefined variable
        const regex = new RegExp(
          `\\{\\{[#/]?\\s*${variable.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}`,
          'g',
        );
        let match;

        while ((match = regex.exec(text)) !== null) {
          diagnostics.push({
            from: match.index,
            to: match.index + match[0].length,
            severity: 'warning',
            message: `Variable '${variable}' is not defined in the context`,
          });
        }
      }
    }

    // Check for unmatched braces
    const openBraces = (text.match(/\{\{/g) || []).length;
    const closeBraces = (text.match(/\}\}/g) || []).length;

    if (openBraces !== closeBraces) {
      diagnostics.push({
        from: 0,
        to: text.length,
        severity: 'error',
        message: `Unmatched braces: ${openBraces} opening, ${closeBraces} closing`,
      });
    }

    return diagnostics;
  });
}
