import type { APIRequestContext } from '@playwright/test';
import { randomInt } from 'node:crypto';

// The account the tests work in: the personal account of the signed-in user, which support/global-setup.ts
// finds after the login (the slug of a workspace is the account id). The session itself
// is the storageState of the `live` project (playwright.config.ts): a spec sets none of its own.
export const WORKSPACE_SLUG = process.env.PLAYWRIGHT_WORKSPACE_SLUG ?? 'robotelos';

/**
 * The B2B2C suites need TWO workspaces, because half of what they assert is that
 * a surface is absent on the other side: Parties and Product Offerings only in
 * Publisher mode, Channels and Integrations only in Workplace. So each mode gets
 * its own configurable slug rather than sharing `WORKSPACE_SLUG`.
 *
 * The defaults are the seeded local names, so a plain `pnpm test:e2e` is
 * unchanged. Point them elsewhere — a staging workspace, a dedicated
 * `e2e-crud-*` one — and every page object follows, provided it builds its
 * `urlPattern` with the helpers below rather than writing the slug out.
 */
export const WORKSPACE_PUBLISHER_SLUG =
  process.env.PLAYWRIGHT_PUBLISHER_SLUG ??
  process.env.PLAYWRIGHT_WORKSPACE_SLUG ??
  'robotelos';
export const WORKSPACE_WORKPLACE_SLUG =
  process.env.PLAYWRIGHT_WORKPLACE_SLUG ?? 'robotelos-workplace';

/**
 * Account ids, not slugs, because the API-level cases address the workspace by
 * id (`X-Party-Id` routing, the REST integrity cases). A different workspace has
 * different ids, so these have to move with the slugs.
 */
export const WORKSPACE_PUBLISHER_ACCOUNT_ID =
  process.env.PLAYWRIGHT_PUBLISHER_ACCOUNT_ID ??
  'ee000000-0000-0000-0000-000000000001';
export const WORKSPACE_WORKPLACE_ACCOUNT_ID =
  process.env.PLAYWRIGHT_WORKPLACE_ACCOUNT_ID ??
  'ee000000-0000-0000-0000-000000000002';
/** Seeded publisher agent used in product-mode E2E. */
export const WORKSPACE_PUBLISHER_SEEDED_AGENT_ID =
  process.env.PLAYWRIGHT_PUBLISHER_AGENT_ID ??
  '70000000-0000-0000-0000-000000000001';
/** @deprecated Use WORKSPACE_PUBLISHER_ACCOUNT_ID */
export const WORKSPACE_TEAM_ACCOUNT_ID = WORKSPACE_PUBLISHER_ACCOUNT_ID;
export const WORKSPACE_BASE = `/workspace/${WORKSPACE_SLUG}`;
export const WORKSPACE_PUBLISHER_BASE = `/workspace/${WORKSPACE_PUBLISHER_SLUG}`;
export const WORKSPACE_WORKPLACE_BASE = `/workspace/${WORKSPACE_WORKPLACE_SLUG}`;

/**
 * A navigation `urlPattern` scoped to the active workspace slug.
 *
 * The page objects used to hardcode `/workspace/robotelos/…` in these patterns, so
 * pointing the suite at any other workspace (a dedicated `e2e-crud` one, say)
 * silently hung — the goto navigated to the right URL but waited on a pattern
 * that never matched. Build the pattern from `WORKSPACE_SLUG` instead. `rest` is
 * raw regex source for the path after the slug (e.g. `prompts(?:\?|$)`); the
 * slug is regex-escaped in case it ever contains a special character. `flags`
 * passes through to the RegExp (e.g. `'i'`).
 */
export function workspaceRoutePattern(rest: string, flags?: string): RegExp {
  return slugRoutePattern(WORKSPACE_SLUG, rest, flags);
}

/**
 * The same, for the Publisher and Workplace workspaces.
 *
 * These exist because the B2B2C page objects navigated to
 * `WORKSPACE_PUBLISHER_BASE` while waiting on `workspaceRoutePattern(...)`,
 * which derives from `WORKSPACE_SLUG` — a different variable. With the defaults
 * both read `robotelos` and the mismatch is invisible; configure the publisher slug
 * and the goto lands on the right page while the wait never matches. That is the
 * silent hang the comment above describes, one variable over.
 *
 * `rest` may be empty for the section root (e.g. `parties$`); pass it as the
 * regex source you want after the slug.
 */
export function publisherRoutePattern(rest: string, flags?: string): RegExp {
  return slugRoutePattern(WORKSPACE_PUBLISHER_SLUG, rest, flags);
}

export function workplaceRoutePattern(rest: string, flags?: string): RegExp {
  return slugRoutePattern(WORKSPACE_WORKPLACE_SLUG, rest, flags);
}

function slugRoutePattern(slug: string, rest: string, flags?: string): RegExp {
  const escaped = slug.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  return new RegExp(`/workspace/${escaped}/${rest}`, flags);
}

const E2E_MCP_MANAGEMENT_PORT = process.env.E2E_MCP_SERVER_PORT ?? '3030';

/**
 * Base MCP HTTP URL — must match the seeded MCP server address of the stack (`robotelos-mcp-server` uses `localhost`).
 * Playwright and the Next.js server resolve `localhost` consistently on dev machines.
 */
export const E2E_SEEDED_MCP_HTTP_BASE = `http://localhost:${E2E_MCP_MANAGEMENT_PORT}/mcp`;

/**
 * Streamable MCP URL for `apps/mcp-server` (same stack as `pnpm dev`, port 3030).
 * A unique query avoids colliding with `getByUrl` / seeded rows while keeping discovery on `/mcp`.
 */
export function e2eMcpManagementServerUrl(uniqueKey: string) {
  return `${E2E_SEEDED_MCP_HTTP_BASE}?e2e=${encodeURIComponent(uniqueKey)}`;
}

/** True when something responds on the management MCP port (same check as MCP tool execution e2e). */
export async function isE2eMcpManagementHttpReachable(
  request: APIRequestContext,
): Promise<boolean> {
  try {
    const response = await request.get(E2E_SEEDED_MCP_HTTP_BASE, {
      timeout: 5_000,
      failOnStatusCode: false,
    });
    const status = response.status();
    return status >= 200 && status < 500;
  } catch {
    return false;
  }
}

/**
 * Multi-step wizard forward control (English + German UI).
 * Must be anchored: a substring like "next" matches "Open Next.js Dev Tools".
 */
export const WIZARD_NEXT_BUTTON = /^(Next|Weiter|Nächste)$/i;

/** Visibility column header (English + German UI). */
export const WORKSPACE_VISIBILITY_COLUMN = /^(Visibility|Sichtbarkeit)$/i;

/** List / toolbar entry points (stable across EN/DE UI). */
export const AGENTS_NEW_LINK = 'agents-new-link';
export const PERSONAS_NEW_LINK = 'personas-new-link';
export const TESTS_NEW_CASE_LINK = 'tests-new-case-link';
export const SKILLS_NEW_LINK = 'skills-new-link';
export const PROMPTS_NEW_LINK = 'prompts-new-link';
export const RESOURCES_NEW_LINK = 'resources-new-link';

export function createCrudName(prefix: string) {
  return `${prefix}-${Date.now()}-${randomInt(1_000)}`;
}
