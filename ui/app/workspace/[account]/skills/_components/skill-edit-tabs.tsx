'use client';

import { History, Zap } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { TabsContent, TabsList, TabsTrigger } from '~/components/ui/tabs';

import { VersionCompareLauncher } from '~/components/comparison/version-compare-launcher';
import { QueryTabs } from '~/components/query-tabs';
import pathsConfig from '~/config/paths.config';

import type { McpToolChoices } from '../_lib/server/load-mcp-tool-options';
import type { SkillDetail } from '../_lib/server/load-skill';
import type { SkillVersionWithEnvironments } from '../_lib/server/load-skill-versions';
import type { SkillWorkspaceChannelRow } from '../_lib/skill-workspace-channel-options';
import { EditSkillForm } from './edit-skill-form';
import { SkillVersionsTable } from './skill-versions-table';

interface SkillEditTabsProps {
  accountSlug: string;
  skill: SkillDetail;
  versions: SkillVersionWithEnvironments[];
  workspaceChannels: SkillWorkspaceChannelRow[];
  toolChoices: McpToolChoices;
}

export function SkillEditTabs({
  accountSlug,
  skill,
  versions,
  workspaceChannels,
  toolChoices,
}: SkillEditTabsProps) {
  const { t } = useTranslation('skills');

  return (
    <QueryTabs
      defaultValue="details"
      className="w-full"
      resolveTab={(tab) => (tab === 'compare' ? 'versions' : tab)}
    >
      <TabsList className="grid w-full max-w-md grid-cols-2">
        <TabsTrigger value="details" className="flex items-center gap-2">
          <Zap className="size-4" />
          {t('detailsTab', { defaultValue: 'Details' })}
        </TabsTrigger>
        <TabsTrigger value="versions" className="flex items-center gap-2">
          <History className="size-4" />
          {t('versionsTab', { defaultValue: 'Versions' })} ({versions.length})
        </TabsTrigger>
      </TabsList>

      <TabsContent value="details" className="mt-6">
        <EditSkillForm
          skill={skill}
          versions={versions}
          workspaceChannels={workspaceChannels}
          toolChoices={toolChoices}
        />
      </TabsContent>

      <TabsContent value="versions" className="mt-6">
        <div className="space-y-8">
          {versions.length >= 2 ? (
            <div className="space-y-4">
              <div>
                <h3 className="text-lg font-medium">
                  {t('compareVersionsHeading', {
                    defaultValue: 'Compare Versions',
                  })}
                </h3>
                <p className="text-sm text-muted-foreground">
                  {t('compareVersionsHelp', {
                    defaultValue:
                      'Select two versions to see what changed between them.',
                  })}
                </p>
              </div>
              <VersionCompareLauncher
                accountSlug={accountSlug}
                entityId={skill.id}
                comparePathTemplate={pathsConfig.app.workspaceSkillCompare}
                versions={versions.map((v) => ({
                  id: v.id,
                  version: v.version,
                  detail: v.status,
                }))}
                dataTestPrefix="skill-compare"
              />
            </div>
          ) : null}

          <div
            className={
              versions.length >= 2 ? 'space-y-4 border-t pt-8' : 'space-y-4'
            }
          >
            <div>
              <h3 className="text-lg font-medium">
                {t('versionHistoryTitle', { defaultValue: 'Version History' })}
              </h3>
              <p className="text-sm text-muted-foreground">
                {t('versionHistoryDescription', {
                  defaultValue:
                    'View all versions of this skill. The current version is highlighted.',
                })}
              </p>
            </div>
            <SkillVersionsTable
              data={versions}
              currentVersionId={skill.current_version_id || undefined}
            />
          </div>
        </div>
      </TabsContent>
    </QueryTabs>
  );
}
