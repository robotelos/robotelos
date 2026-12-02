// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { PageBody, PageHeader } from '~/components/app/page';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';
import { withI18n } from '~/lib/i18n/with-i18n';

import { MembersContent } from './_components/members-content';

export async function generateMetadata() {
  const { t } = await createI18nServerInstance();
  return { title: t('teams:members.pageTitle') };
}

// Members and pending invitations. The data is read from the Control API in the browser
// (see members-content.tsx), so this server component only draws the header.
async function WorkspaceMembersPage({ params }: { params: Promise<{ account: string }> }) {
  const [{ t }, { account }] = await Promise.all([createI18nServerInstance(), params]);

  const crumbs = [
    {
      label: t('common:routes.dashboard'),
      href: createWorkspaceAccountPath(pathsConfig.app.workspaceHome, account),
    },
    { label: t('common:routes.members') },
  ];

  return (
    <>
      <PageHeader title={t('common:routes.members')} breadcrumbs={<PageBreadcrumbItems items={crumbs} />} />
      <PageBody>
        <MembersContent accountId={account} />
      </PageBody>
    </>
  );
}

export default withI18n(WorkspaceMembersPage);
