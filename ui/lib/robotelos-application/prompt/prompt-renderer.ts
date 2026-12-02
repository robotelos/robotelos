import type { PromptMessage } from '@robotelos/domain/prompt';
import Handlebars from 'handlebars';
import type { HelperOptions } from 'handlebars';

import { prepareTemplateRenderContext } from '../context-contract/index';

// ── Internal helper types ────────────────────────────────────────────────────

type SwitchHelperData = {
  switchValue?: unknown;
  switchMatched?: boolean;
};

// ── Helper registration (idempotent — safe to call multiple times) ───────────

let _helpersRegistered = false;

function registerHelpers(): void {
  if (_helpersRegistered) return;
  _helpersRegistered = true;

  Handlebars.registerHelper('eq', (a: unknown, b: unknown) => a === b);
  Handlebars.registerHelper('ne', (a: unknown, b: unknown) => a !== b);
  Handlebars.registerHelper('gt', (a: number, b: number) => a > b);
  Handlebars.registerHelper('lt', (a: number, b: number) => a < b);
  Handlebars.registerHelper('not', (value: unknown) => !value);

  Handlebars.registerHelper('and', (...args: unknown[]) => {
    const values = args.slice(0, -1);
    return values.every(Boolean);
  });

  Handlebars.registerHelper('or', (...args: unknown[]) => {
    const values = args.slice(0, -1);
    return values.some(Boolean);
  });

  Handlebars.registerHelper(
    'includes',
    (collection: unknown, item: unknown) => {
      if (Array.isArray(collection)) return collection.includes(item);
      if (typeof collection === 'string')
        return collection.includes(String(item ?? ''));
      return false;
    },
  );

  Handlebars.registerHelper('startsWith', (value: unknown, search: unknown) => {
    if (typeof value !== 'string' || typeof search !== 'string') return false;
    return value.startsWith(search);
  });

  Handlebars.registerHelper('endsWith', (value: unknown, search: unknown) => {
    if (typeof value !== 'string' || typeof search !== 'string') return false;
    return value.endsWith(search);
  });

  Handlebars.registerHelper('default', (value: unknown, fallback: unknown) => {
    if (value === undefined || value === null || value === '') return fallback;
    return value;
  });

  Handlebars.registerHelper('join', (value: unknown, separator = ', ') => {
    if (Array.isArray(value)) return value.join(separator as string);
    return value ?? '';
  });

  Handlebars.registerHelper('upper', (value: unknown) =>
    typeof value === 'string' ? value.toUpperCase() : value,
  );

  Handlebars.registerHelper('lower', (value: unknown) =>
    typeof value === 'string' ? value.toLowerCase() : value,
  );

  Handlebars.registerHelper('capitalize', (value: unknown) => {
    if (typeof value !== 'string' || value.length === 0) return value;
    return value.charAt(0).toUpperCase() + value.slice(1);
  });

  Handlebars.registerHelper(
    'formatDate',
    (value: unknown, format = 'datetime', locale = 'en-US') => {
      const date = value instanceof Date ? value : new Date(String(value));
      if (Number.isNaN(date.getTime())) return '';
      const options: Intl.DateTimeFormatOptions = {};
      if (format === 'date') {
        options.dateStyle = 'medium';
      } else if (format === 'time') {
        options.timeStyle = 'short';
      } else {
        options.dateStyle = 'medium';
        options.timeStyle = 'short';
      }
      return new Intl.DateTimeFormat(locale as string, options).format(date);
    },
  );

  Handlebars.registerHelper(
    'formatRelative',
    (value: unknown, locale = 'en-US') => {
      const date = value instanceof Date ? value : new Date(String(value));
      if (Number.isNaN(date.getTime())) return '';
      const diffMs = date.getTime() - Date.now();
      const absDiff = Math.abs(diffMs);
      const rtf = new Intl.RelativeTimeFormat(locale as string, {
        numeric: 'auto',
      });
      const units: [Intl.RelativeTimeFormatUnit, number][] = [
        ['year', 1000 * 60 * 60 * 24 * 365],
        ['month', 1000 * 60 * 60 * 24 * 30],
        ['week', 1000 * 60 * 60 * 24 * 7],
        ['day', 1000 * 60 * 60 * 24],
        ['hour', 1000 * 60 * 60],
        ['minute', 1000 * 60],
        ['second', 1000],
      ];
      for (const [unit, ms] of units) {
        if (absDiff >= ms || unit === 'second') {
          return rtf.format(Math.round(diffMs / ms), unit);
        }
      }
      return '';
    },
  );

  Handlebars.registerHelper(
    'switch',
    function (
      this: Record<string, unknown> | undefined,
      value: unknown,
      options: HelperOptions,
    ) {
      const data = Handlebars.createFrame(
        (options.data || {}) as SwitchHelperData,
      ) as SwitchHelperData;
      data.switchValue = value;
      data.switchMatched = false;
      const ctx = typeof this === 'object' && this !== null ? this : {};
      return options.fn(ctx, { data });
    },
  );

  Handlebars.registerHelper(
    'case',
    function (this: Record<string, unknown> | undefined, ...args: unknown[]) {
      const options = args.pop() as HelperOptions;
      const data = (options.data || {}) as SwitchHelperData;
      if (data.switchMatched) return '';
      if (args.some((v) => v === data.switchValue)) {
        data.switchMatched = true;
        const ctx = typeof this === 'object' && this !== null ? this : {};
        return options.fn(ctx);
      }
      return '';
    },
  );

  Handlebars.registerHelper(
    'switchDefault',
    function (
      this: Record<string, unknown> | undefined,
      options: HelperOptions,
    ) {
      const data = (options.data || {}) as SwitchHelperData;
      if (!data.switchMatched) {
        const ctx = typeof this === 'object' && this !== null ? this : {};
        return options.fn(ctx);
      }
      return '';
    },
  );
}

