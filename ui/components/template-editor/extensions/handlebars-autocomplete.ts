import {
  CompletionContext,
  CompletionResult,
  CompletionSource,
  autocompletion,
  snippetCompletion,
} from '@codemirror/autocomplete';
import { Extension } from '@codemirror/state';

import { TemplateVariable } from '../types';

/**
 * Block helpers with their complete template structures
 */
const BLOCK_HELPERS = [
  {
    label: 'if',
    detail: 'Conditional block',
    info: 'Renders content if condition is truthy',
    template: 'if ${1:condition}}}\n  ${2}\n{{/if',
  },
  {
    label: 'unless',
    detail: 'Inverse conditional block',
    info: 'Renders content if condition is falsy',
    template: 'unless ${1:condition}}}\n  ${2}\n{{/unless',
  },
  {
    label: 'each',
    detail: 'Iteration block',
    info: 'Iterates over an array or object',
    template: 'each ${1:array}}}\n  ${2}\n{{/each',
  },
  {
    label: 'with',
    detail: 'Context block',
    info: 'Changes the context for the block',
    template: 'with ${1:object}}}\n  ${2}\n{{/with',
  },
  {
    label: 'switch',
    detail: 'Multi-branch block',
    info: 'Check a value against multiple cases',
    template:
      'switch ${1:value}}}\n  {{#case ${2:"match"}}}\n    ${3:content}\n  {{/case}}\n  {{#switchDefault}}\n    ${4:fallback}\n  {{/switchDefault}}\n{{/switch',
  },
  {
    label: 'case',
    detail: 'Switch case block',
    info: 'Matches specific values inside a switch block',
    template: 'case ${1:"match"}}}\n  ${2:content}\n{{/case',
  },
  {
    label: 'switchDefault',
    detail: 'Switch default block',
    info: 'Fallback branch for switch blocks',
    template: 'switchDefault}}}\n  ${1:fallback}\n{{/switchDefault',
  },
];

/**
 * Helper functions for inline expressions
 */
const HELPER_FUNCTIONS = [
  {
    label: 'eq',
    detail: 'Equality comparison',
    info: 'Returns true if two values are equal\nUsage: {{#if (eq value1 value2)}}',
    apply: 'eq ${1:a} ${2:b}',
  },
  {
    label: 'ne',
    detail: 'Inequality comparison',
    info: 'Returns true if two values are not equal\nUsage: {{#if (ne value1 value2)}}',
    apply: 'ne ${1:a} ${2:b}',
  },
  {
    label: 'gt',
    detail: 'Greater than',
    info: 'Returns true if first value is greater than second\nUsage: {{#if (gt value1 value2)}}',
    apply: 'gt ${1:a} ${2:b}',
  },
  {
    label: 'lt',
    detail: 'Less than',
    info: 'Returns true if first value is less than second\nUsage: {{#if (lt value1 value2)}}',
    apply: 'lt ${1:a} ${2:b}',
  },
  {
    label: 'and',
    detail: 'Logical AND',
    info: 'Returns true if all arguments are truthy\nUsage: {{#if (and value1 value2 value3)}}',
    apply: 'and ${1:a} ${2:b}',
  },
  {
    label: 'or',
    detail: 'Logical OR',
    info: 'Returns true if any argument is truthy\nUsage: {{#if (or value1 value2 value3)}}',
    apply: 'or ${1:a} ${2:b}',
  },
  {
    label: 'not',
    detail: 'Logical NOT',
    info: 'Inverts truthiness\nUsage: {{#if (not requestContext.threadId)}}',
    apply: 'not ${1:value}',
  },
  {
    label: 'includes',
    detail: 'Collection membership',
    info: 'Checks if an array/string contains a value\nUsage: {{#if (includes requestContext.allowedChannels "app")}}',
    apply: 'includes ${1:collection} ${2:item}',
  },
  {
    label: 'startsWith',
    detail: 'String prefix check',
    info: 'Checks if a string starts with a given prefix\nUsage: {{#if (startsWith requestContext.channelId "web")}}',
    apply: 'startsWith ${1:value} ${2:prefix}',
  },
  {
    label: 'endsWith',
    detail: 'String suffix check',
    info: 'Checks if a string ends with a given suffix\nUsage: {{#if (endsWith requestContext.channelId "ivr")}}',
    apply: 'endsWith ${1:value} ${2:suffix}',
  },
  {
    label: 'default',
    detail: 'Fallback value',
    info: 'Returns fallback when value is empty\nUsage: {{default requestContext.metadata.locale "en-US"}}',
    apply: 'default ${1:value} ${2:fallback}',
  },
  {
    label: 'join',
    detail: 'Join array',
    info: 'Joins array values with a separator\nUsage: {{join requestContext.tags ", "}}',
    apply: 'join ${1:array} ${2:", "}',
  },
  {
    label: 'upper',
    detail: 'Uppercase text',
    info: 'Converts text to uppercase\nUsage: {{upper requestContext.channelId}}',
    apply: 'upper ${1:value}',
  },
  {
    label: 'lower',
    detail: 'Lowercase text',
    info: 'Converts text to lowercase\nUsage: {{lower requestContext.channelId}}',
    apply: 'lower ${1:value}',
  },
  {
    label: 'capitalize',
    detail: 'Capitalize text',
    info: 'Uppercases first letter\nUsage: {{capitalize requestContext.environmentName}}',
    apply: 'capitalize ${1:value}',
  },
  {
    label: 'formatDate',
    detail: 'Format timestamp',
    info: 'Formats ISO date/time strings\nUsage: {{formatDate requestContext.metadata.sessionStart "datetime"}}',
    apply: 'formatDate ${1:value} ${2:format}',
  },
  {
    label: 'formatRelative',
    detail: 'Relative time',
    info: 'Shows relative distance from now\nUsage: {{formatRelative requestContext.metadata.sessionStart}}',
    apply: 'formatRelative ${1:value}',
  },
];

