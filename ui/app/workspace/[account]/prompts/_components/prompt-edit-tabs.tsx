'use client';

import { FileText, History } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { TabsContent, TabsList, TabsTrigger } from '~/components/ui/tabs';

import { VersionCompareLauncher } from '~/components/comparison/version-compare-launcher';
import { QueryTabs } from '~/components/query-tabs';
import pathsConfig from '~/config/paths.config';

import type { PromptDetail } from '../_lib/server/load-prompt';
import type { PromptVersionWithDetails } from '../_lib/server/load-prompt-versions';
import { PromptEditForm } from './prompt-edit-form';
import { PromptVersionsTable } from './prompt-versions-table';

interface PromptEditTabsProps {
  accountSlug: string;
  prompt: PromptDetail;
  versions: PromptVersionWithDetails[];
  initialVersionId?: string;
}

export function PromptEditTabs({
  accountSlug,
  prompt,
  versions,
  initialVersionId,
}: PromptEditTabsProps) {
  const { t } = useTranslation('prompts');

  return (
    <QueryTabs
      defaultValue="details"
      className="w-full"
      resolveTab={(tab) => (tab === 'compare' ? 'versions' : tab)}
    >
      <TabsList className="grid w-full max-w-2xl grid-cols-2">
        <TabsTrigger value="details" className="flex items-center gap-2">
          <FileText className="size-4" />
          {t('detailsTab', { defaultValue: 'Details' })}
        </TabsTrigger>
        <TabsTrigger value="versions" className="flex items-center gap-2">
          <History className="size-4" />
          {t('versionsTab', { defaultValue: 'Versions' })} ({versions.length})
        </TabsTrigger>
      </TabsList>

      <TabsContent value="details" className="mt-6">
        <PromptEditForm
          prompt={prompt}
          versions={versions}
          initialVersionId={initialVersionId}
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
                entityId={prompt.id}
                comparePathTemplate={pathsConfig.app.workspacePromptCompare}
                versions={versions.map((v) => ({
                  id: v.id,
                  version: v.version,
                  detail: v.visibility,
                }))}
                dataTestPrefix="prompt-compare"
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
                    'View all versions of this prompt. The current version is highlighted.',
                })}
              </p>
            </div>
            <PromptVersionsTable
              data={versions}
              currentVersionId={prompt.current_version_id || undefined}
            />
          </div>
        </div>
      </TabsContent>

    </QueryTabs>
  );
}
