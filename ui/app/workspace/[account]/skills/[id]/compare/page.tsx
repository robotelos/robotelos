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

import { compareSkillVersionsAction } from '../../_lib/server/actions/compare-skill-versions';
import { loadSkill } from '../../_lib/server/load-skill';
import { SkillComparisonView } from './_components/skill-comparison-view';

type ComparePageProps = {
  params: Promise<{ account: string; id: string }>;
  searchParams: Promise<{ v1?: string; v2?: string }>;
};

export async function generateMetadata() {
  const { t } = await createI18nServerInstance();
  return { title: t('common:versionComparison.title') };
}

async function SkillVersionComparePage(props: ComparePageProps) {
  const [{ account, id }, { v1, v2 }, { t }] = await Promise.all([
    props.params,
    props.searchParams,
    createI18nServerInstance(),
  ]);

  if (!v1 || !v2) return notFound();

  const skill = await loadSkill(account, id);
  const comparison = await compareSkillVersionsAction({
    account,
    skillId: id,
    versionId1: v1,
    versionId2: v2,
  });

  const withId = (route: string) => createWorkspaceAccountPath(route.replace(':id', id), account);
  const skillPath = withId(pathsConfig.app.workspaceSkill);
  const comparePath = withId(pathsConfig.app.workspaceSkillCompare);
  const shareUrl = `${process.env.NEXT_PUBLIC_SITE_URL}${comparePath}?v1=${v1}&v2=${v2}`;

  const heading = t('skills:compareVersionsTitle');
  const crumbs = [
    { label: t('common:agents'), href: pathsConfig.app.workspaceHome },
    { label: t('skills:pageTitle'), href: pathsConfig.app.workspaceSkills },
    { label: skill.name, href: skillPath },
    { label: heading },
  ];

  return (
    <>
      <PageHeader
        title={heading}
        description={t('skills:compareVersionsDescription', { name: skill.name })}
        backButton={<PageBackButton href={skillPath} />}
        breadcrumbs={<PageBreadcrumbItems items={crumbs} />}
      >
        <div className="flex items-center gap-4">
          <ComparisonActions shareUrl={shareUrl} />
        </div>
      </PageHeader>

      <PageBody className="space-y-6">
        <SkillComparisonView comparison={comparison} />
      </PageBody>
    </>
  );
}

export default withI18n(SkillVersionComparePage);
