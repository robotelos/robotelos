// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type { ReactNode } from 'react';

import { cn } from '~/lib/utils';

type HeadingLevel = 1 | 2 | 3 | 4 | 5 | 6;

const textByLevel: Record<HeadingLevel, string> = {
  1: 'text-3xl font-bold',
  2: 'text-2xl font-semibold',
  3: 'text-xl font-semibold',
  4: 'text-lg font-semibold',
  5: 'text-base font-medium',
  6: 'text-sm font-medium',
};

type HeadingProps = {
  /** Rank of the heading in the page outline; it also picks the text size. */
  level?: HeadingLevel;
  className?: string;
  children: ReactNode;
};

export function Heading({ level = 1, className, children }: HeadingProps) {
  const Element = `h${level}` as const;

  return <Element className={cn('text-foreground', textByLevel[level], className)}>{children}</Element>;
}
