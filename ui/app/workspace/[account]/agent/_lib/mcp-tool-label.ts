export type McpToolVersionLabelRow = {
  id: string;
  mcp_tool_id: string;
  name: string;
  title: string | null;
};

export type McpToolLabelRow = {
  id: string;
  name: string;
  title: string | null;
  current_version_id: string | null;
};

export function buildMcpToolVersionLabelMap(
  versions: McpToolVersionLabelRow[],
): Map<string, string> {
  const map = new Map<string, string>();
  for (const row of versions) {
    map.set(row.id, row.title?.trim() || row.name);
  }
  return map;
}

/** Resolve a badge/list label for an agent `mcp_tool_version_id` (or a plain tool id). */
export function resolveMcpToolSelectionLabel(
  selectionId: string,
  tools: McpToolLabelRow[],
  versionLabels: Map<string, string>,
): string {
  const fromVersion = versionLabels.get(selectionId);
  if (fromVersion) {
    return fromVersion;
  }

  const tool =
    tools.find((item) => item.current_version_id === selectionId) ??
    tools.find((item) => item.id === selectionId);

  if (tool) {
    return tool.title?.trim() || tool.name;
  }

  return 'Unknown tool';
}
