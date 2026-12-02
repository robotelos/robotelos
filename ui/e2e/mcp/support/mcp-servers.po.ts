import { Page, expect } from '@playwright/test';

import { eventually, gotoAndWaitForPage } from '../../support/navigation';
import {
  WORKSPACE_BASE,
  createCrudName,
  workspaceRoutePattern,
} from '../../support/workspace-test-constants';

export class McpServersPageObject {
  constructor(private readonly page: Page) {}

  generateName(prefix = 'mcp-server') {
    return createCrudName(prefix);
  }

  async setup() {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/mcp?tab=servers`,
      urlPattern: workspaceRoutePattern('mcp'),
      ready: this.page.getByRole('link', {
        name: /Connect Server|Server verbinden/i,
      }),
    });
    await expect(this.page).not.toHaveURL(/\/auth\/sign-in/);
  }

  async gotoFiltered(name: string) {
    const cacheBust = Date.now();
    const qs = new URLSearchParams({
      tab: 'servers',
      query: name,
      status: 'connected',
      _e2e: String(cacheBust),
    });
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/mcp?${qs.toString()}`,
      urlPattern: workspaceRoutePattern('mcp'),
      ready: this.page.getByRole('link', {
        name: /Connect Server|Server verbinden/i,
      }),
    });
  }

  async createServer(data: {
    name: string;
    title?: string;
    description?: string;
    url: string;
  }) {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/mcp/servers/new`,
      urlPattern: workspaceRoutePattern('mcp\\/servers\\/new'),
      ready: this.page.getByLabel(/Server Name|Servername/i),
    });

    await this.page.getByTestId('mcp-server-name').fill(data.name);
    // A NEW server is created in prod only (6eddbfd6c): its URL becomes the prod target, and
    // other environments are set on its targets afterwards. The form opens on the workspace's
    // current environment, which is usually dev.
    await this.page.getByTestId('mcp-server-environment').click();
    await this.page.getByRole('option', { name: /^Production$/ }).click();
    await expect(this.page.getByTestId('mcp-server-environment')).toContainText(
      /^Production$/,
    );
    await expect(
      this.page.getByTestId('mcp-connection-auth-type'),
    ).toContainText(/^(None|Keine)$/i);
    if (data.title) {
      await this.page.getByLabel(/Display Title|Anzeigename/i).fill(data.title);
    }
    if (data.description) {
      await this.page
        .getByLabel(/^Description$|^Beschreibung$/i)
        .fill(data.description);
    }
    await this.page.getByTestId('mcp-server-url').fill(data.url);
    await this.page.getByTestId('mcp-connect-submit').click();
    await expect(this.page.getByTestId('mcp-connect-submit')).toContainText(
      /Connecting|Verbinden|Wird verbunden/i,
      {
        timeout: 10_000,
      },
    );

    await expect(this.page).toHaveURL(
      new RegExp(
        `${WORKSPACE_BASE.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}/mcp(?:\\?|$)`,
      ),
      { timeout: 90_000 },
    );
    await expect(this.page).toHaveURL(/[?&]tab=servers/, { timeout: 5_000 });
  }

  async updateServer(name: string, nextName: string, nextUrl: string) {
    await this.gotoFiltered(name);

    const link = this.page.locator('tbody').getByRole('link').first();
    const href = await link.getAttribute('href');
    expect(href).toBeTruthy();

    await gotoAndWaitForPage({
      page: this.page,
      url: href!,
      urlPattern: workspaceRoutePattern('mcp\\/servers\\/.+'),
      ready: this.page.getByLabel(/Server Name|Servername/i),
    });

    await this.page.getByLabel(/Server Name|Servername/i).fill(nextName);
    await this.page
      .getByLabel(/Server URL|Server Url|Server-URL/i)
      .fill(nextUrl);
    await this.page
      .getByRole('button', { name: /^(Save|Speichern)$/i })
      .click();
    await expect(this.page).toHaveURL(workspaceRoutePattern('mcp(?:\\?|$)'), {
      timeout: 45_000,
    });
  }

  /** Open the MCP server edit page for the first row on the current filtered list. */
  async openServerEditor(filterQuery: string) {
    await this.gotoFiltered(filterQuery);
    const link = this.page.locator('tbody').getByRole('link').first();
    const href = await link.getAttribute('href');
    expect(href).toBeTruthy();
    await gotoAndWaitForPage({
      page: this.page,
      url: href!,
      urlPattern: workspaceRoutePattern('mcp\\/servers\\/.+'),
      ready: this.page.getByLabel(/Server Name|Servername/i),
    });
  }

  async deleteServer(filterQuery: string) {
    await this.gotoFiltered(filterQuery);

    const row = this.page.locator('tbody tr').first();
    await expect(row).toBeVisible({ timeout: 30_000 });
    await row.scrollIntoViewIfNeeded();
    await row.getByRole('button', { name: /^(Actions|Aktionen)$/i }).click();
    await this.page
      .getByRole('menuitem', { name: /^(Disconnect|Delete|Trennen|Löschen)$/i })
      .click();
    // Disconnect warns first (11193e73d): it names the agents that use the connection, then
    // waits for a confirmation.
    const confirm = this.page
      .getByRole('dialog')
      .getByRole('button', { name: /^(Disconnect|Trennen)$/i });
    await expect(confirm).toBeEnabled({ timeout: 30_000 });
    await confirm.click();
    await expect(
      this.page.getByText(/disconnected|getrennt/i).first(),
    ).toBeVisible({ timeout: 30_000 });
  }

  async expectPersistedServerUrl(filterQuery: string, exactUrl: string) {
    await this.gotoFiltered(filterQuery);
    const link = this.page.locator('tbody').getByRole('link').first();
    const href = await link.getAttribute('href');
    expect(href).toBeTruthy();
    await gotoAndWaitForPage({
      page: this.page,
      url: href!,
      urlPattern: workspaceRoutePattern('mcp\\/servers\\/.+'),
      ready: this.page.getByLabel(/Server Name|Servername/i),
    });
    await expect(
      this.page.getByLabel(/Server URL|Server Url|Server-URL/i),
    ).toHaveValue(exactUrl);
  }

  async expectVisible(filterQuery: string) {
    await eventually(async () => {
      await this.gotoFiltered(filterQuery);
      await expect(
        this.page.locator('tbody').getByRole('link').first(),
      ).toBeVisible();
    });
  }

  async expectHidden(filterQuery: string) {
    await eventually(async () => {
      await this.gotoFiltered(filterQuery);
      await expect(this.page.locator('tbody').getByRole('link')).toHaveCount(0);
    });
  }

  /**
   * Opens the tool test page for a catalog tool matching `toolQuery` (e.g. `list-personas`).
   * Waits until tool discovery lists the tool.
   */
  async openToolTestPageForToolByQuery(serverName: string, toolQuery: string) {
    await this.gotoFiltered(serverName);
    const link = this.page.locator('tbody').getByRole('link').first();
    const href = await link.getAttribute('href');
    expect(href).toBeTruthy();
    const m = href!.match(/\/mcp\/servers\/([^/?]+)/);
    expect(m?.[1]).toBeTruthy();
    const serverId = m![1]!;

    // The tool's own row, not the first match: the search also finds `list-personalities` for
    // `list-personas`, whose output schema then refuses the spec's answer (#1835).
    const testLink = this.page
      .locator('tbody tr')
      .filter({ has: this.page.getByText(toolQuery, { exact: true }) })
      .getByRole('link', { name: /Test Tool|Tool testen/i })
      .first();
    await eventually(async () => {
      await gotoAndWaitForPage({
        page: this.page,
        url: `${WORKSPACE_BASE}/mcp/tools?server_id=${encodeURIComponent(serverId)}&query=${encodeURIComponent(toolQuery)}`,
        urlPattern: workspaceRoutePattern('mcp\\/tools'),
        ready: testLink,
      });
    });

    await testLink.click();

    await expect(this.page).toHaveURL(/\/mcp\/tools\/[^/]+\/test/, {
      timeout: 90_000,
    });
  }
}
