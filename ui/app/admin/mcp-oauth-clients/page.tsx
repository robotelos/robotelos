// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { PageBody, PageHeader } from "~/components/app/page";

import { withI18n } from "~/lib/i18n/with-i18n";

import { AdminGuard } from "../_components/admin-guard";
import { McpOAuthClientManager } from "./_components/mcp-oauth-client-manager";
import { loadOAuthClients } from "./_lib/server/mcp-oauth-clients-api";

export const metadata = { title: "MCP OAuth clients" };

type PageProps = {
  searchParams: Promise<{ query?: string; status?: string }>;
};

async function OAuthClientsAdminPage({ searchParams }: PageProps) {
  const { query, status } = (await searchParams) ?? {};
  const rows = await loadOAuthClients({ query, status });

  return (
    <>
      <PageHeader
        title="MCP OAuth clients"
        description="Clients that have self-registered with the authorization server (RFC 7591 Dynamic Client Registration). Review and mark trusted, block a suspicious one, or delete registrations you are done with."
      />
      <PageBody>
        <McpOAuthClientManager rows={rows} isFiltered={!!(query || status)} />
      </PageBody>
    </>
  );
}

export default AdminGuard(withI18n(OAuthClientsAdminPage));