/**
 * Context-aware special variables available in loops
 */
const LOOP_VARIABLES = [
  {
    name: '@index',
    type: 'number',
    description: 'Current iteration index (0-based)',
  },
  {
    name: '@key',
    type: 'string',
    description: 'Current key when iterating over objects',
  },
  {
    name: '@first',
    type: 'boolean',
    description: 'True if this is the first iteration',
  },
  {
    name: '@last',
    type: 'boolean',
    description: 'True if this is the last iteration',
  },
  {
    name: 'this',
    type: 'any',
    description: 'Current item in the iteration',
  },
];

/**
 * Else/else-if snippets for conditional blocks
 */
const ELSE_SNIPPETS = [
  {
    label: 'else',
    detail: 'Else clause',
    info: 'Renders when if/unless condition is false',
    template: 'else}}\n  ${1}',
  },
  {
    label: 'else if',
    detail: 'Else-if clause',
    info: 'Additional condition to check',
    template: 'else if ${1:condition}}\n  ${2}',
  },
];

/**
 * Quick comparison snippets for common patterns
 */
const QUICK_COMPARISONS = [
  {
    label: 'if equals string',
    detail: 'String equality check',
    info: 'Check if a value equals a specific string\nExample: {{#if (eq channelId "web")}}',
    template: 'if (eq ${1:variable} "${2:value}")}\n  ${3:content}\n{{/if',
  },
  {
    label: 'if then else',
    detail: 'If-else block',
    info: 'Complete if-else structure with both branches\nExample: {{#if condition}}...{{else}}...{{/if}}',
    template:
      'if ${1:condition}}}\n  ${2:then content}\n{{else}}\n  ${3:else content}\n{{/if',
  },
  {
    label: 'if equals number',
    detail: 'Number equality check',
    info: 'Check if a value equals a specific number\nExample: {{#if (eq count 5)}}',
    template: 'if (eq ${1:variable} ${2:0})}\n  ${3:content}\n{{/if',
  },
  {
    label: 'if greater than',
    detail: 'Greater than comparison',
    info: 'Check if a number is greater than another\nExample: {{#if (gt count 10)}}',
    template: 'if (gt ${1:variable} ${2:0})}\n  ${3:content}\n{{/if',
  },
  {
    label: 'if less than',
    detail: 'Less than comparison',
    info: 'Check if a number is less than another\nExample: {{#if (lt count 100)}}',
    template: 'if (lt ${1:variable} ${2:0})}\n  ${3:content}\n{{/if',
  },
  {
    label: 'if not equals',
    detail: 'Inequality check',
    info: 'Check if a value does not equal another\nExample: {{#if (ne status "inactive")}}',
    template: 'if (ne ${1:variable} "${2:value}")}\n  ${3:content}\n{{/if',
  },
  {
    label: 'if includes',
    detail: 'Collection contains check',
    info: 'Check if an array or string contains a value\nExample: {{#if (includes channels "app")}}',
    template: 'if (includes ${1:array} "${2:value}")}\n  ${3:content}\n{{/if',
  },
];

