import { LanguageSupport, StreamLanguage } from '@codemirror/language';
import { Extension } from '@codemirror/state';

/**
 * Creates a hybrid Markdown + Handlebars language mode
 * This allows Markdown syntax highlighting for prose while preserving Handlebars template syntax
 */
export function markdownHandlebars(): Extension {
  // Create a custom parser that recognizes Handlebars within Markdown
  const handlebarsInMarkdown = StreamLanguage.define({
    name: 'markdown-handlebars',
    startState: () => ({
      inHandlebars: false,
      handlebarsDepth: 0,
      blockHelper: false,
    }),
    token: (stream, state) => {
      // Check for Handlebars opening delimiters
      if (stream.match('{{!--')) {
        state.inHandlebars = true;
        state.handlebarsDepth = 1;
        // Consume until closing comment
        while (!stream.eol() && !stream.match('--}}', false)) {
          stream.next();
        }
        if (stream.match('--}}')) {
          state.inHandlebars = false;
          state.handlebarsDepth = 0;
        }
        return 'comment';
      }

      if (stream.match('{{#') || stream.match('{{/') || stream.match('{{^')) {
        state.inHandlebars = true;
        state.handlebarsDepth = 1;
        state.blockHelper = true;
        return 'bracket';
      }

      if (stream.match('{{')) {
        state.inHandlebars = true;
        state.handlebarsDepth = 1;
        state.blockHelper = false;
        return 'bracket';
      }

      // Inside Handlebars
      if (state.inHandlebars) {
        // Check for closing
        if (stream.match('}}')) {
          state.inHandlebars = false;
          state.handlebarsDepth = 0;
          state.blockHelper = false;
          return 'bracket';
        }

        // Handlebars keywords and helpers
        if (
          stream.match(
            /^(if|else|unless|each|with|lookup|log|eq|ne|lt|gt|lte|gte|and|or|not|includes|startsWith|endsWith|default|join|upper|lower|capitalize|formatDate|formatRelative|switch|case|switchDefault)\b/,
          )
        ) {
          return 'keyword';
        }

        // String literals
        if (
          stream.match(/^"([^"\\]|\\.)*"/) ||
          stream.match(/^'([^'\\]|\\.)*'/)
        ) {
          return 'string';
        }

        // Numbers
        if (stream.match(/^-?\d+(\.\d+)?/)) {
          return 'number';
        }

        // Operators
        if (stream.match(/^[=!<>]+/)) {
          return 'operator';
        }

        // Variable names and paths
        if (stream.match(/^[a-zA-Z_$][a-zA-Z0-9_$.]*/)) {
          return 'variableName';
        }

        // Whitespace
        if (stream.match(/^\s+/)) {
          return null;
        }

        // Other characters
        stream.next();
        return null;
      }

      // Not in Handlebars - let Markdown handle it
      // Check for Markdown headers
      if (stream.sol() && stream.match(/^#{1,6}\s/)) {
        stream.skipToEnd();
        return 'heading';
      }

      // Check for Markdown emphasis
      if (stream.match(/^\*\*[^*]+\*\*/)) {
        return 'strong';
      }
      if (stream.match(/^\*[^*]+\*/)) {
        return 'emphasis';
      }
      if (stream.match(/^__[^_]+__/)) {
        return 'strong';
      }
      if (stream.match(/^_[^_]+_/)) {
        return 'emphasis';
      }

      // Check for Markdown code
      if (stream.match(/^`[^`]+`/)) {
        return 'monospace';
      }

      // Check for Markdown links
      if (stream.match(/^\[[^\]]+\]\([^)]+\)/)) {
        return 'link';
      }

      // Check for Markdown lists
      if (stream.sol() && stream.match(/^[-+*]\s/)) {
        return 'list';
      }
      if (stream.sol() && stream.match(/^\d+\.\s/)) {
        return 'list';
      }

      // Default - consume character
      stream.next();
      return null;
    },
  });

  return new LanguageSupport(handlebarsInMarkdown);
}
