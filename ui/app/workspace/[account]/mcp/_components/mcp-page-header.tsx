// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useTranslation as useT } from 'react-i18next';
import { Plus as PlusIcon } from 'lucide-react';
import NextLink from 'next/link';

import { PageHeader } from '~/components/app/page';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import { Button } from '~/components/ui/button';
import pathsConfig from '~/config/paths.config';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

/** Header of the MCP page; canManage decides whether "connect server" shows. */
export function McpPageHeader({ canManage }: { canManage: boolean }) {
  const { t } = useT('mcp');
  const { t: tCommon } = useT('common');
  const home = useWorkspacePath(pathsConfig.app.workspaceHome);
  const connectPath = useWorkspacePath(pathsConfig.app.workspaceMcpServersNew);

  const crumbs = [
    { label: tCommon('agents'), href: home },
    { label: t('pageTitle') },
  ];

  return (
    <PageHeader
      title={t('pageTitle')}
      description={t('pageDescription')}
      breadcrumbs={<PageBreadcrumbItems items={crumbs} />}
    >
      <div className="gap-2 flex flex-wrap">
        {canManage && (
          <Button asChild>
            <NextLink href={connectPath}>
              <PlusIcon className="size-4 mr-2" />
              {t('connectServer')}
            </NextLink>
          </Button>
        )}
      </div>
    </PageHeader>
  );
}