function buildBlockHelperOptions(
  query: string,
  options?: { includeQuickComparisons?: boolean; labelPrefix?: string },
) {
  const normalizedQuery = query.toLowerCase();
  const labelPrefix = options?.labelPrefix ?? '#';

  const blockOptions = BLOCK_HELPERS.filter((helper) =>
    helper.label.startsWith(normalizedQuery),
  ).map((helper) =>
    snippetCompletion(`${labelPrefix}${helper.template}`, {
      label: `${labelPrefix}${helper.label}`,
      type: 'keyword',
      detail: helper.detail,
      info: helper.info,
    }),
  );

  if (!options?.includeQuickComparisons) {
    return blockOptions;
  }

  const quickOptions = QUICK_COMPARISONS.filter((snippet) =>
    snippet.label.toLowerCase().includes(normalizedQuery),
  ).map((snippet) =>
    snippetCompletion(`#${snippet.template}`, {
      label: snippet.label,
      type: 'snippet',
      detail: snippet.detail,
      info: snippet.info,
    }),
  );

  return [...blockOptions, ...quickOptions];
}

function buildHelperFunctionOptions(query: string) {
  const normalizedQuery = query.toLowerCase();

  return HELPER_FUNCTIONS.filter((helper) =>
    helper.label.startsWith(normalizedQuery),
  ).map((helper) =>
    snippetCompletion(helper.apply, {
      label: helper.label,
      type: 'function',
      detail: helper.detail,
      info: helper.info,
    }),
  );
}

export function buildHandlebarsHelperOptions(query: string) {
  const normalizedQuery = query.toLowerCase();

  if (normalizedQuery.startsWith('#')) {
    return buildBlockHelperOptions(normalizedQuery.slice(1), {
      includeQuickComparisons: true,
      labelPrefix: '#',
    });
  }

  const blockOptions = buildBlockHelperOptions(normalizedQuery, {
    labelPrefix: '#',
  });
  const helperOptions = buildHelperFunctionOptions(normalizedQuery);

  return [...blockOptions, ...helperOptions];
}

/** @deprecated Use buildHandlebarsHelperOptions */
export function buildFallbackCompletionOptions(query: string) {
  return buildHandlebarsHelperOptions(query);
}

/**
 * Handlebars autocomplete extension for CodeMirror 6
 * Provides variable suggestions when typing inside {{ }}
 * Supports nested property access with dot notation
 * Supports block helper suggestions with auto-generated closing tags
 */
