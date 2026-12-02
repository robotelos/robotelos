// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { notFound } from 'next/navigation';

import { PageBody, PageHeader } from '~/components/app/page';
import { ComparisonActions } from '~/components/comparison/comparison-actions';
import { PageBackButton } from '~/components/page-back-button';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';
import { withI18n } from '~/lib/i18n/with-i18n';

import { comparePromptVersionsAction } from '../../_lib/server/actions/compare-prompt-versions';
import { loadPrompt } from '../../_lib/server/load-prompt';
import { PromptComparisonView } from './_components/prompt-comparison-view';

type ComparePageProps = {
  params: Promise<{ account: string; id: string }>;
  searchParams: Promise<{ v1?: string; v2?: string }>;
};

export async function generateMetadata() {
  const { t } = await createI18nServerInstance();
  return { title: t('common:versionComparison.title') };
}

async function PromptVersionComparePage(props: ComparePageProps) {
  const [{ account, id }, { v1, v2 }, { t }] = await Promise.all([
    props.params,
    props.searchParams,
    createI18nServerInstance(),
  ]);

  if (!v1 || !v2) return notFound();

  const prompt = await loadPrompt(account, id);

  const pathOf = (route: string, withId = false) =>
    createWorkspaceAccountPath(withId ? route.replace(':id', id) : route, account);
  const promptPath = pathOf(pathsConfig.app.workspacePrompt, true);
  const comparePath = pathOf(pathsConfig.app.workspacePromptCompare, true);

  const comparison = await comparePromptVersionsAction({
    account,
    promptId: id,
    versionId1: v1,
    versionId2: v2,
  });

  const shareUrl = `${process.env.NEXT_PUBLIC_SITE_URL}${comparePath}?v1=${v1}&v2=${v2}`;
  const heading = t('prompts:compareVersionsTitle');
  const crumbs = [
    { label: t('common:agents'), href: pathOf(pathsConfig.app.workspaceHome) },
    { label: t('prompts:pageTitle'), href: pathOf(pathsConfig.app.workspacePrompts) },
    { label: prompt.name, href: promptPath },
    { label: heading },
  ];

  return (
    <>
      <PageHeader
        title={heading}
        description={t('prompts:compareVersionsDescription', { name: prompt.name })}
        backButton={<PageBackButton href={promptPath} />}
        breadcrumbs={<PageBreadcrumbItems items={crumbs} />}
      >
        <div className="flex items-center gap-4">
          <ComparisonActions shareUrl={shareUrl} />
        </div>
      </PageHeader>

      <PageBody className="space-y-6">
        <PromptComparisonView comparison={comparison} />
      </PageBody>
    </>
  );
}

export default withI18n(PromptVersionComparePage);
