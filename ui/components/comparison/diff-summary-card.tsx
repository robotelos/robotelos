// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import type { ReactNode } from 'react';

import { Edit, Minus, Plus } from 'lucide-react';

import { Badge } from '~/components/ui/badge';
import { Card, CardContent, CardHeader, CardTitle } from '~/components/ui/card';
import type { DiffSummary } from '~/lib/diff/types';

type DiffSummaryDetail = {
  label: string;
  added?: number;
  removed?: number;
  modified?: number;
};

type DiffSummaryCardProps = {
  summary: DiffSummary;
  type: 'skill' | 'prompt' | 'agent';
  className?: string;
  /** Extra counted things (for example tools) listed next to the line counts. */
  details?: DiffSummaryDetail[];
};

type ChangeKind = 'added' | 'removed' | 'modified';

const NO_DETAILS: DiffSummaryDetail[] = [];

/** Badge style and icon of each kind of change. */
const KIND_LOOK: Record<ChangeKind, { variant: 'default' | 'destructive' | 'secondary'; badgeClass?: string; Icon: typeof Plus }> = {
  added: { variant: 'default', badgeClass: 'bg-green-600', Icon: Plus },
  removed: { variant: 'destructive', Icon: Minus },
  modified: { variant: 'secondary', Icon: Edit },
};

/** What the per-item summary calls the items of each kind of subject. */
const ITEM_NOUN: Record<DiffSummaryCardProps['type'], string> = {
  skill: 'tools',
  agent: 'dependencies',
  prompt: 'args',
};

function plural(count: number, noun: string): string {
  return count === 1 ? noun : `${noun}s`;
}

/** One count with its badge and a caption, for example "12 lines added". */
function ChangeStat({ kind, count, caption }: { kind: ChangeKind; count: number; caption: string }) {
  const { variant, badgeClass, Icon } = KIND_LOOK[kind];

  return (
    <div className="flex items-center gap-2">
      <Badge variant={variant} className={badgeClass}>
        <Icon className="mr-1 h-3 w-3" />
        {count}
      </Badge>
      <span className="text-muted-foreground text-sm">{caption}</span>
    </div>
  );
}

function SummaryShell({ className, children }: { className?: string; children: ReactNode }) {
  return (
    <Card className={className}>
      <CardHeader>
        <CardTitle className="text-base">Summary</CardTitle>
      </CardHeader>
      <CardContent>{children}</CardContent>
    </Card>
  );
}

export function DiffSummaryCard({ summary, type, className, details = NO_DETAILS }: DiffSummaryCardProps) {
  if (!summary.hasChanges) {
    return (
      <SummaryShell className={className}>
        <p className="text-muted-foreground text-sm">No changes detected between these versions.</p>
      </SummaryShell>
    );
  }

  const kinds: ChangeKind[] = ['added', 'removed', 'modified'];

  const detailStats = details.flatMap((detail) =>
    kinds.flatMap((kind) => {
      const count = detail[kind] ?? 0;
      if (count <= 0) return [];

      return [
        <ChangeStat
          key={`${detail.label}-${kind}`}
          kind={kind}
          count={count}
          caption={`${count} ${plural(count, detail.label)} ${kind}`}
        />,
      ];
    }),
  );

  const noun = ITEM_NOUN[type];

  return (
    <SummaryShell className={className}>
      <div className="grid grid-cols-2 gap-4 md:grid-cols-3">
        {summary.linesAdded > 0 && <ChangeStat kind="added" count={summary.linesAdded} caption="lines added" />}
        {summary.linesRemoved > 0 && (
          <ChangeStat kind="removed" count={summary.linesRemoved} caption="lines removed" />
        )}
        {summary.linesModified > 0 && (
          <ChangeStat kind="modified" count={summary.linesModified} caption="lines modified" />
        )}

        {detailStats}

        {/* Without detail rows, fall back to the generic item counts. */}
        {detailStats.length === 0 && summary.itemsAdded > 0 && (
          <ChangeStat kind="added" count={summary.itemsAdded} caption={`${noun} added`} />
        )}
        {detailStats.length === 0 && summary.itemsRemoved > 0 && (
          <ChangeStat kind="removed" count={summary.itemsRemoved} caption={`${noun} removed`} />
        )}
      </div>
    </SummaryShell>
  );
}
