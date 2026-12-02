import { HighlightStyle, syntaxHighlighting } from '@codemirror/language';
import { Extension } from '@codemirror/state';
import { tags as t } from '@lezer/highlight';

/**
 * Handlebars syntax highlighting extension for CodeMirror 6
 * Highlights {{ }}, {{# }}, {{/ }}, {{> }} patterns
 */
export function handlebarsHighlight(): Extension {
  const handlebarsHighlightStyle = HighlightStyle.define([
    // Handlebars delimiters
    { tag: t.brace, class: 'cm-handlebars-delimiter' },
    // Handlebars helpers (if, each, with, etc.)
    { tag: t.keyword, class: 'cm-handlebars-helper' },
    // Handlebars variables
    { tag: t.variableName, class: 'cm-handlebars-variable' },
    // Handlebars comments
    { tag: t.comment, class: 'cm-handlebars-comment' },
  ]);

  return syntaxHighlighting(handlebarsHighlightStyle);
}
