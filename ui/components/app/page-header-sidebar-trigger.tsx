// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useTranslation } from 'react-i18next';

import { SidebarTrigger, useSidebar } from '~/components/ui/sidebar';
import { cn } from '~/lib/utils';

type PageHeaderSidebarTriggerProps = { className?: string };

/**
 * Sidebar fold button for list page headers. It is shown on large screens
 * only, on pages that have no workspace top bar (the personal home).
 */
export function PageHeaderSidebarTrigger({ className }: PageHeaderSidebarTriggerProps) {
  const { t } = useTranslation('common');
  const { open: expanded } = useSidebar();

  // The label names the action the click will perform.
  const action = expanded ? 'common:collapseSidebar' : 'common:expandSidebar';

  return (
    <SidebarTrigger
      aria-expanded={expanded}
      aria-label={t(action)}
      className={cn(
        'hidden h-4.5 w-4.5 lg:inline-flex',
        'text-muted-foreground hover:text-foreground',
        className,
      )}
    />
  );
}
