'use client';

import { Card, CardContent, CardHeader, CardTitle } from '~/components/ui/card';
import { Trans } from '~/components/app/trans';

import { DiffSummaryCard } from '~/components/comparison/diff-summary-card';
import { TextDiffViewer } from '~/components/comparison/text-diff-viewer';
import { VersionComparisonHeader } from '~/components/comparison/version-comparison-header';

import type { PromptVersionComparison } from '../../../_lib/server/actions/compare-prompt-versions';

interface PromptComparisonViewProps {
  comparison: PromptVersionComparison;
}

export function PromptComparisonView({
  comparison,
}: PromptComparisonViewProps) {
  return (
    <div className="space-y-6" data-test="prompt-comparison-view">
      <VersionComparisonHeader
        version1={comparison.version1}
        version2={comparison.version2}
      />

      <DiffSummaryCard summary={comparison.diff.summary} type="prompt" />

      {/* Content Diff */}
      <Card>
        <CardHeader>
          <CardTitle>
            <Trans i18nKey="common:versionComparison.content" />
          </CardTitle>
        </CardHeader>
        <CardContent>
          <TextDiffViewer
            oldText={comparison.version1.content}
            newText={comparison.version2.content}
            splitView={true}
          />
        </CardContent>
      </Card>

      {/* Arguments Diff */}
      {(Object.keys(comparison.diff.args.added).length > 0 ||
        Object.keys(comparison.diff.args.removed).length > 0 ||
        Object.keys(comparison.diff.args.modified).length > 0) && (
        <Card>
          <CardHeader>
            <CardTitle>
              <Trans i18nKey="common:versionComparison.arguments" />
            </CardTitle>
          </CardHeader>
          <CardContent>
            <div className="space-y-4">
              {Object.keys(comparison.diff.args.added).length > 0 && (
                <div>
                  <h4 className="mb-2 text-sm font-medium text-green-600">
                    Added Arguments
                  </h4>
                  <pre className="rounded bg-green-50 p-3 text-xs dark:bg-green-950/30">
                    {JSON.stringify(comparison.diff.args.added, null, 2)}
                  </pre>
                </div>
              )}

              {Object.keys(comparison.diff.args.removed).length > 0 && (
                <div>
                  <h4 className="mb-2 text-sm font-medium text-red-600">
                    Removed Arguments
                  </h4>
                  <pre className="rounded bg-red-50 p-3 text-xs dark:bg-red-950/30">
                    {JSON.stringify(comparison.diff.args.removed, null, 2)}
                  </pre>
                </div>
              )}

              {Object.keys(comparison.diff.args.modified).length > 0 && (
                <div>
                  <h4 className="mb-2 text-sm font-medium text-yellow-600">
                    Modified Arguments
                  </h4>
                  <pre className="rounded bg-yellow-50 p-3 text-xs dark:bg-yellow-950/30">
                    {JSON.stringify(comparison.diff.args.modified, null, 2)}
                  </pre>
                </div>
              )}
            </div>
          </CardContent>
        </Card>
      )}

      {/* Visibility Change */}
      {comparison.diff.visibility && (
        <Card>
          <CardHeader>
            <CardTitle>
              <Trans i18nKey="common:versionComparison.visibility" />
            </CardTitle>
          </CardHeader>
          <CardContent>
            <div className="flex items-center gap-4">
              <div className="flex-1">
                <div className="text-sm text-muted-foreground">Old</div>
                <div className="font-medium capitalize">
                  {comparison.diff.visibility.old}
                </div>
              </div>
              <div className="text-muted-foreground">→</div>
              <div className="flex-1">
                <div className="text-sm text-muted-foreground">New</div>
                <div className="font-medium capitalize">
                  {comparison.diff.visibility.new}
                </div>
              </div>
            </div>
          </CardContent>
        </Card>
      )}
    </div>
  );
}