export function handlebarsAutocomplete(
  variables: TemplateVariable[],
  extraSources: CompletionSource[] = [],
): Extension {
  const baseSource = (context: CompletionContext): CompletionResult | null => {
    // Check for else/else-if pattern: {{else or {{else if
    const elseMatch = context.matchBefore(/\{\{else\s*(?:if)?\s*$/);

    if (elseMatch) {
      const query = elseMatch.text.replace(/^\{\{/, '').trim().toLowerCase();

      const options = ELSE_SNIPPETS.filter((snippet) =>
        snippet.label.toLowerCase().startsWith(query),
      ).map((snippet) =>
        snippetCompletion(snippet.template, {
          label: snippet.label,
          type: 'keyword',
          detail: snippet.detail,
          info: snippet.info,
        }),
      );

      if (options.length > 0) {
        return {
          from: elseMatch.from + 2, // Start after {{
          options,
          validFor: /^else\s*(?:if)?\s*$/,
        };
      }
    }

    // Check for block helper pattern: {{#
    const blockHelperMatch = context.matchBefore(/\{\{#\w*$/);

    if (blockHelperMatch) {
      // User is typing a block helper like {{#if or {{#each
      const query = blockHelperMatch.text.replace(/^\{\{#/, '').toLowerCase();
      const options = buildBlockHelperOptions(query, {
        includeQuickComparisons: true,
        labelPrefix: '',
      });

      if (options.length > 0) {
        return {
          from: blockHelperMatch.from + 3, // Start after {{#
          to: context.pos, // Replace up to current cursor position
          options,
          validFor: /^\w*$/,
        };
      }
    }

    // Check for helper function pattern inside parentheses: {{#if (eq
    const helperMatch = context.matchBefore(/\(\s*\w*$/);

    if (helperMatch) {
      const query = helperMatch.text.replace(/^(\(\s*)/, '').toLowerCase();

      const options = HELPER_FUNCTIONS.filter((helper) =>
        helper.label.startsWith(query),
      ).map((helper) =>
        snippetCompletion(helper.apply, {
          label: helper.label,
          type: 'function',
          detail: helper.detail,
          info: helper.info,
        }),
      );

      if (options.length > 0) {
        return {
          from: helperMatch.from + helperMatch.text.indexOf('(') + 1,
          options,
          validFor: /^\w*$/,
        };
      }
    }

    // Match patterns for variable completion:
    // 1. {{ followed by partial path: {{requestContext.
    // 2. {{#if followed by partial path: {{#if requestContext.
    // 3. Inside helpers: {{eq requestContext.
    const before = context.matchBefore(/\{\{(?:#\w+\s+)?[\w.@]*$/);

    if (!before) {
      return null;
    }

    // Check if we're inside an {{#each}} block by looking backwards in the document
    const docText = context.state.doc.sliceString(0, context.pos);
    // Check for {{#each without a closing {{/each}} after it
    const eachMatches = docText.match(/\{\{#each\s+[\w.]+\}\}/g);
    const eachCloseMatches = docText.match(/\{\{\/each\}\}/g);
    const isInsideEach =
      (eachMatches?.length || 0) > (eachCloseMatches?.length || 0);

    // Extract the current path being typed
    let text = before.text;
    // Remove {{ and any helper syntax like #if, #each, etc.
    text = text.replace(/^\{\{(?:#\w+\s+)?/, '');

    const query = text.toLowerCase();

    // If typing @ or starting with @, show loop variables (if in each block)
    if ((query.startsWith('@') || query === '') && isInsideEach) {
      const loopOptions = LOOP_VARIABLES.filter((v) =>
        v.name.toLowerCase().includes(query),
      ).map((v) => ({
        label: v.name,
        type: 'variable',
        detail: v.type,
        info: v.description,
        apply: v.name,
      }));

      if (loopOptions.length > 0 && query.startsWith('@')) {
        return {
          from: before.from + before.text.lastIndexOf('@'),
          options: loopOptions,
          validFor: /^@?\w*$/,
        };
      }
    }

    const lastDotIndex = query.lastIndexOf('.');

    // Determine what we're completing
    let prefix = '';
    let searchTerm = query;

    if (lastDotIndex !== -1) {
      // Completing nested property: "requestContext.user" -> prefix="requestContext.", searchTerm="user"
      prefix = text.substring(0, lastDotIndex + 1);
      searchTerm = query.substring(lastDotIndex + 1);
    }

    // Filter variables based on:
    // 1. If there's a prefix (e.g., "requestContext."), only show children of that path
    // 2. Otherwise, show all variables that match the search term
    const options = variables
      .filter((v) => {
        const varName = v.name.toLowerCase();

        if (prefix) {
          // Must start with the prefix and have more content after it
          return (
            varName.startsWith(prefix.toLowerCase()) &&
            varName.length > prefix.length &&
            varName.substring(prefix.length).includes(searchTerm)
          );
        } else {
          // Show all variables that contain the search term
          return varName.includes(searchTerm);
        }
      })
      .map((v) => {
        // For nested completions, show only the remaining part
        let displayLabel = v.name;
        if (prefix) {
          displayLabel = v.name.substring(prefix.length);
          // Only show the next segment for cleaner UX
          const nextDot = displayLabel.indexOf('.');
          if (nextDot !== -1) {
            displayLabel = displayLabel.substring(0, nextDot);
          }
        }

        return {
          label: displayLabel,
          type: 'variable',
          detail: v.type,
          info: v.description,
          apply: prefix ? displayLabel : v.name,
        };
      })
      // Remove duplicates (e.g., if multiple nested properties exist)
      .filter(
        (option, index, self) =>
          index === self.findIndex((o) => o.label === option.label),
      );

    const replaceFrom =
      lastDotIndex !== -1
        ? before.from + before.text.lastIndexOf('.') + 1
        : before.from +
          before.text.indexOf('{{') +
          (before.text.match(/^\{\{#\w+\s+/)
            ? before.text.match(/^\{\{#\w+\s+/)![0].length
            : 2);

    const helperOptions =
      prefix || lastDotIndex !== -1 ? [] : buildHandlebarsHelperOptions(query);

    const allOptions = [...options, ...helperOptions].filter(
      (option, index, self) =>
        index === self.findIndex((o) => o.label === option.label),
    );

    if (allOptions.length === 0) {
      return null;
    }

    return {
      from: replaceFrom,
      options: allOptions,
      validFor: prefix ? /^[\w]*$/ : /^#?[\w]*$/,
    };
  };

  return autocompletion({
    activateOnTyping: true,
    override: [baseSource, ...extraSources],
  });
}