// ── Public API ───────────────────────────────────────────────────────────────

/**
 * Compile and render a single Handlebars template string against the provided vars.
 * Registers all custom helpers on first call.
 *
 * @throws {Error} if the template is syntactically invalid.
 */
export function renderTemplate(
  template: string,
  vars: Record<string, unknown>,
): string {
  registerHelpers();
  const compiled = Handlebars.compile(template);
  return compiled(prepareTemplateRenderContext(vars));
}

/**
 * Render a list of MCP-aligned PromptMessages, substituting Handlebars variables in
 * each content block's text.  Returns new message objects; originals are unchanged.
 */
export function renderMessages(
  messages: PromptMessage[],
  vars: Record<string, unknown>,
): PromptMessage[] {
  registerHelpers();
  return messages.map((msg) => ({
    role: msg.role,
    content: msg.content.map((block) => ({
      type: block.type,
      text: renderTemplate(block.text, vars),
    })),
  }));
}

/**
 * Extract all top-level variable references from a Handlebars template.
 * Excludes built-in Handlebars helpers and registered custom helpers.
 *
 * @example extractVariables("Hello {{name}}!") // => ['name']
 */
export function extractVariables(template: string): string[] {
  const HELPER_NAMES = new Set([
    'if',
    'unless',
    'each',
    'with',
    'lookup',
    'log',
    'else',
    'eq',
    'ne',
    'gt',
    'lt',
    'and',
    'or',
    'not',
    'includes',
    'startsWith',
    'endsWith',
    'default',
    'join',
    'upper',
    'lower',
    'capitalize',
    'formatDate',
    'formatRelative',
    'switch',
    'case',
    'switchDefault',
  ]);

  const variables = new Set<string>();
  const regex = /\{\{[#/]?\s*([a-zA-Z_][\w.]*)/g;
  let match: RegExpExecArray | null;

  while ((match = regex.exec(template)) !== null) {
    const name = match[1]!;
    if (!HELPER_NAMES.has(name)) {
      variables.add(name);
    }
  }

  return Array.from(variables);
}
