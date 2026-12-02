import { expect, test } from '@playwright/test';

import {
  E2E_SEEDED_MCP_HTTP_BASE,
  e2eMcpManagementServerUrl,
  isE2eMcpManagementHttpReachable,
} from '../support/workspace-test-constants';
import { McpServersPageObject } from './support/mcp-servers.po';

test.describe('Workspace MCP servers CRUD', () => {
  test.describe.configure({ mode: 'serial' });

  test('user can create, verify URL persistence, update, and delete an MCP server', async ({
    page,
    request,
  }) => {
    test.slow();
    const mcpReachable = await isE2eMcpManagementHttpReachable(request);
    expect(
      mcpReachable,
      `MCP management HTTP not reachable at ${E2E_SEEDED_MCP_HTTP_BASE}. Start @robotelos/mcp-server (e.g. pnpm dev, port ${process.env.E2E_MCP_SERVER_PORT ?? '3030'}).`,
    ).toBe(true);

    const mcp = new McpServersPageObject(page);
    const name = mcp.generateName('mcp-e2e');
    const url = e2eMcpManagementServerUrl(`crud-create-${Date.now()}`);

    await mcp.createServer({ name, url });
    await mcp.expectVisible(name);
    await mcp.expectPersistedServerUrl(name, url);

    const nextName = mcp.generateName('mcp-e2e-upd');
    const nextUrl = e2eMcpManagementServerUrl(`crud-update-${Date.now()}`);
    await mcp.updateServer(name, nextName, nextUrl);
    // `listPage` search matches `server_name` after rename; use the new name for list navigation.
    await mcp.expectPersistedServerUrl(nextName, nextUrl);
    await mcp.openServerEditor(nextName);
    await expect(page.getByLabel(/Server Name|Servername/i)).toHaveValue(
      nextName,
    );

    await mcp.deleteServer(nextName);
    await mcp.expectHidden(name);
  });
});
