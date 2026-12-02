'use client';

import { Check, Minus, Plus } from 'lucide-react';

import { Badge } from '~/components/ui/badge';
import { cn } from '~/lib/utils';

import type { ArrayDiff } from '~/lib/diff/types';

interface ArrayDiffViewerProps<T> {
  diff: ArrayDiff<T>;
  renderItem: (item: T) => React.ReactNode;
  itemLabel: string;
  className?: string;
}

export function ArrayDiffViewer<T>({
  diff,
  renderItem,
  itemLabel,
  className,
}: ArrayDiffViewerProps<T>) {
  const hasChanges = diff.added.length > 0 || diff.removed.length > 0;

  if (!hasChanges && diff.unchanged.length === 0) {
    return (
      <div className={cn('text-muted-foreground text-sm', className)}>
        No {itemLabel.toLowerCase()}
      </div>
    );
  }

  return (
    <div className={cn('space-y-2', className)}>
      {diff.removed.length > 0 && (
        <div className="space-y-1">
          <div className="flex items-center gap-2 text-sm font-medium">
            <Badge variant="destructive" className="gap-1">
              <Minus className="h-3 w-3" />
              {diff.removed.length} Removed
            </Badge>
          </div>
          <div className="space-y-1">
            {diff.removed.map((item, idx) => (
              <div
                key={idx}
                className="flex items-start gap-2 rounded bg-red-50 p-2 text-red-900 dark:bg-red-950/30 dark:text-red-100"
              >
                <Minus className="mt-0.5 h-4 w-4 flex-shrink-0" />
                <div className="flex-1">{renderItem(item)}</div>
              </div>
            ))}
          </div>
        </div>
      )}

      {diff.added.length > 0 && (
        <div className="space-y-1">
          <div className="flex items-center gap-2 text-sm font-medium">
            <Badge variant="default" className="gap-1 bg-green-600">
              <Plus className="h-3 w-3" />
              {diff.added.length} Added
            </Badge>
          </div>
          <div className="space-y-1">
            {diff.added.map((item, idx) => (
              <div
                key={idx}
                className="flex items-start gap-2 rounded bg-green-50 p-2 text-green-900 dark:bg-green-950/30 dark:text-green-100"
              >
                <Plus className="mt-0.5 h-4 w-4 flex-shrink-0" />
                <div className="flex-1">{renderItem(item)}</div>
              </div>
            ))}
          </div>
        </div>
      )}

      {diff.unchanged.length > 0 && (
        <div className="space-y-1">
          <div className="text-muted-foreground flex items-center gap-2 text-sm font-medium">
            <Check className="h-4 w-4" />
            {diff.unchanged.length} Unchanged
          </div>
          <div className="space-y-1">
            {diff.unchanged.map((item, idx) => (
              <div
                key={idx}
                className="bg-muted/50 text-muted-foreground flex items-start gap-2 rounded p-2"
              >
                <Check className="mt-0.5 h-4 w-4 flex-shrink-0" />
                <div className="flex-1">{renderItem(item)}</div>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
