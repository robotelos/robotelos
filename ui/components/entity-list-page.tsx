// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type { ReactNode } from 'react';

// Page frame and the path shown in its header.
import { PageHeader, PageBody } from '~/components/app/page';

import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';

import { cn } from '~/lib/utils';

type EntityListPageProps = {
  title?: string;
  description: string;
  breadcrumbs: { label: string; href?: string }[];
  /** Left side of the bar above the list. */
  filters?: ReactNode;
  /** Right side of the bar above the list. */
  toolbar?: ReactNode;
  children: ReactNode;
  className?: string;
  displaySidebarTrigger?: boolean;
};

export function EntityListPage(props: EntityListPageProps) {
  const { filters, toolbar, displaySidebarTrigger } = props;
  const showBar = Boolean(filters || toolbar);

  return (
    <>
      <PageHeader
        title={props.title}
        description={props.description}
        displaySidebarTrigger={displaySidebarTrigger}
        breadcrumbs={<PageBreadcrumbItems items={props.breadcrumbs} />}
      />

      <PageBody className={cn('space-y-4', displaySidebarTrigger && 'lg:px-4', props.className)}>
        {showBar && (
          <div className="flex items-center justify-between gap-2">
            <div className="flex-1">{filters}</div>
            {toolbar}
          </div>
        )}

        {props.children}
      </PageBody>
    </>
  );
}
