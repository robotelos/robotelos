/**
 * The URL parameters the MCP servers tab's filters write, shared by the filter components
 * (which set them) and the page (which asks whether any is active, #1287).
 * One list, so the two cannot drift apart. No `'use client'` here: a server
 * page imports it, and a constant from a client module reaches the server only
 * as a client reference.
 */
export const MCP_SERVERS_FILTER_PARAM = {
  query: 'query',
  status: 'status',
} as const;

export const MCP_SERVERS_FILTER_PARAM_KEYS = Object.values(
  MCP_SERVERS_FILTER_PARAM,
);

export const MCP_TOOLS_FILTER_PARAM = {
  query: 'query',
  server_id: 'server_id',
} as const;

export const MCP_TOOLS_FILTER_PARAM_KEYS = Object.values(
  MCP_TOOLS_FILTER_PARAM,
);
