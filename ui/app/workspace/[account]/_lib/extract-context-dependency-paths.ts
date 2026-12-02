import { normalizeContextPath } from '@robotelos/application/context-contract';

export function extractContextDependencyPaths(content: string): string[] {
  const matches = content.match(
    /\b(?:request|runtime|requestContext)\.[a-zA-Z_][\w.]*/g,
  );

  return Array.from(
    new Set(
      (matches ?? [])
        .map((path) => normalizeContextPath(path.trim()))
        .filter(Boolean),
    ),
  ).sort();
}
