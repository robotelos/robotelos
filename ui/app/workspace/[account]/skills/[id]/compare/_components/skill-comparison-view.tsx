'use client';

import { Card, CardContent, CardHeader, CardTitle } from '~/components/ui/card';
import { Trans } from '~/components/app/trans';

import { ArrayDiffViewer } from '~/components/comparison/array-diff-viewer';
import { DiffSummaryCard } from '~/components/comparison/diff-summary-card';
import { TextDiffViewer } from '~/components/comparison/text-diff-viewer';
import { VersionComparisonHeader } from '~/components/comparison/version-comparison-header';

import type { SkillVersionComparison } from '../../../_lib/server/actions/compare-skill-versions';

interface SkillComparisonViewProps {
  comparison: SkillVersionComparison;
}

export function SkillComparisonView({ comparison }: SkillComparisonViewProps) {
  return (
    <div className="space-y-6" data-test="skill-comparison-view">
      <VersionComparisonHeader
        version1={comparison.version1}
        version2={comparison.version2}
      />

      <DiffSummaryCard
        summary={comparison.diff.summary}
        type="skill"
        details={[
          {
            label: 'tool',
            added: comparison.diff.tools.added.length,
            removed: comparison.diff.tools.removed.length,
          },
          {
            label: 'channel',
            added: comparison.diff.channels.added.length,
            removed: comparison.diff.channels.removed.length,
          },
          {
            label: 'example',
            added: comparison.diff.examples.added.length,
            removed: comparison.diff.examples.removed.length,
          },
        ]}
      />

      {/* Instructions Diff */}
      <Card>
        <CardHeader>
          <CardTitle>
            <Trans i18nKey="common:versionComparison.instructions" />
          </CardTitle>
        </CardHeader>
        <CardContent>
          <TextDiffViewer
            oldText={comparison.version1.instructions}
            newText={comparison.version2.instructions}
            splitView={true}
          />
        </CardContent>
      </Card>

      {/* Tools Diff */}
      <Card>
        <CardHeader>
          <CardTitle>
            <Trans i18nKey="common:versionComparison.enabledTools" />
          </CardTitle>
        </CardHeader>
        <CardContent>
          <ArrayDiffViewer
            diff={comparison.diff.tools}
            renderItem={(tool) => (
              <div>
                <div className="font-medium">{tool.title || tool.name}</div>
                <div className="text-xs text-muted-foreground">
                  {tool.serverName} • {tool.category}
                </div>
              </div>
            )}
            itemLabel="Tools"
          />
        </CardContent>
      </Card>

      {/* Modality Change */}
      {comparison.diff.modality && (
        <Card>
          <CardHeader>
            <CardTitle>
              <Trans i18nKey="common:versionComparison.modality" />
            </CardTitle>
          </CardHeader>
          <CardContent>
            <div className="flex items-center gap-4">
              <div className="flex-1">
                <div className="text-sm text-muted-foreground">Old</div>
                <div className="font-medium capitalize">
                  {comparison.diff.modality.old}
                </div>
              </div>
              <div className="text-muted-foreground">→</div>
              <div className="flex-1">
                <div className="text-sm text-muted-foreground">New</div>
                <div className="font-medium capitalize">
                  {comparison.diff.modality.new}
                </div>
              </div>
            </div>
          </CardContent>
        </Card>
      )}

      {/* Channels Diff */}
      {(comparison.diff.channels.added.length > 0 ||
        comparison.diff.channels.removed.length > 0) && (
        <Card>
          <CardHeader>
            <CardTitle>
              <Trans i18nKey="common:versionComparison.channels" />
            </CardTitle>
          </CardHeader>
          <CardContent>
            <ArrayDiffViewer
              diff={comparison.diff.channels}
              renderItem={(channel) => (
                <span className="capitalize">{channel}</span>
              )}
              itemLabel="Channels"
            />
          </CardContent>
        </Card>
      )}

      {/* Examples Diff */}
      {(comparison.diff.examples.added.length > 0 ||
        comparison.diff.examples.removed.length > 0) && (
        <Card>
          <CardHeader>
            <CardTitle>
              <Trans i18nKey="common:versionComparison.examples" />
            </CardTitle>
          </CardHeader>
          <CardContent>
            <ArrayDiffViewer
              diff={comparison.diff.examples}
              renderItem={(example) => (
                <span className="text-sm">{example}</span>
              )}
              itemLabel="Examples"
            />
          </CardContent>
        </Card>
      )}
    </div>
  );
}
