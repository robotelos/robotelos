import type {
  CompletionContext,
  CompletionResult,
} from '@codemirror/autocomplete';

import type { TemplateTool } from '../types';

const TOOL_MENTION_REGEX = /(?:Use the tool\s+)?@[A-Za-z0-9_-]*$/i;

function buildReplacement(toolName: string) {
  const sanitized = toolName.replace(/'/g, "\\'");
  return `Use the tool '${sanitized}'`;
}

export function createToolMentionCompletionSource(tools: TemplateTool[]) {
  return (context: CompletionContext): CompletionResult | null => {
    const match = context.matchBefore(TOOL_MENTION_REGEX);
    if (!match) {
      return null;
    }

    const text = match.text;
    const atIndex = text.lastIndexOf('@');
    if (atIndex === -1) {
      return null;
    }

    const query = text.slice(atIndex + 1).toLowerCase();
    const filtered = tools.filter((tool) => {
      const name = tool.name.toLowerCase();
      const title = tool.title?.toLowerCase() ?? '';
      return !query || name.includes(query) || title.includes(query);
    });

    if (filtered.length === 0) {
      return null;
    }

    const options = filtered.map((tool) => {
      const displayName = tool.title?.trim() || tool.name;
      const serverLabel = tool.serverName?.trim();
      const replacement = buildReplacement(displayName);

      return {
        label: displayName,
        type: 'variable',
        detail: serverLabel,
        apply: replacement,
      };
    });

    return {
      from: match.from,
      to: context.pos,
      options,
    };
  };
}
