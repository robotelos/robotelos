'use client';

import { useMemo } from 'react';

import { DiffModeEnum, DiffView } from '@git-diff-view/react';
import '@git-diff-view/react/styles/diff-view.css';
import { createPatch } from 'diff';

import { cn } from '~/lib/utils';

interface TextDiffViewerProps {
  oldText: string;
  newText: string;
  splitView?: boolean;
  language?: 'text' | 'markdown';
  className?: string;
  oldFileName?: string;
  newFileName?: string;
}

export function TextDiffViewer({
  oldText,
  newText,
  splitView = true,
  oldFileName = 'Old Version',
  newFileName = 'New Version',
  className,
}: TextDiffViewerProps) {
  // Generate unified diff string
  const diffData = useMemo(() => {
    const patch = createPatch(
      'content',
      oldText || '',
      newText || '',
      oldFileName,
      newFileName,
    );

    return {
      oldFile: {
        fileName: oldFileName,
        content: oldText || '',
      },
      newFile: {
        fileName: newFileName,
        content: newText || '',
      },
      hunks: [patch],
    };
  }, [oldText, newText, oldFileName, newFileName]);

  return (
    <div
      className={cn('git-diff-view-wrapper w-full overflow-x-auto', className)}
    >
      <div className="min-w-full">
        <DiffView
          data={diffData}
          diffViewMode={splitView ? DiffModeEnum.Split : DiffModeEnum.Unified}
          diffViewTheme="light"
          diffViewHighlight={true}
          diffViewWrap={true}
        />
      </div>
    </div>
  );
}
